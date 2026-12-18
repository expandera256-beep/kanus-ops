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
  root, _ := os.Getwd()
  // wipe prior local admin for clean bootstrap of this deliverable
  _ = os.RemoveAll(filepath.Join(root, ".uspanel"))
  email, pass, err := BootstrapLocalAdmin(root, "admin@kanus.local", "")
  if err != nil {
    t.Fatal(err)
  }
  out := filepath.Join(root, "evidence", "local-admin-credentials.txt")
  body := fmt.Sprintf("email=%s\npassword=%s\nstore=%s\nnote=offline local admin only; not a live kanus.org account\n",
    email, pass, localAccountsPath(root))
  if err := os.WriteFile(out, []byte(body), 0o600); err != nil {
    t.Fatal(err)
  }
  t.Log(out)
}
