"""Core account, license verification, session, and auth throttling tests."""
import hashlib
import tempfile
import unittest
from pathlib import Path
from account_store import AccountStore, verify_license
from shopify_ledger import issue_license


class AccountsTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.store = AccountStore(Path(self.tmp.name) / 'accounts.db')
        self.secret = b'test-license-secret-32-bytes-long!'
        self.token = issue_license(self.secret, prompts=3, exp=2000, kind='sub')
        with self.store._db() as db:
            db.execute(
                'INSERT INTO issued_licenses(license_hash,order_id,token,email,status) VALUES(?,?,?,?,?)',
                (hashlib.sha256(self.token.encode()).hexdigest(), 'ord-1', self.token, 'u@example.com', 'active'),
            )

    def test_register_login_and_quota_exhaustion(self):
        doc = verify_license(self.token, self.secret, now=1000)
        self.assertEqual(doc['prompts'], 3)
        self.store.register('u@example.com', 'strong-password-123', self.token, self.secret, now=1000)
        session = self.store.login('u@example.com', 'strong-password-123', now=1001)
        self.assertEqual(self.store.balance(session, now=1002), 3)
        self.assertEqual(self.store.charge_prompt(session, 'req-00001', now=1003), 2)
        with self.assertRaises(ValueError):
            self.store.charge_prompt(session, 'req-00001', now=1004)
        self.assertEqual(self.store.charge_prompt(session, 'req-00002', now=1005), 1)
        self.assertEqual(self.store.charge_prompt(session, 'req-00003', now=1006), 0)
        with self.assertRaises(ValueError):
            self.store.charge_prompt(session, 'req-00004', now=1007)

    def test_auth_rate_limit(self):
        for _ in range(10):
            self.store.check_auth_rate('login:127.0.0.1:u@example.com', now=1000)
        with self.assertRaises(ValueError):
            self.store.check_auth_rate('login:127.0.0.1:u@example.com', now=1050)
        self.store.check_auth_rate('login:127.0.0.1:u@example.com', now=1301)


if __name__ == '__main__':
    unittest.main()
