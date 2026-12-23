"""Production WSGI app factories for us-commerce and us-watchdog Cloud Run services.

Enforces the Go Sole License Issuer policy: us-license-hook on Hostinger VPS is
the sole Shopify license issuer; Python gateway_app refuses to re-enable Shopify
webhooks.
"""
import json
import os
from account_store import AccountStore
from commerce_http import make_app
from commercial_server import require
from delivery import deliver_one
from lifecycle_config import configure_managed
from rate_limit import rate_limit_app
from readiness_checks import readiness
from structured_logging import logging_app


def configured_store():
    database = require('US_COMMERCE_DB')
    return AccountStore(database)


def instrument(app, controller, *, service):
    policies = getattr(controller, 'policies', {})
    project = next((getattr(p, 'project', None) for p in policies.values()), None)
    return logging_app(rate_limit_app(app, service=service), project=project)


def gateway_app():
    enabled = os.environ.get('US_SHOPIFY_ENABLED', 'false').strip().lower()
    if enabled not in ('true', 'false'):
        raise RuntimeError('invalid Shopify integration state')
    if enabled == 'true':
        raise RuntimeError('Go us-license-hook is the sole license issuer; Python Shopify webhooks cannot be enabled')

    store = configured_store()
    upstream, controller = configure_managed(store, require('US_WORKERS_CONFIG'), True)
    license_secret = require('US_LICENSE_SECRET')
    if len(license_secret) < 32:
        raise RuntimeError('production signing keys must be at least 32 characters')
    products = json.loads(require('US_CREDIT_PRODUCTS'))
    if not products:
        raise RuntimeError('verified credit catalog required')

    image_engine = None
    if os.environ.get('US_IMAGE_ENGINE_ENABLED', 'false').strip().lower() == 'true':
        from image_engine import create_default_image_engine
        image_engine = create_default_image_engine(controller=controller)

    app = make_app(
        store,
        b'',
        license_secret.encode('utf-8'),
        require('SHOPIFY_SHOP'),
        upstream,
        products,
        webhooks_enabled=False,
        controller=controller,
        image_engine=image_engine,
    )
    return instrument(app, controller, service='commerce')


def make_watchdog_app(controller, store=None, send=None):
    def app(env, start):
        status = '404 Not Found'
        doc = {'error': 'route'}
        method = env.get('REQUEST_METHOD', 'GET')
        path = env.get('PATH_INFO', '/')
        if method == 'GET' and path in ('/health', '/healthz'):
            status = '200 OK'
            doc = {'ok': True}  # Probe cannot wake or extend leases.
        elif method == 'GET' and path in ('/ready', '/readyz'):
            ok, checks = readiness(
                getattr(controller, 'store', None),
                configured=bool(getattr(controller, 'policies', None)),
            )
            status = '200 OK' if ok else '503 Service Unavailable'
            doc = {'ready': ok, 'checks': checks}
        elif method == 'POST' and path == '/internal/reconcile':
            try:
                if int(env.get('CONTENT_LENGTH') or 0) > 1024:
                    raise ValueError('size')
                results = controller.reconcile(external=True)
                delivered = 0
                if store is not None and callable(send):
                    while delivered < 10 and deliver_one(store, send):
                        delivered += 1
                status = '200 OK'
                doc = {'ok': True, 'workers': results, 'delivered': delivered}
            except ValueError:
                status = '400 Bad Request'
                doc = {'error': 'invalid request'}
            except Exception:
                status = '503 Service Unavailable'
                doc = {'error': 'reconciliation unavailable'}
        raw = json.dumps(doc, separators=(',', ':')).encode('utf-8')
        start(
            status,
            [
                ('Content-Type', 'application/json'),
                ('Cache-Control', 'no-store'),
                ('Content-Length', str(len(raw))),
            ],
        )
        return [raw]

    return instrument(app, controller, service='watchdog')


def watchdog_app():
    store = configured_store()
    _, controller = configure_managed(store, require('US_WORKERS_CONFIG'), True)
    return make_watchdog_app(controller, store=store)
