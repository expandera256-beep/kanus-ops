// RECONSTRUCTED — NOT ORIGINAL
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestDongu6_WriteAdminCredentials(t *testing.T) {
	if os.Getenv("US_WRITE_ADMIN") != "1" {
		t.Skip("set US_WRITE_ADMIN=1")
	}
	dir := os.Getenv("US_ADMIN_DIR")
	if dir == "" {
		dir = filepath.Join(t.TempDir(), "us-admin-write")
		t.Setenv("US_ADMIN_DIR", dir)
	}
	_ = os.RemoveAll(dir)
	_ = os.RemoveAll(filepath.Join(".", ".uspanel")) // avoid migrate of prior project admin
	email, pass, created, err := EnsurePersistentAdmin(".")
	if err != nil {
		t.Fatal(err)
	}
	if !created || pass == "" {
		_ = os.RemoveAll(dir)
		_ = os.RemoveAll(filepath.Join(".", ".uspanel"))
		email, pass, created, err = EnsurePersistentAdmin(".")
		if err != nil || !created || pass == "" {
			t.Fatalf("recreate: created=%v passLen=%d err=%v", created, len(pass), err)
		}
	}
	out := filepath.Join("evidence", "local-admin-credentials.txt")
	body := fmt.Sprintf("email=%s\npassword=%s\nstore=%s\nscope=persistent-across-versions\nonline_note=set US_GATEWAY_URL=https://... to sync\n",
		email, pass, localAccountsPath(""))
	if err := os.WriteFile(out, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	note, _ := SyncAdminOnline(email, pass)
	t.Log(out, note)
}
