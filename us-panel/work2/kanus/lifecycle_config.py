"""Load worker policies and construct managed inference controller + clients."""
import json
import os
from pathlib import Path
from gce_provider import GCEProvider
from inference_lifecycle import LifecycleController, LifecycleStore, WorkerPolicy
from managed_inference import ManagedModelClient


def load_policies(config_path):
    raw = Path(config_path).read_text(encoding='utf-8')
    doc = json.loads(raw)
    if not isinstance(doc, dict) or doc.get('version') != 1 or not isinstance(doc.get('workers'), list) or not doc['workers']:
        raise ValueError('invalid workers policy document')
    policies = []
    for entry in doc['workers']:
        if not isinstance(entry, dict):
            raise ValueError('invalid worker entry')
        policies.append(WorkerPolicy(**entry))
    return policies


def configure_managed(store, config_path, production=False, provider=None):
    from commerce_http import local_model_client

    policies = load_policies(config_path)
    ca_file = os.environ.get('US_MODEL_CA_FILE', '').strip() or None
    model_token = os.environ.get('US_MODEL_API_TOKEN', '').strip() or None
    if production:
        for p in policies:
            if not p.upstream.startswith('https://'):
                raise RuntimeError('production worker upstream must use HTTPS')
    gce = provider or GCEProvider(ca_file=ca_file, model_token=model_token)
    lifecycle_store = LifecycleStore(store.path if hasattr(store, 'path') else store)
    authorize = store.reservation_active if hasattr(store, 'reservation_active') else (lambda _r: False)
    controller = LifecycleController(lifecycle_store, gce, policies, authorize)
    clients = {
        p.key: local_model_client(p.upstream, token=model_token, ca_file=ca_file)
        for p in policies
    }
    return ManagedModelClient(controller, clients), controller
