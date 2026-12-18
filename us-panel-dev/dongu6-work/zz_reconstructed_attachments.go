// RECONSTRUCTED — NOT ORIGINAL (Döngü commercial, 2026-12-18)
// Capacity matches published .12 attachment limits (PUBLICATION.json), not
// experimental panel/ (8×32KiB). This is not proof of original source continuity.

package main

import (
	"os"
	"strings"
)

// .12 attachments-connections product capacity (kanus.org publication record).
const (
	attachMaxFiles     = 12
	attachMaxFileBytes = 262144  // 256 KiB
	attachMaxTotalBytes = 1048576 // 1 MiB
)

func (s *session) attachBudgetUsed() (files int, total int64) {
	files = len(s.attached)
	for _, rel := range s.attached {
		full, err := s.safePath(rel)
		if err != nil {
			continue
		}
		info, err := os.Stat(full)
		if err != nil || info.IsDir() {
			continue
		}
		total += info.Size()
	}
	return files, total
}

// attachWithLimits enforces .12 file-count and byte budgets before linking a path.
func (s *session) attachWithLimits(rel string) {
	rel = strings.TrimSpace(rel)
	if rel == "" {
		s.notice = "Dosya seçilmedi."
		return
	}
	full, err := s.safePath(rel)
	if err != nil {
		s.notice = "Dosya klasörün dışında."
		return
	}
	info, err := os.Stat(full)
	if err != nil || info.IsDir() {
		s.notice = "Dosya yok."
		return
	}
	rel = relPath(s.root, full)
	for _, item := range s.attached {
		if item == rel {
			s.notice = ""
			return
		}
	}
	n, used := s.attachBudgetUsed()
	if n >= attachMaxFiles {
		s.notice = "En fazla 12 ek dosya (2026.11.06.12 kapasitesi)."
		return
	}
	if info.Size() > attachMaxFileBytes {
		s.notice = "Dosya 256 KiB sınırını aşıyor."
		return
	}
	if used+info.Size() > attachMaxTotalBytes {
		s.notice = "Ekler toplam 1 MiB sınırını aşıyor."
		return
	}
	s.attached = append(s.attached, rel)
	s.notice = ""
	s.noteLog("işlem", "iliştir "+rel)
	s.syncProject()
}
