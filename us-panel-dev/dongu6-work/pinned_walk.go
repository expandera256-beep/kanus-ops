package main

import (
	"os"
	"path/filepath"
	"sort"
)

// walkPinned enumerates descendants through the existing handle-relative backend.
// Relative names are labels only; callers must also open content through the pin.
// A concurrently replaced directory is reopened beneath h, never by ambient path.
func walkPinned(h *rootHandle, visit func(string, os.DirEntry) error) error {
	return walkPinnedFrom(h, ".", visit)
}

// walkPinnedFrom enumerates a validated relative directory using the same pin.
func walkPinnedFrom(h *rootHandle, start string, visit func(string, os.DirEntry) error) error {
	var walk func(string) error
	walk = func(dir string) error {
		entries, err := readDirBeneathAt(h, dir)
		if err != nil {
			if dir == start {
				return err
			}
			return nil // disappeared or replaced directory: do not follow it
		}
		sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
		for _, entry := range entries {
			if entry.Type()&(os.ModeSymlink|os.ModeIrregular) != 0 {
				continue
			}
			rel := filepath.Join(dir, entry.Name())
			err := visit(rel, entry)
			if err == filepath.SkipDir && entry.IsDir() {
				continue
			}
			if err != nil {
				return err
			}
			if entry.IsDir() {
				if err := walk(rel); err != nil {
					return err
				}
			}
		}
		return nil
	}
	err := walk(start)
	if err == filepath.SkipAll {
		return nil
	}
	return err
}
