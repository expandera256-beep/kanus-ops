"""Unit tests for FLUX.2 klein 4B + FLUX.1 schnell sequential image engine & /v1/image."""
import hashlib
import io
import json
import tempfile
import unittest
from pathlib import Path
from wsgiref.util import setup_testing_defaults
from account_store import AccountStore
from commerce_http import make_app
from image_engine import (
    DEFAULT_IMAGE_MODEL,
    FALLBACK_IMAGE_MODEL,
    GPUMode,
    GPUOwnershipSupervisor,
    ImageInferenceEngine,
    ImageOOMError,
    PINNED_IMAGE_MODELS,
    verify_local_snapshot,
)
from inference_lifecycle import LifecycleController, LifecycleError, LifecycleStore, WorkerPolicy
from shopify_ledger import issue_license


class ImageEngineTest(unittest.TestCase):
    def _make_engine(self, *, chat_pending_fn=None, fail_klein=None):
        events = []
        heartbeats = []
        sup = GPUOwnershipSupervisor(
            drain_chat=lambda: events.append('drain_chat'),
            stop_chat=lambda: events.append('stop_chat'),
            verify_vram_clear=lambda: events.append('vram_clear') or True,
            load_image_model=lambda spec: events.append(f'load:{spec.alias}'),
            unload_image_model=lambda: events.append('unload_image'),
            reload_chat_local=lambda: events.append('reload_chat_local'),
            chat_smoke_check=lambda: events.append('chat_smoke') or True,
            chat_pending=chat_pending_fn or (lambda: False),
            busy_heartbeat_writer=lambda hb: heartbeats.append(hb),
        )

        def renderer(spec, prompt, width, height, seed):
            events.append(f'render:{spec.alias}:{width}x{height}:{seed}')
            if fail_klein is not None and spec.alias == DEFAULT_IMAGE_MODEL:
                raise fail_klein
            return f'PNG-{spec.alias}-{width}x{height}-{seed}'.encode('utf-8')

        engine = ImageInferenceEngine(sup, renderer)
        return engine, sup, events, heartbeats

    def test_pinned_revisions_and_snapshot_verification(self):
        self.assertEqual(
            PINNED_IMAGE_MODELS['flux-2-klein-4b'].revision,
            'e7b7dc27f91deacad38e78976d1f2b499d76a294',
        )
        self.assertEqual(
            PINNED_IMAGE_MODELS['flux-1-schnell'].revision,
            '741f7c3ce8b383c54771c7003378a50191e9efe9',
        )
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            (root / 'vae').mkdir()
            data = b'fake-safetensor-payload'
            weight = root / 'vae' / 'diffusion_pytorch_model.safetensors'
            weight.write_bytes(data)
            digest = hashlib.sha256(data).hexdigest()
            manifest = [{'path': 'vae/diffusion_pytorch_model.safetensors', 'bytes': len(data), 'sha256': digest}]
            verified = verify_local_snapshot(root, manifest)
            self.assertEqual(verified[0]['sha256'], digest)
            bad = [{'path': 'vae/diffusion_pytorch_model.safetensors', 'bytes': len(data), 'sha256': '0' * 64}]
            with self.assertRaises(LifecycleError):
                verify_local_snapshot(root, bad)

    def test_sequential_swap_warm_hit_and_validation(self):
        engine, sup, events, heartbeats = self._make_engine()
        res1 = engine.generate({'prompt': 'kapadokya sabah', 'size': '1344x768', 'n': 2, 'seed': 42}, request_id='img-1')
        self.assertEqual(res1['model'], 'flux-2-klein-4b')
        self.assertEqual(res1['generated_n'], 2)
        self.assertFalse(res1['timing']['warm_hit'])
        self.assertEqual(sup.mode, GPUMode.IMAGE_READY)
        self.assertIn('drain_chat', events)
        self.assertIn('load:flux-2-klein-4b', events)
        self.assertTrue(any(hb['state'] == 'loading' for hb in heartbeats))

        # Second request hits warm image pipeline without reloading or draining chat again.
        res2 = engine.generate({'prompt': 'boğaz köprüsü', 'size': '768x1344', 'n': 1, 'seed': 7}, request_id='img-2')
        self.assertTrue(res2['timing']['warm_hit'])
        self.assertEqual(events.count('load:flux-2-klein-4b'), 1)

        # Reject invalid sizes, n>4, img2img/lora parameters, dev models.
        for bad in (
            {'prompt': 'x', 'size': '2048x2048'},
            {'prompt': 'x', 'n': 5},
            {'prompt': 'x', 'model': 'FLUX.2-dev'},
            {'prompt': 'x', 'lora': 'custom'},
            {'prompt': ''},
        ):
            with self.assertRaises(ValueError):
                engine.validate_request(bad)

    def test_chat_priority_preempts_serial_batch_and_reloads_chat(self):
        calls = {'count': 0}

        def chat_arrives_after_first():
            calls['count'] += 1
            return calls['count'] >= 2

        engine, sup, events, _ = self._make_engine(chat_pending_fn=chat_arrives_after_first)
        res = engine.generate({'prompt': 'test', 'n': 4, 'seed': 10}, request_id='img-preempt')
        self.assertTrue(res['preempted_for_chat'])
        self.assertEqual(res['generated_n'], 1)
        self.assertEqual(sup.mode, GPUMode.CHAT_READY)
        self.assertIn('unload_image', events)
        self.assertIn('reload_chat_local', events)
        self.assertIn('chat_smoke', events)

    def test_oom_blocks_fallback_while_non_oom_allows_bounded_fallback(self):
        engine_oom, sup_oom, _, _ = self._make_engine(fail_klein=ImageOOMError('CUDA OOM'))
        with self.assertRaises(ImageOOMError):
            engine_oom.generate({'prompt': 'oom', 'allow_fallback': True}, request_id='img-oom')
        self.assertEqual(sup_oom.mode, GPUMode.CHAT_READY)

        engine_fb, _, _, _ = self._make_engine(fail_klein=RuntimeError('transient klein error'))
        res = engine_fb.generate({'prompt': 'fallback ok', 'allow_fallback': True}, request_id='img-fb')
        self.assertTrue(res['fallback_used'])
        self.assertEqual(res['model'], FALLBACK_IMAGE_MODEL)

    def test_budget_admission_and_http_v1_image_endpoint(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        store = AccountStore(Path(tmp.name) / 'commerce.db')
        secret = b'license-secret-32-characters-long!'
        tok = issue_license(secret, prompts=2, exp=9999999999)
        with store._db() as db:
            db.execute(
                'INSERT INTO issued_licenses(license_hash,order_id,token,email,status) VALUES(?,?,?,?,?)',
                (hashlib.sha256(tok.encode()).hexdigest(), 'ord-img', tok, 'img@example.com', 'active'),
            )
        store.register('img@example.com', 'strong-password-123', tok, secret)
        session = store.login('img@example.com', 'strong-password-123')

        # Lifecycle budget check: daily runtime almost exhausted -> reject admission.
        lstore = LifecycleStore(Path(tmp.name) / 'life.db')
        policy = WorkerPolicy(
            'ds-a100', 'deepseek-v4.1-flash', 'project-27082a40-6083-4952-9db',
            'europe-west4-b', 'ds-a100', '6979174631840438511', 'https://127.0.0.1:8443',
            daily_runtime_seconds=3600, max_uptime_seconds=1800, require_watchdog=False,
        )
        ctrl = LifecycleController(lstore, object(), [policy], lambda _: True, clock=lambda: 100000)
        lstore.change('ds-a100', lambda s: s.update(day_seconds=3550))
        engine, _, _, _ = self._make_engine()
        engine.controller = ctrl
        with self.assertRaises(LifecycleError):
            engine.generate({'prompt': 'over budget', 'n': 1}, request_id='img-budget')

        # Reset budget and test full HTTP /v1/image flow + credit deduction.
        lstore.change('ds-a100', lambda s: s.update(day_seconds=100))
        app = make_app(store, b'', secret, 'kanus-test.myshopify.com', lambda _: None, webhooks_enabled=False, image_engine=engine)
        body = json.dumps({'prompt': 'istanbul gun batimi', 'size': '1024x1024', 'n': 1}).encode()
        env = {}
        setup_testing_defaults(env)
        env.update(
            REQUEST_METHOD='POST',
            PATH_INFO='/v1/image',
            CONTENT_LENGTH=str(len(body)),
            HTTP_AUTHORIZATION='Bearer ' + session,
            HTTP_X_US_REQUEST_ID='img-http-001',
            **{'wsgi.input': io.BytesIO(body)},
        )
        status = []
        raw = b''.join(app(env, lambda s, h: status.append(s)))
        self.assertEqual(status[0], '200 OK')
        out = json.loads(raw)
        self.assertEqual(out['model'], 'flux-2-klein-4b')
        self.assertEqual(out['remaining_credits'], 1)
        self.assertEqual(store.balance(session), 1)


if __name__ == '__main__':
    unittest.main()
