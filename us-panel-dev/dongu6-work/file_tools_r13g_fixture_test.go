package main

import (
	"os"
	"path/filepath"
	"testing"
)

func r13gPin(t *testing.T, root string) *rootHandle {
	t.Helper()
	h, err := pinRoot(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { h.Close() })
	return h
}

// Test-only recreation of the removed recordChange path wrapper.
// Documents that a fresh pinRoot after ancestor-swap still follows the path.
func r13gFreshPinRecordChange(root, rel string, next []byte) (string, error) {
	h, err := pinRoot(root)
	if err != nil {
		return "", err
	}
	defer h.Close()
	name, err := recordChangeAt(h, root, rel, next)
	if err != nil {
		return "", err
	}
	return filepath.Join(root, name), nil
}

func gRecord(h *rootHandle, root, rel string, next []byte) (string, error) {
	return recordChangeAt(h, root, rel, next)
}

func gUndo(h *rootHandle, root string) (string, error) {
	return undoLastChangeAt(h, root)
}

func gPage(h *rootHandle, root string, offset, limit int) ([]string, bool, error) {
	return workspacePageAt(h, root, offset, limit)
}

func gNames(h *rootHandle, root string) []string {
	return workspaceNamesAt(h, root)
}

func gOpen(h *rootHandle, root, rel string) (*os.File, error) {
	return openBeneathAt(h, root, rel)
}

func gWrite(h *rootHandle, root, rel string, data []byte) error {
	return writeBeneathAt(h, root, rel, data)
}

func gDelete(h *rootHandle, _, rel string) error {
	return deleteBeneathAt(h, rel)
}
