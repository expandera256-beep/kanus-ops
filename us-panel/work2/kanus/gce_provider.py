"""Google Compute Engine provider for request-driven GPU worker lifecycle.

Implements Demir 2026-11-08 00:12 discardLocalSsd policy:
- preserve_local_ssd=True  -> stop with discardLocalSsd=false
- preserve_local_ssd=False -> requires US_ALLOW_DISCARD_LOCAL_SSD=1 to pass
  discardLocalSsd=true on Compute beta stop; fails closed otherwise.
"""
import datetime
import json
import os
import ssl
import urllib.error
import urllib.parse
import urllib.request
from inference_lifecycle import LifecycleError


METADATA_TOKEN_URL = (
    'http://metadata.google.internal/computeMetadata/v1/instance/service-accounts/default/token'
)


def _default_access_token(opener=None):
    env_token = os.environ.get('CLOUDSDK_AUTH_ACCESS_TOKEN', '').strip()
    if env_token:
        return env_token
    token_file = os.environ.get('CLOUDSDK_AUTH_ACCESS_TOKEN_FILE', '').strip()
    if token_file and os.path.isfile(token_file):
        with open(token_file, 'r', encoding='utf-8') as fh:
            tok = fh.read().strip()
            if tok:
                return tok
    req = urllib.request.Request(METADATA_TOKEN_URL, headers={'Metadata-Flavor': 'Google'})
    client = opener or urllib.request.build_opener(urllib.request.ProxyHandler({}))
    try:
        with client.open(req, timeout=5) as resp:
            data = json.loads(resp.read(65536).decode('utf-8'))
            return data['access_token']
    except Exception as exc:
        raise LifecycleError('unable to acquire GCE access token') from exc


def _parse_rfc3339(ts):
    if not ts or not isinstance(ts, str):
        return None
    try:
        return int(datetime.datetime.fromisoformat(ts.replace('Z', '+00:00')).timestamp())
    except ValueError:
        return None


class GCEProvider:
    def __init__(self, *, token_provider=None, ca_file=None, model_token=None, opener=None, allow_discard_env=None):
        self.token_provider = token_provider or _default_access_token
        self.ca_file = ca_file
        self.model_token = model_token or ''
        self.opener = opener
        self.allow_discard_env = allow_discard_env

    def _http_open(self, request, timeout=15, use_ca=False):
        if self.opener is not None:
            return self.opener.open(request, timeout=timeout)
        handlers = [urllib.request.ProxyHandler({})]
        if use_ca and self.ca_file:
            ctx = ssl.create_default_context(cafile=self.ca_file)
            handlers.append(urllib.request.HTTPSHandler(context=ctx))
        return urllib.request.build_opener(*handlers).open(request, timeout=timeout)

    def _gce_request(self, method, url):
        token = self.token_provider()
        req = urllib.request.Request(
            url,
            data=b'' if method == 'POST' else None,
            method=method,
            headers={'Authorization': f'Bearer {token}', 'Accept': 'application/json'},
        )
        try:
            with self._http_open(req, timeout=20) as resp:
                raw = resp.read(262144)
                return json.loads(raw.decode('utf-8')) if raw else {}
        except TimeoutError:
            raise
        except urllib.error.HTTPError as exc:
            raise LifecycleError(f'GCE API rejected request ({exc.code})') from None
        except OSError as exc:
            raise TimeoutError('GCE request timed out or failed') from exc

    def describe(self, policy):
        url = (
            f'https://compute.googleapis.com/compute/v1/projects/{urllib.parse.quote(policy.project)}'
            f'/zones/{urllib.parse.quote(policy.zone)}/instances/{urllib.parse.quote(policy.instance)}'
        )
        doc = self._gce_request('GET', url)
        has_local_ssd = any(
            d.get('type') == 'SCRATCH' for d in (doc.get('disks') or []) if isinstance(d, dict)
        )
        return {
            'id': str(doc.get('id', '')),
            'status': str(doc.get('status', 'UNKNOWN')),
            'started_at': _parse_rfc3339(doc.get('lastStartTimestamp')),
            'has_local_ssd': has_local_ssd,
        }

    def start(self, policy, op_id):
        qs = urllib.parse.urlencode({'requestId': op_id})
        url = (
            f'https://compute.googleapis.com/compute/v1/projects/{urllib.parse.quote(policy.project)}'
            f'/zones/{urllib.parse.quote(policy.zone)}/instances/{urllib.parse.quote(policy.instance)}/start?{qs}'
        )
        self._gce_request('POST', url)

    def stop(self, policy, op_id):
        allow_discard = (
            self.allow_discard_env
            if self.allow_discard_env is not None
            else os.environ.get('US_ALLOW_DISCARD_LOCAL_SSD', '') == '1'
        )
        if policy.preserve_local_ssd:
            params = {'requestId': op_id, 'discardLocalSsd': 'false'}
            api_ver = 'beta'
        else:
            if not allow_discard:
                raise LifecycleError('discardLocalSsd=true requires explicit US_ALLOW_DISCARD_LOCAL_SSD=1')
            params = {'requestId': op_id, 'discardLocalSsd': 'true'}
            api_ver = 'beta'
        qs = urllib.parse.urlencode(params)
        url = (
            f'https://compute.googleapis.com/compute/{api_ver}/projects/{urllib.parse.quote(policy.project)}'
            f'/zones/{urllib.parse.quote(policy.zone)}/instances/{urllib.parse.quote(policy.instance)}/stop?{qs}'
        )
        self._gce_request('POST', url)

    def model_ready(self, policy):
        base = policy.upstream.rstrip('/')
        url = f'{base}/v1/models'
        headers = {'Accept': 'application/json'}
        if self.model_token:
            headers['Authorization'] = f'Bearer {self.model_token}'
        req = urllib.request.Request(url, method='GET', headers=headers)
        try:
            with self._http_open(req, timeout=5, use_ca=True) as resp:
                if getattr(resp, 'status', 200) != 200:
                    return False
                listing = json.loads(resp.read(1_000_000).decode('utf-8'))
                return any(
                    isinstance(entry, dict) and entry.get('id') == policy.model
                    for entry in listing.get('data', [])
                )
        except Exception:
            return False
