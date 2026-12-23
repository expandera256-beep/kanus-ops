"""WSGI commerce, account, Shopify webhook, and metered inference HTTP gateway."""
import hashlib
import io
import json
import secrets
import ssl
import urllib.error
import urllib.parse
import urllib.request
from account_store import AccountStore
from metering_stream import ClosingBody, CompletionReceipt
from readiness_checks import readiness
from shopify_ledger import (
    receive_cancelled_order,
    receive_full_refund,
    receive_paid_order,
    validate_credit_products,
)

MAX_REQUEST_BODY = 128 * 1024
MAX_PROMPT_BYTES = 32768
MAX_OUTPUT_TOKENS = 2048


class _NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None


class LocalModelClient:
    def __init__(self, base_url, token=None, ca_file=None):
        parsed = urllib.parse.urlparse(base_url)
        if parsed.scheme not in ('http', 'https') or not parsed.netloc:
            raise ValueError('invalid upstream model URL')
        self.base_url = base_url.rstrip('/')
        self.token = token or ''
        handlers = [urllib.request.ProxyHandler({}), _NoRedirect()]
        if parsed.scheme == 'https' and ca_file:
            ctx = ssl.create_default_context(cafile=ca_file)
            handlers.append(urllib.request.HTTPSHandler(context=ctx))
        self.opener = urllib.request.build_opener(*handlers)

    def _headers(self, content_type=None):
        headers = {'Accept': 'application/json, text/event-stream'}
        if content_type:
            headers['Content-Type'] = content_type
        if self.token:
            headers['Authorization'] = f'Bearer {self.token}'
        return headers

    def __call__(self, raw_body):
        req = urllib.request.Request(
            f'{self.base_url}/v1/chat/completions',
            data=raw_body,
            method='POST',
            headers=self._headers('application/json'),
        )
        return self.opener.open(req, timeout=600)

    def models(self):
        req = urllib.request.Request(
            f'{self.base_url}/v1/models',
            method='GET',
            headers=self._headers(),
        )
        return self.opener.open(req, timeout=10)


def local_model_client(base_url, token=None, ca_file=None):
    return LocalModelClient(base_url, token=token, ca_file=ca_file)


def _read_body(env, limit=MAX_REQUEST_BODY):
    try:
        length = int(env.get('CONTENT_LENGTH') or 0)
    except ValueError as exc:
        raise ValueError('invalid content length') from exc
    if length < 0 or length > limit:
        raise ValueError('request body too large')
    stream = env.get('wsgi.input')
    if stream is None:
        return b''
    data = stream.read(length + 1) if length else stream.read(limit + 1)
    if len(data) > limit:
        raise ValueError('request body too large')
    return data


def _bearer_token(env):
    auth = env.get('HTTP_AUTHORIZATION', '')
    if not auth.startswith('Bearer '):
        raise ValueError('missing bearer token')
    token = auth[7:].strip()
    if not token or len(token) > 256:
        raise ValueError('invalid bearer token')
    return token


def _validate_chat_payload(doc):
    if not isinstance(doc, dict):
        raise ValueError('invalid model request')
    model = doc.get('model')
    if not isinstance(model, str) or not 1 <= len(model) <= 128:
        raise ValueError('invalid model name')
    messages = doc.get('messages')
    if not isinstance(messages, list) or not messages or len(messages) > 256:
        raise ValueError('messages required')
    total_bytes = 0
    for msg in messages:
        if not isinstance(msg, dict) or not isinstance(msg.get('role'), str):
            raise ValueError('invalid message')
        content = msg.get('content', '')
        if isinstance(content, str):
            total_bytes += len(content.encode('utf-8'))
        elif isinstance(content, list):
            for part in content:
                if isinstance(part, dict) and isinstance(part.get('text'), str):
                    total_bytes += len(part['text'].encode('utf-8'))
        else:
            raise ValueError('invalid message content')
        if total_bytes > MAX_PROMPT_BYTES:
            raise ValueError('prompt exceeds 32 KiB limit')
    max_tokens = doc.get('max_tokens')
    if max_tokens is not None:
        if type(max_tokens) is not int or not 1 <= max_tokens <= MAX_OUTPUT_TOKENS:
            raise ValueError('max_tokens out of bounds')
    n = doc.get('n')
    if n is not None and n != 1:
        raise ValueError('only n=1 is supported for chat completions')


def make_app(
    store,
    webhook_secret,
    license_secret,
    shop_domain,
    upstream,
    catalog=None,
    webhooks_enabled=True,
    controller=None,
    image_engine=None,
):
    if webhooks_enabled and not webhook_secret:
        raise ValueError('webhook_secret is required when webhooks_enabled=True')
    if not license_secret:
        raise ValueError('license_secret is required')
    validated_catalog = validate_credit_products(catalog) if catalog is not None else None
    canonical_shop = (shop_domain or '').strip().lower()
    active_controller = controller or getattr(upstream, 'controller', None)

    def app(env, start):
        def respond(status, payload, extra_headers=None):
            data = json.dumps(payload, separators=(',', ':')).encode('utf-8')
            headers = [
                ('Content-Type', 'application/json'),
                ('Cache-Control', 'no-store'),
                ('Content-Length', str(len(data))),
            ]
            if extra_headers:
                headers.extend(extra_headers)
            start(status, headers)
            return [data]

        method = env.get('REQUEST_METHOD', 'GET')
        path = env.get('PATH_INFO', '/')
        remote_ip = env.get('REMOTE_ADDR', 'unknown')

        try:
            if method == 'GET' and path in ('/health', '/healthz'):
                # Read-only: does not contact the model, create a reservation,
                # or refresh the independent watchdog heartbeat.
                return respond('200 OK', {'ok': True, 'shopify_webhooks': webhooks_enabled})

            if method == 'GET' and path in ('/ready', '/readyz'):
                ok, checks = readiness(store, configured=upstream is not None)
                return respond(
                    '200 OK' if ok else '503 Service Unavailable',
                    {'ready': ok, 'checks': checks},
                )

            if path == '/webhooks/shopify':
                if not webhooks_enabled:
                    return respond('503 Service Unavailable', {'error': 'shopify integration not configured'})
                if method != 'POST':
                    return respond('405 Method Not Allowed', {'error': 'method not allowed'})
                shop = env.get('HTTP_X_SHOPIFY_SHOP_DOMAIN', '').strip().lower()
                if not shop or shop != canonical_shop:
                    return respond('403 Forbidden', {'error': 'shop domain mismatch'})
                topic = env.get('HTTP_X_SHOPIFY_TOPIC', '').strip().lower()
                sig = env.get('HTTP_X_SHOPIFY_HMAC_SHA256', '')
                raw = _read_body(env, limit=512 * 1024)
                if topic == 'orders/paid':
                    keys = receive_paid_order(
                        store, raw, sig, webhook_secret, license_secret, catalog=validated_catalog
                    )
                    return respond('200 OK', {'ok': True, 'issued': len(keys)})
                if topic == 'orders/cancelled':
                    revoked = receive_cancelled_order(store, raw, sig, webhook_secret)
                    return respond('200 OK', {'ok': True, 'revoked': revoked})
                if topic in ('orders/updated', 'refunds/create'):
                    revoked = receive_full_refund(store, raw, sig, webhook_secret)
                    return respond('200 OK', {'ok': True, 'revoked': revoked})
                return respond('400 Bad Request', {'error': 'unsupported webhook topic'})

            if method == 'GET' and path == '/v1/models':
                session = _bearer_token(env)
                store.balance(session)  # Authenticate without waking GPU.
                models_fn = getattr(upstream, 'models', None)
                if not callable(models_fn):
                    return respond('200 OK', {'data': []})
                resp = models_fn()
                try:
                    raw = resp.read(1_000_001)
                    if len(raw) > 1_000_000:
                        return respond('502 Bad Gateway', {'error': 'model metadata too large'})
                    data = json.loads(raw.decode('utf-8'))
                finally:
                    resp.close()
                return respond('200 OK', data)

            if method == 'POST' and path == '/account/register':
                store.check_auth_rate(f'register:{remote_ip}')
                doc = json.loads(_read_body(env).decode('utf-8'))
                store.register(doc['email'], doc['password'], doc['license'], license_secret)
                return respond('201 Created', {'ok': True})

            if method == 'POST' and path == '/account/login':
                doc = json.loads(_read_body(env).decode('utf-8'))
                email_key = str(doc.get('email', '')).strip().lower()
                store.check_auth_rate(f'login:{remote_ip}:{email_key}')
                session = store.login(doc['email'], doc['password'])
                return respond('200 OK', {'session': session})

            if path == '/account/balance' and method in ('GET', 'POST'):
                session = _bearer_token(env)
                return respond('200 OK', {'remaining': store.balance(session)})

            if method == 'POST' and path == '/account/redeem':
                session = _bearer_token(env)
                doc = json.loads(_read_body(env).decode('utf-8'))
                added = store.redeem_pack(session, doc['license'], license_secret)
                return respond('200 OK', {'added': added, 'remaining': store.balance(session)})

            if path == '/account/requests' and method in ('GET', 'POST'):
                session = _bearer_token(env)
                return respond('200 OK', {'requests': store.request_history(session)})

            if path == '/account/workers' and method in ('GET', 'POST'):
                session = _bearer_token(env)
                store.balance(session)
                workers = active_controller.snapshot(live=False) if active_controller else []
                return respond('200 OK', {'workers': workers})

            if method == 'POST' and path == '/v1/chat/completions':
                session = _bearer_token(env)
                raw = _read_body(env)
                doc = json.loads(raw.decode('utf-8'))
                _validate_chat_payload(doc)
                req_id = env.get('HTTP_X_US_REQUEST_ID', '').strip() or f'req-{secrets.token_hex(12)}'
                fingerprint = hashlib.sha256(raw).hexdigest()
                reservation, _remaining = store.reserve_prompt(session, req_id, fingerprint)

                try:
                    if hasattr(upstream, 'metered'):
                        resp = upstream.metered(raw, reservation)
                    else:
                        resp = upstream(raw)
                except Exception:
                    store.finish_reservation(reservation, False)
                    return respond('502 Bad Gateway', {'error': 'upstream inference unavailable'})

                content_type = resp.headers.get('Content-Type', 'application/json')
                receipt = CompletionReceipt(content_type)
                settled = {'done': False}

                def settle(success):
                    if not settled['done']:
                        settled['done'] = True
                        store.finish_reservation(reservation, bool(success))

                def cleanup():
                    try:
                        resp.close()
                    finally:
                        if not settled['done']:
                            settle(False)

                def stream_body():
                    try:
                        reader = getattr(resp, 'read1', None) or resp.read
                        while True:
                            chunk = reader(8192)
                            if not chunk:
                                break
                            receipt.feed(chunk)
                            yield chunk
                        ok = receipt.complete()
                        settle(ok)
                    except BaseException:
                        settle(False)
                        raise

                start(
                    '200 OK',
                    [
                        ('Content-Type', content_type),
                        ('Cache-Control', 'no-store'),
                    ],
                )
                return ClosingBody(stream_body(), cleanup)

            if method == 'POST' and path == '/v1/image':
                if image_engine is None:
                    return respond('503 Service Unavailable', {'error': 'image inference engine not configured'})
                session = _bearer_token(env)
                raw = _read_body(env)
                doc = json.loads(raw.decode('utf-8'))
                req_id = env.get('HTTP_X_US_REQUEST_ID', '').strip() or f'img-{secrets.token_hex(12)}'
                image_engine.validate_request(doc)
                fingerprint = hashlib.sha256(raw).hexdigest()
                reservation, remaining = store.reserve_prompt(session, req_id, fingerprint)
                try:
                    result = image_engine.generate(doc, reservation=reservation, request_id=req_id)
                except Exception as exc:
                    store.finish_reservation(reservation, False)
                    status = '400 Bad Request' if isinstance(exc, ValueError) else '503 Service Unavailable'
                    return respond(status, {'error': str(exc)})
                store.finish_reservation(reservation, True)
                result['remaining_credits'] = remaining
                return respond('200 OK', result)

            return respond('404 Not Found', {'error': 'not found'})

        except (ValueError, KeyError, TypeError, UnicodeDecodeError) as exc:
            msg = str(exc)
            if msg in ('missing bearer token', 'invalid bearer token', 'session expired', 'invalid credentials'):
                return respond('401 Unauthorized', {'error': msg})
            if msg == 'rate limited':
                return respond('429 Too Many Requests', {'error': msg}, [('Retry-After', '300')])
            return respond('400 Bad Request', {'error': msg})
        except Exception:
            return respond('500 Internal Server Error', {'error': 'internal server error'})

    return app
