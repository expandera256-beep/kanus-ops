"""Shopify webhook HMAC verification, idempotent license ledger, and reversals."""
import base64
import decimal
import hashlib
import hmac
import json
import secrets
import time
from account_store import _hash


# Verified default product allowlist (mirrors kanus.org live/test SKU map).
DEFAULT_PRODUCTS = {
    '15424693010660': {'prompts': 200, 'valid_days': 30, 'sku': 'US-MONTHLY-200'},
    '15424693108964': {'prompts': 10, 'valid_days': 1, 'sku': 'US-HOUR-1'},
}


def _b64url(raw):
    return base64.urlsafe_b64encode(raw).decode('ascii').rstrip('=')


def issue_license(secret, prompts, exp, kind='sub'):
    if not isinstance(secret, (bytes, bytearray)) or not secret:
        raise ValueError('license secret required')
    if type(prompts) is not int or not 1 <= prompts <= 100000:
        raise ValueError('invalid prompt count')
    if type(exp) is not int or exp <= 0:
        raise ValueError('invalid expiry')
    payload = {
        'kind': kind,
        'prompts': prompts,
        'exp': exp,
        'jti': secrets.token_hex(12),
    }
    body = _b64url(json.dumps(payload, separators=(',', ':'), sort_keys=True).encode('utf-8'))
    sig = _b64url(hmac.new(bytes(secret), body.encode('ascii'), hashlib.sha256).digest())
    return f'us1.{body}.{sig}'


def verify_shopify_hmac(raw_body, signature_b64, webhook_secret):
    if not isinstance(raw_body, (bytes, bytearray)):
        raise ValueError('raw body bytes required')
    if not isinstance(webhook_secret, (bytes, bytearray)) or not webhook_secret:
        raise ValueError('webhook secret required')
    if not isinstance(signature_b64, str) or not signature_b64.strip():
        raise ValueError('missing webhook signature')
    expected = base64.b64encode(
        hmac.new(bytes(webhook_secret), bytes(raw_body), hashlib.sha256).digest()
    ).decode('ascii')
    if not hmac.compare_digest(expected, signature_b64.strip()):
        raise ValueError('invalid webhook signature')


def validate_credit_products(catalog):
    if catalog is None:
        return {}
    if not isinstance(catalog, dict):
        raise ValueError('credit catalog must be an object')
    validated = {}
    for variant_id, spec in catalog.items():
        if not isinstance(variant_id, str) or not variant_id.isdecimal():
            raise ValueError('invalid variant id in credit catalog')
        if not isinstance(spec, dict):
            raise ValueError('invalid catalog entry')
        prompts = spec.get('prompts')
        price_minor = spec.get('price_minor')
        valid_days = spec.get('valid_days')
        currency = spec.get('currency')
        if (type(prompts) is not int or not 1 <= prompts <= 100000
                or type(price_minor) is not int or price_minor <= 0
                or type(valid_days) is not int or not 1 <= valid_days <= 3650
                or not isinstance(currency, str) or len(currency) != 3 or not currency.isalpha()):
            raise ValueError('invalid credit catalog values')
        validated[variant_id] = {
            'prompts': prompts,
            'price_minor': price_minor,
            'valid_days': valid_days,
            'currency': currency.upper(),
        }
    return validated


def _price_to_minor(price_value):
    try:
        dec = decimal.Decimal(str(price_value).strip())
    except (decimal.InvalidOperation, ValueError) as exc:
        raise ValueError('invalid line item price') from exc
    if not dec.is_finite() or dec <= 0:
        raise ValueError('invalid line item price')
    minor = dec * 100
    if minor != int(minor):
        raise ValueError('non-integer minor units')
    return int(minor)


def _resolve_order_entitlements(order, catalog):
    items = order.get('line_items')
    if not isinstance(items, list) or not items:
        raise ValueError('order has no line items')
    order_currency = str(order.get('currency', '') or '').strip().upper()
    entitlements = []
    for item in items:
        if not isinstance(item, dict):
            raise ValueError('invalid line item')
        qty = item.get('quantity')
        if type(qty) is not int or not 1 <= qty <= 50:
            raise ValueError('invalid line item quantity')
        variant_id = item.get('variant_id')
        product_id = item.get('product_id')
        matched = None
        if catalog and variant_id is not None and str(variant_id) in catalog:
            spec = catalog[str(variant_id)]
            discounts = item.get('discount_allocations')
            if discounts:
                raise ValueError('discounted credit packs are not automatically issued')
            if order_currency and order_currency != spec['currency']:
                raise ValueError('currency mismatch')
            if _price_to_minor(item.get('price', '')) != spec['price_minor']:
                raise ValueError('price mismatch')
            matched = (spec['prompts'], spec['valid_days'])
        elif product_id is not None and str(product_id) in DEFAULT_PRODUCTS:
            spec = DEFAULT_PRODUCTS[str(product_id)]
            matched = (spec['prompts'], spec['valid_days'])
        else:
            raise ValueError('unrecognized product or variant')
        for _ in range(qty):
            entitlements.append(matched)
    return entitlements


def receive_paid_order(store, raw_body, signature, webhook_secret, license_secret, catalog=None, now=None):
    verify_shopify_hmac(raw_body, signature, webhook_secret)
    validated_catalog = validate_credit_products(catalog)
    try:
        order = json.loads(raw_body.decode('utf-8'))
    except (UnicodeDecodeError, ValueError) as exc:
        raise ValueError('invalid json payload') from exc
    if not isinstance(order, dict):
        raise ValueError('invalid order payload')
    order_id = order.get('id')
    email = str(order.get('email', '') or '').strip().lower()
    if order_id is None or str(order_id).strip() == '':
        raise ValueError('missing order id')
    if not 3 <= len(email) <= 254 or '@' not in email:
        raise ValueError('invalid customer email')
    if order.get('financial_status') != 'paid':
        raise ValueError('order is not paid')
    order_key = str(order_id)
    body_hash = hashlib.sha256(raw_body).hexdigest()
    moment = int(time.time() if now is None else now)

    entitlements = _resolve_order_entitlements(order, validated_catalog)

    with store._db() as db:
        db.execute('BEGIN IMMEDIATE')
        try:
            existing = db.execute(
                'SELECT body_hash FROM webhook_orders WHERE order_id=?', (order_key,)
            ).fetchone()
            if existing:
                if not hmac.compare_digest(existing[0], body_hash):
                    raise ValueError('conflicting order payload for existing order id')
                rows = db.execute(
                    'SELECT token FROM issued_licenses WHERE order_id=? ORDER BY license_hash',
                    (order_key,),
                ).fetchall()
                db.execute('COMMIT')
                return [r[0] for r in rows]

            tokens = []
            for prompts, valid_days in entitlements:
                exp = moment + valid_days * 86400
                tok = issue_license(license_secret, prompts, exp)
                tokens.append(tok)

            db.execute('INSERT INTO webhook_orders(order_id, body_hash) VALUES(?,?)', (order_key, body_hash))
            for tok in tokens:
                db.execute(
                    'INSERT INTO issued_licenses(license_hash, order_id, token, email, status) VALUES(?,?,?,?,?)',
                    (_hash(tok), order_key, tok, email, 'active'),
                )
            db.execute(
                "INSERT INTO delivery_jobs(order_id, email, state, lease_until) VALUES(?,?,'pending',0)",
                (order_key, email),
            )
            ordered = [
                r[0]
                for r in db.execute(
                    'SELECT token FROM issued_licenses WHERE order_id=? ORDER BY license_hash',
                    (order_key,),
                ).fetchall()
            ]
            db.execute('COMMIT')
            return ordered
        except Exception:
            db.execute('ROLLBACK')
            raise


def _revoke_order(store, order_key):
    with store._db() as db:
        db.execute('BEGIN IMMEDIATE')
        try:
            changed = db.execute(
                "UPDATE issued_licenses SET status='revoked' WHERE order_id=? AND status='active'",
                (order_key,),
            ).rowcount
            db.execute(
                "UPDATE delivery_jobs SET state='cancelled', lease_until=0 WHERE order_id=? AND state IN ('pending','sending')",
                (order_key,),
            )
            db.execute('COMMIT')
            return int(changed)
        except Exception:
            db.execute('ROLLBACK')
            raise


def receive_cancelled_order(store, raw_body, signature, webhook_secret):
    verify_shopify_hmac(raw_body, signature, webhook_secret)
    try:
        order = json.loads(raw_body.decode('utf-8'))
    except (UnicodeDecodeError, ValueError) as exc:
        raise ValueError('invalid json payload') from exc
    if not isinstance(order, dict) or order.get('id') is None or not order.get('cancelled_at'):
        raise ValueError('invalid cancelled order payload')
    return _revoke_order(store, str(order['id']))


def receive_full_refund(store, raw_body, signature, webhook_secret):
    verify_shopify_hmac(raw_body, signature, webhook_secret)
    try:
        order = json.loads(raw_body.decode('utf-8'))
    except (UnicodeDecodeError, ValueError) as exc:
        raise ValueError('invalid json payload') from exc
    if not isinstance(order, dict) or order.get('id') is None:
        raise ValueError('invalid refund payload')
    if order.get('financial_status') != 'refunded':
        raise ValueError('only full refunds are automatically revoked')
    return _revoke_order(store, str(order['id']))
