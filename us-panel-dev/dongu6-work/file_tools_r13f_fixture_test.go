package main

import "path/filepath"

// Test-only path entry for pre-existing fixture setup; never a production writer.
func r13fWriteFixture(root, full string, data []byte) error {
	h, err := pinRoot(root)
	if err != nil {
		return err
	}
	defer h.Close()
	rel, err := filepath.Rel(root, full)
	if err != nil {
		return err
	}
	return writeModelFileAt(h, root, rel, data)
}

func fWriter(name string, h *rootHandle, r, rel string, b []byte) error {
	if name == "model" {
		return writeModelFileAt(h, r, rel, b)
	}
	return writeBeneathAt(h, r, rel, b)
}
func fSnapshot(h *rootHandle, r, rel string) ([]byte, string, error) {
	return sourceSnapshotAt(h, r, rel)
}
func fLaunch(h *rootHandle, r string) bool { _, ok := launchFromGoAt(h, r); return ok }
func fNode(h *rootHandle, r string) string { _, _, reason := nodeTestCommandAt(h, r); return reason }
