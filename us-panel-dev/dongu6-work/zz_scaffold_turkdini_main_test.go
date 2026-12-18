// RECONSTRUCTED — NOT ORIGINAL
package main

import (
  "os"
  "path/filepath"
  "testing"
)

func TestDongu6_WriteTurkdiniIntoWorktree(t *testing.T) {
  if os.Getenv("US_WRITE_TURKDINI") != "1" {
    t.Skip("set US_WRITE_TURKDINI=1 to materialize trials/turkdini-com")
  }
  root, _ := os.Getwd()
  spec := trialSpecForDomain("turkdini.com")
  dir, files, err := ScaffoldTrialSite(root, spec)
  if err != nil {
    t.Fatal(err)
  }
  t.Log(dir, len(files))
  // also mirror under evidence
  dest := filepath.Join(root, "evidence", "trials", "turkdini-com")
  _ = os.RemoveAll(dest)
  // re-scaffold into evidence/trials parent as root
  _, _, err = ScaffoldTrialSite(filepath.Join(root, "evidence"), spec)
  if err != nil {
    t.Fatal(err)
  }
}
