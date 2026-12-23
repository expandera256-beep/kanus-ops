"""Lifecycle state machine, budget enforcement, and GCE discardLocalSsd guard tests."""
import io
import json
import tempfile
import unittest
from pathlib import Path
from gce_provider import GCEProvider
from inference_lifecycle import LifecycleController, LifecycleError, LifecycleStore, WorkerPolicy


class Clock:
    def __init__(self, start=100000):
        self.value = start

    def __call__(self):
        return self.value


class Provider:
    def __init__(self):
        self.status = 'TERMINATED'
        self.ready = False
        self.starts = []
        self.stops = []

    def describe(self, policy):
        return {'id': policy.instance_id, 'status': self.status, 'started_at': None}

    def model_ready(self, policy):
        return self.status == 'RUNNING' and self.ready

    def start(self, policy, op_id):
        self.starts.append(op_id)
        self.status = 'RUNNING'
        self.ready = True

    def stop(self, policy, op_id):
        self.stops.append(op_id)
        self.status = 'TERMINATED'
        self.ready = False


class LifecycleTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.store = LifecycleStore(Path(self.tmp.name) / 'lifecycle.db')
        self.clock = Clock()
        self.provider = Provider()
        self.policy = WorkerPolicy(
            'gpu', 'actual-model', 'project-one', 'europe-west4-b',
            'worker', '123', 'http://127.0.0.1:8080', require_watchdog=False,
        )
        self.allowed = set()
        self.controller = LifecycleController(
            self.store, self.provider, [self.policy],
            lambda r: r in self.allowed, self.clock, lambda _: None,
        )

    def test_unreserved_cannot_wake_and_idle_stops(self):
        with self.assertRaises(LifecycleError):
            self.controller.acquire('unauth-res', 'actual-model')
        self.allowed.add('res-1')
        p, _lease = self.controller.acquire('res-1', 'actual-model')
        self.controller.ensure_ready(p, 'res-1')
        self.assertEqual(len(self.provider.starts), 1)
        self.controller.release(p, 'res-1')
        self.clock.value += p.idle_seconds - 1
        self.controller.reconcile(external=True)
        self.assertEqual(self.provider.stops, [])
        self.clock.value += 2
        self.controller.reconcile(external=True)
        self.assertEqual(len(self.provider.stops), 1)

    def test_snapshot_never_wakes(self):
        snap = self.controller.snapshot(live=True)
        self.assertEqual(snap[0]['provider_status'], 'TERMINATED')
        self.assertEqual(self.provider.starts, [])


class GCEDiscardTest(unittest.TestCase):
    def _policy(self, preserve):
        return WorkerPolicy(
            'ds-a100', 'deepseek-v4.1-flash', 'project-27082a40-6083-4952-9db',
            'europe-west4-b', 'ds-a100', '6979174631840438511', 'https://127.0.0.1:8443',
            preserve_local_ssd=preserve,
        )

    def test_discard_requires_explicit_env_guard(self):
        seen_urls = []

        class FakeOpener:
            def open(self, req, timeout=15):
                seen_urls.append(req.full_url)
                resp = io.BytesIO(b'{}')
                resp.status = 200
                return resp

        prov_blocked = GCEProvider(token_provider=lambda: 'tok', opener=FakeOpener(), allow_discard_env=False)
        with self.assertRaises(LifecycleError):
            prov_blocked.stop(self._policy(False), 'op-1')
        self.assertEqual(seen_urls, [])

        prov_allowed = GCEProvider(token_provider=lambda: 'tok', opener=FakeOpener(), allow_discard_env=True)
        prov_allowed.stop(self._policy(False), 'op-2')
        self.assertIn('discardLocalSsd=true', seen_urls[-1])

        prov_preserve = GCEProvider(token_provider=lambda: 'tok', opener=FakeOpener(), allow_discard_env=False)
        prov_preserve.stop(self._policy(True), 'op-3')
        self.assertIn('discardLocalSsd=false', seen_urls[-1])


if __name__ == '__main__':
    unittest.main()
