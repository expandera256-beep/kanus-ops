"""Metered prompt reservation, completion, refund, and operator audit tests."""
import hashlib
import tempfile
import unittest
from pathlib import Path
from account_store import AccountStore
from shopify_ledger import issue_license


class ReservationTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.store = AccountStore(Path(self.tmp.name) / 'res.db')
        self.secret = b'test-license-secret-32-bytes-long!'
        self.tok = issue_license(self.secret, prompts=2, exp=5000)
        with self.store._db() as db:
            db.execute(
                'INSERT INTO issued_licenses(license_hash,order_id,token,email,status) VALUES(?,?,?,?,?)',
                (hashlib.sha256(self.tok.encode()).hexdigest(), 'o-res', self.tok, 'r@example.com', 'active'),
            )
        self.store.register('r@example.com', 'strong-password-123', self.tok, self.secret, now=1000)
        self.session = self.store.login('r@example.com', 'strong-password-123', now=1001)

    def test_reserve_refund_and_complete(self):
        fp = hashlib.sha256(b'payload-1').hexdigest()
        res1, rem = self.store.reserve_prompt(self.session, 'req-res-01', fp, now=1002)
        self.assertEqual(rem, 1)
        self.assertTrue(self.store.reservation_active(res1))
        self.assertEqual(len(self.store.unsettled_requests()), 1)
        self.assertTrue(self.store.finish_reservation(res1, False, now=1003))
        self.assertFalse(self.store.finish_reservation(res1, False, now=1004))
        self.assertEqual(self.store.balance(self.session, now=1005), 2)

        res2, rem2 = self.store.reserve_prompt(self.session, 'req-res-02', fp, now=1006)
        self.assertEqual(rem2, 1)
        self.assertTrue(self.store.finish_reservation(res2, True, now=1007))
        self.assertEqual(self.store.balance(self.session, now=1008), 1)
        hist = self.store.request_history(self.session, now=1009)
        self.assertEqual(len(hist), 2)


if __name__ == '__main__':
    unittest.main()
