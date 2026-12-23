"""Credit pack redemption and multi-source balance accounting tests."""
import hashlib
import tempfile
import unittest
from pathlib import Path
from account_store import AccountStore
from shopify_ledger import issue_license


class CreditPacksTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.store = AccountStore(Path(self.tmp.name) / 'packs.db')
        self.secret = b'test-license-secret-32-bytes-long!'
        self.base_tok = issue_license(self.secret, prompts=1, exp=2000)
        self.pack_tok = issue_license(self.secret, prompts=5, exp=3000)
        with self.store._db() as db:
            for oid, tok in (('o1', self.base_tok), ('o2', self.pack_tok)):
                db.execute(
                    'INSERT INTO issued_licenses(license_hash,order_id,token,email,status) VALUES(?,?,?,?,?)',
                    (hashlib.sha256(tok.encode()).hexdigest(), oid, tok, 'p@example.com', 'active'),
                )

    def test_redeem_pack_and_drain_order(self):
        self.store.register('p@example.com', 'strong-password-123', self.base_tok, self.secret, now=1000)
        session = self.store.login('p@example.com', 'strong-password-123', now=1001)
        self.assertEqual(self.store.redeem_pack(session, self.pack_tok, self.secret, now=1002), 5)
        self.assertEqual(self.store.balance(session, now=1003), 6)
        with self.assertRaises(ValueError):
            self.store.redeem_pack(session, self.pack_tok, self.secret, now=1004)
        self.assertEqual(self.store.charge_prompt(session, 'req-pack-01', now=1005), 5)
        self.assertEqual(self.store.charge_prompt(session, 'req-pack-02', now=1006), 4)


if __name__ == '__main__':
    unittest.main()
