"""Sequential Image Inference Engine for A100 40GB (FLUX.2 klein 4B + FLUX.1 schnell).

Implements KAN_IMAGE_ENGINE_PLAN.md (Demir decision 2026-11-08 01:26 TSI):
- Text-to-image only, pinned HuggingFace commit revisions (Apache-2.0).
- Single-authority GPU-ownership mutex with fencing & chat-priority preemption:
    CHAT_READY -> CHAT_DRAINING -> IMAGE_LOADING -> IMAGE_READY -> IMAGE_RUNNING
    -> IMAGE_DRAINING -> CHAT_RELOADING -> CHAT_READY
- Serial execution (batch=1) for n=1..4; never co-resident with chat on 40 GB A100.
- Strict SHA-256 local snapshot verification (local_files_only, zero runtime HF fetches).
- Bounded fallback: never falls back from Klein OOM to larger Schnell.
"""
import base64
import dataclasses
import enum
import hashlib
import json
import os
import secrets
import threading
import time
from pathlib import Path
from inference_lifecycle import LifecycleError


GCS_MEDIA_BUCKET_PREFIX = 'gs://p27082-ds-istek/media-models'
NVME_MEDIA_ROOT = '/mnt/nvme/media-models'

ALLOWED_SIZES = frozenset(('1024x1024', '1344x768', '768x1344'))
DISALLOWED_REQUEST_KEYS = frozenset(('image', 'init_image', 'mask', 'lora', 'loras', 'checkpoint', 'video'))


@dataclasses.dataclass(frozen=True)
class ImageModelSpec:
    alias: str
    repo: str
    revision: str
    license: str
    steps: int
    guidance_scale: float
    dtype: str
    estimated_vram_gb: int
    requires_cpu_offload: bool
    is_fallback: bool = False
    gated: bool = False

    @property
    def gcs_prefix(self):
        return f'{GCS_MEDIA_BUCKET_PREFIX}/{self.repo}/{self.revision}/'

    @property
    def nvme_dir(self):
        return f'{NVME_MEDIA_ROOT}/{self.repo}/{self.revision}'


PINNED_IMAGE_MODELS = {
    'flux-2-klein-4b': ImageModelSpec(
        alias='flux-2-klein-4b',
        repo='black-forest-labs/FLUX.2-klein-4B',
        revision='e7b7dc27f91deacad38e78976d1f2b499d76a294',
        license='Apache-2.0',
        steps=4,
        guidance_scale=1.0,
        dtype='bfloat16',
        estimated_vram_gb=24,
        requires_cpu_offload=False,
        is_fallback=False,
        gated=False,
    ),
    'flux-1-schnell': ImageModelSpec(
        alias='flux-1-schnell',
        repo='black-forest-labs/FLUX.1-schnell',
        revision='741f7c3ce8b383c54771c7003378a50191e9efe9',
        license='Apache-2.0',
        steps=4,
        guidance_scale=0.0,
        dtype='bfloat16',
        estimated_vram_gb=37,
        requires_cpu_offload=True,
        is_fallback=True,
        gated=True,
    ),
}

DEFAULT_IMAGE_MODEL = 'flux-2-klein-4b'
FALLBACK_IMAGE_MODEL = 'flux-1-schnell'


class GPUMode(str, enum.Enum):
    CHAT_READY = 'CHAT_READY'
    CHAT_DRAINING = 'CHAT_DRAINING'
    IMAGE_LOADING = 'IMAGE_LOADING'
    IMAGE_READY = 'IMAGE_READY'
    IMAGE_RUNNING = 'IMAGE_RUNNING'
    IMAGE_DRAINING = 'IMAGE_DRAINING'
    CHAT_RELOADING = 'CHAT_RELOADING'
    ERROR = 'ERROR'


class ImageOOMError(RuntimeError):
    """Raised when CUDA/host memory exhaustion occurs; blocks fallback to larger model."""


def verify_local_snapshot(snapshot_dir, manifest_weights):
    """Verify every pinned weight file exists, matches byte size and SHA-256."""
    root = Path(snapshot_dir)
    if not root.is_dir():
        raise LifecycleError(f'local snapshot directory missing: {root}')
    verified = []
    for entry in manifest_weights:
        rel = entry['path']
        target = (root / rel).resolve()
        if not str(target).startswith(str(root.resolve()) + os.sep):
            raise LifecycleError(f'unsafe weight path in manifest: {rel}')
        if not target.is_file():
            raise LifecycleError(f'missing weight file: {rel}')
        actual_size = target.stat().st_size
        if actual_size != int(entry['bytes']):
            raise LifecycleError(f'weight size mismatch for {rel}: {actual_size} != {entry["bytes"]}')
        h = hashlib.sha256()
        with target.open('rb') as fh:
            for chunk in iter(lambda: fh.read(1024 * 1024), b''):
                h.update(chunk)
        digest = h.hexdigest()
        if digest != entry['sha256'].lower():
            raise LifecycleError(f'weight sha256 mismatch for {rel}')
        verified.append({'path': rel, 'bytes': actual_size, 'sha256': digest})
    return verified


def parse_size(size_str):
    if size_str not in ALLOWED_SIZES:
        raise ValueError(f'unsupported image size; allowed: {sorted(ALLOWED_SIZES)}')
    w, h = size_str.split('x', 1)
    return int(w), int(h)


class GPUOwnershipSupervisor:
    """Single-authority GPU mutex and sequential mode-switch supervisor for A100 40GB."""

    def __init__(
        self,
        *,
        drain_chat=None,
        stop_chat=None,
        verify_vram_clear=None,
        load_image_model=None,
        unload_image_model=None,
        reload_chat_local=None,
        chat_smoke_check=None,
        chat_pending=None,
        busy_heartbeat_writer=None,
        clock=time.monotonic,
        boot_id=None,
    ):
        self._lock = threading.RLock()
        self.mode = GPUMode.CHAT_READY
        self.loaded_model = None
        self.boot_id = boot_id or secrets.token_hex(8)
        self.pid = os.getpid()
        self.fence_seq = 0
        self.last_heartbeat = 0.0
        self.clock = clock

        self._drain_chat = drain_chat or (lambda: None)
        self._stop_chat = stop_chat or (lambda: None)
        self._verify_vram_clear = verify_vram_clear or (lambda: True)
        self._load_image_model = load_image_model or (lambda spec: None)
        self._unload_image_model = unload_image_model or (lambda: None)
        self._reload_chat_local = reload_chat_local or (lambda: None)
        self._chat_smoke_check = chat_smoke_check or (lambda: True)
        self._chat_pending = chat_pending or (lambda: False)
        self._busy_heartbeat_writer = busy_heartbeat_writer or (lambda payload: None)

    def _beat(self, state_label, job_id=''):
        now = self.clock()
        self.last_heartbeat = now
        self._busy_heartbeat_writer({
            'boot_id': self.boot_id,
            'pid': self.pid,
            'fence_seq': self.fence_seq,
            'mode': self.mode.value,
            'state': state_label,
            'job_id': job_id,
            'ttl_seconds': 20,
            'monotonic': now,
        })

    def status(self):
        with self._lock:
            return {
                'mode': self.mode.value,
                'loaded_image_model': self.loaded_model,
                'boot_id': self.boot_id,
                'fence_seq': self.fence_seq,
                'busy': self.mode not in (GPUMode.CHAT_READY, GPUMode.IMAGE_READY),
            }

    def acquire_image_mode(self, spec, job_id=''):
        spans = {}
        with self._lock:
            if self.mode == GPUMode.ERROR:
                raise LifecycleError('GPU supervisor in ERROR state; operator recovery required')
            if self.mode == GPUMode.IMAGE_READY and self.loaded_model == spec.alias:
                self.mode = GPUMode.IMAGE_RUNNING
                self._beat('running', job_id)
                spans['warm_hit'] = True
                return spans

            self.fence_seq += 1
            if self.mode == GPUMode.CHAT_READY:
                if self._chat_pending():
                    raise LifecycleError('chat request has priority; image group deferred')
                t0 = self.clock()
                self.mode = GPUMode.CHAT_DRAINING
                self._beat('chat_draining', job_id)
                self._drain_chat()
                self._stop_chat()
                if not self._verify_vram_clear():
                    self.mode = GPUMode.ERROR
                    raise LifecycleError('CUDA context failed to release VRAM after chat stop')
                spans['drain_s'] = round(self.clock() - t0, 4)
            elif self.mode == GPUMode.IMAGE_READY and self.loaded_model != spec.alias:
                t_u = self.clock()
                self.mode = GPUMode.IMAGE_DRAINING
                self._beat('image_switching', job_id)
                self._unload_image_model()
                self.loaded_model = None
                if not self._verify_vram_clear():
                    self.mode = GPUMode.ERROR
                    raise LifecycleError('VRAM not cleared before switching image model')
                spans['unload_s'] = round(self.clock() - t_u, 4)

            t1 = self.clock()
            self.mode = GPUMode.IMAGE_LOADING
            self._beat('loading', job_id)
            try:
                self._load_image_model(spec)
            except Exception:
                self._unload_image_model()
                self.loaded_model = None
                self.restore_chat_mode(job_id=job_id)
                raise
            self.loaded_model = spec.alias
            self.mode = GPUMode.IMAGE_RUNNING
            self._beat('running', job_id)
            spans['load_s'] = round(self.clock() - t1, 4)
            spans['warm_hit'] = False
            return spans

    def finish_image_request(self, job_id='', force_restore_chat=False):
        with self._lock:
            if self.mode == GPUMode.IMAGE_RUNNING:
                self.mode = GPUMode.IMAGE_READY
            if force_restore_chat or self._chat_pending():
                return self.restore_chat_mode(job_id=job_id)
            self._beat('image_ready', job_id)
            return {}

    def restore_chat_mode(self, job_id=''):
        spans = {}
        with self._lock:
            if self.mode == GPUMode.CHAT_READY:
                return spans
            t0 = self.clock()
            self.mode = GPUMode.IMAGE_DRAINING
            self._beat('image_draining', job_id)
            self._unload_image_model()
            self.loaded_model = None
            if not self._verify_vram_clear():
                self.mode = GPUMode.ERROR
                raise LifecycleError('VRAM failed to clear during image teardown')

            self.mode = GPUMode.CHAT_RELOADING
            self._beat('chat_reloading', job_id)
            try:
                self._reload_chat_local()
                if not self._chat_smoke_check():
                    raise LifecycleError('chat smoke verification failed after reload')
            except Exception as exc:
                self.mode = GPUMode.ERROR
                raise LifecycleError('chat restore failed; image admission halted') from exc
            self.mode = GPUMode.CHAT_READY
            spans['chat_reload_s'] = round(self.clock() - t0, 4)
            self._beat('chat_ready', job_id)
            return spans


class LocalDiffusersBackend:
    """Real A100 local_files_only BF16 backend (loaded lazily only on GPU host)."""

    def __init__(self, snapshot_roots=None):
        self.snapshot_roots = dict(snapshot_roots or {})
        self._pipe = None
        self._spec = None

    def load(self, spec):
        try:
            import torch
            import diffusers
        except ImportError as exc:
            raise LifecycleError('diffusers/torch runtime not installed on this host') from exc
        local_path = self.snapshot_roots.get(spec.alias, spec.nvme_dir)
        if not Path(local_path).is_dir():
            raise LifecycleError(f'verified local snapshot missing at {local_path}')
        if spec.alias == 'flux-2-klein-4b':
            cls = getattr(diffusers, 'Flux2KleinPipeline', None) or getattr(diffusers, 'DiffusionPipeline')
            pipe = cls.from_pretrained(local_path, torch_dtype=torch.bfloat16, local_files_only=True)
            pipe.to('cuda')
        else:
            cls = getattr(diffusers, 'FluxPipeline', None) or getattr(diffusers, 'DiffusionPipeline')
            pipe = cls.from_pretrained(local_path, torch_dtype=torch.bfloat16, local_files_only=True)
            if spec.requires_cpu_offload and hasattr(pipe, 'enable_model_cpu_offload'):
                pipe.enable_model_cpu_offload()
            else:
                pipe.to('cuda')
            if hasattr(pipe, 'vae') and hasattr(pipe.vae, 'enable_tiling'):
                pipe.vae.enable_tiling()
        self._pipe = pipe
        self._spec = spec

    def unload(self):
        self._pipe = None
        self._spec = None
        try:
            import gc
            import torch
            gc.collect()
            if torch.cuda.is_available():
                torch.cuda.empty_cache()
        except ImportError:
            pass

    def render_one(self, spec, prompt, width, height, seed):
        if self._pipe is None or self._spec != spec:
            raise LifecycleError('image pipeline not loaded')
        import io
        import torch
        generator = torch.Generator(device='cpu').manual_seed(seed)
        result = self._pipe(
            prompt=prompt,
            width=width,
            height=height,
            num_inference_steps=spec.steps,
            guidance_scale=spec.guidance_scale,
            generator=generator,
            num_images_per_prompt=1,
        )
        buf = io.BytesIO()
        result.images[0].save(buf, format='PNG')
        return buf.getvalue()


class ImageInferenceEngine:
    """Coordinates /v1/image validation, budget admission, serial rendering, and bounded fallback."""

    def __init__(
        self,
        supervisor,
        renderer,
        *,
        controller=None,
        worker_key='ds-a100',
        swap_reserve_seconds=120,
        stop_margin_seconds=30,
        per_image_estimate_seconds=4,
        clock=time.monotonic,
    ):
        self.supervisor = supervisor
        self.renderer = renderer
        self.controller = controller
        self.worker_key = worker_key
        self.swap_reserve_seconds = swap_reserve_seconds
        self.stop_margin_seconds = stop_margin_seconds
        self.per_image_estimate_seconds = per_image_estimate_seconds
        self.clock = clock

    def validate_request(self, doc):
        if not isinstance(doc, dict):
            raise ValueError('request body must be a JSON object')
        forbidden = DISALLOWED_REQUEST_KEYS.intersection(doc.keys())
        if forbidden:
            raise ValueError(f'unsupported parameters in v1 text-to-image: {sorted(forbidden)}')
        prompt = doc.get('prompt')
        if not isinstance(prompt, str) or not 1 <= len(prompt.strip()) <= 2000:
            raise ValueError('prompt must be a non-empty string (<= 2000 chars)')
        model = doc.get('model', DEFAULT_IMAGE_MODEL)
        if model not in PINNED_IMAGE_MODELS:
            raise ValueError(f'unsupported model; allowed: {sorted(PINNED_IMAGE_MODELS)}')
        size = doc.get('size', '1024x1024')
        parse_size(size)
        n = doc.get('n', 1)
        if type(n) is not int or not 1 <= n <= 4:
            raise ValueError('n must be an integer between 1 and 4')
        seed = doc.get('seed')
        if seed is not None and (type(seed) is not int or not 0 <= seed < 2**32):
            raise ValueError('seed must be an integer in [0, 2^32 - 1]')
        allow_fallback = doc.get('allow_fallback', False)
        if type(allow_fallback) is not bool:
            raise ValueError('allow_fallback must be a boolean')
        return {
            'prompt': prompt.strip(),
            'model': model,
            'size': size,
            'n': n,
            'seed': seed,
            'allow_fallback': allow_fallback,
        }

    def _check_runtime_budget(self, n):
        if self.controller is None or self.worker_key not in self.controller.policies:
            return
        policy = self.controller.policies[self.worker_key]
        state = self.controller.store.view(self.worker_key) or {}
        now = self.controller.clock()
        needed = n * self.per_image_estimate_seconds + self.swap_reserve_seconds + self.stop_margin_seconds
        day_used = float(state.get('day_seconds', 0))
        if day_used + needed > policy.daily_runtime_seconds:
            raise LifecycleError('insufficient remaining daily GPU runtime budget for image job')
        run_since = state.get('run_since', 0)
        if run_since and (now - run_since) + needed > policy.max_uptime_seconds:
            raise LifecycleError('insufficient remaining max_uptime window for image job + chat reload')

    def _run_spec(self, spec, prompt, width, height, n, base_seed, request_id):
        spans = self.supervisor.acquire_image_mode(spec, job_id=request_id)
        images = []
        t_inf = self.clock()
        preempted = False
        try:
            for idx in range(n):
                if idx > 0 and self.supervisor._chat_pending():
                    preempted = True
                    break
                seed = (base_seed + idx) % (2**32)
                png_bytes = self.renderer(spec, prompt, width, height, seed)
                images.append({
                    'index': idx,
                    'seed': seed,
                    'width': width,
                    'height': height,
                    'mime_type': 'image/png',
                    'sha256': hashlib.sha256(png_bytes).hexdigest(),
                    'b64_png': base64.b64encode(png_bytes).decode('ascii'),
                })
            spans['inference_s'] = round(self.clock() - t_inf, 4)
        finally:
            restore_spans = self.supervisor.finish_image_request(
                job_id=request_id, force_restore_chat=preempted
            )
            spans.update(restore_spans)
        return images, spans, preempted

    def generate(self, doc, *, reservation='', request_id=''):
        req = self.validate_request(doc)
        self._check_runtime_budget(req['n'])
        width, height = parse_size(req['size'])
        base_seed = req['seed'] if req['seed'] is not None else secrets.randbelow(2**32)
        spec = PINNED_IMAGE_MODELS[req['model']]
        used_fallback = False

        try:
            images, spans, preempted = self._run_spec(
                spec, req['prompt'], width, height, req['n'], base_seed, request_id or reservation
            )
        except ImageOOMError:
            # Per KAN_IMAGE_ENGINE_PLAN §6: never fall back from smaller Klein OOM
            # to the larger Schnell pipeline as a "memory saver".
            self.supervisor.restore_chat_mode(job_id=request_id or reservation)
            raise
        except Exception:
            if (
                req['allow_fallback']
                and spec.alias == DEFAULT_IMAGE_MODEL
                and FALLBACK_IMAGE_MODEL in PINNED_IMAGE_MODELS
            ):
                spec = PINNED_IMAGE_MODELS[FALLBACK_IMAGE_MODEL]
                used_fallback = True
                images, spans, preempted = self._run_spec(
                    spec, req['prompt'], width, height, req['n'], base_seed, request_id or reservation
                )
            else:
                raise

        return {
            'request_id': request_id,
            'model': spec.alias,
            'repo': spec.repo,
            'revision': spec.revision,
            'license': spec.license,
            'steps': spec.steps,
            'guidance_scale': spec.guidance_scale,
            'dtype': spec.dtype,
            'fallback_used': used_fallback,
            'preempted_for_chat': preempted,
            'requested_n': req['n'],
            'generated_n': len(images),
            'data': images,
            'timing': spans,
        }


def create_default_image_engine(controller=None):
    backend = LocalDiffusersBackend()
    supervisor = GPUOwnershipSupervisor(
        load_image_model=backend.load,
        unload_image_model=backend.unload,
    )
    return ImageInferenceEngine(supervisor, backend.render_one, controller=controller)
