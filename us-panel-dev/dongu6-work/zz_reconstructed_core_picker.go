// RECONSTRUCTED — NOT ORIGINAL (Demir t105s392 onaylı yeniden yazım, 2026-12-18)

package main

import (
	"os"
	"path/filepath"
	"strings"
)

func (s *session) openPicker() {
	s.picking = true
	s.writing = false
	if s.browse == "" {
		s.browse = s.root
	}
	s.loadBrowse()
}

func (s *session) loadBrowse() {
	s.picks = nil
	s.pick = 0
	entries, err := os.ReadDir(s.browse)
	if err != nil {
		return
	}
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		p := filepath.Join(s.browse, e.Name())
		if refusedFolder(p) {
			continue
		}
		s.picks = append(s.picks, pickItem{kind: "dir", label: e.Name(), path: p})
	}
}

func (s *session) activatePick() {
	if s.pick < 0 || s.pick >= len(s.picks) {
		return
	}
	item := s.picks[s.pick]
	s.enterPlace(item.path, false)
	s.picking = false
	s.writing = true
}

func (s *session) jumpPick(r rune) {
	low := strings.ToLower(string(r))
	for i, p := range s.picks {
		if strings.HasPrefix(strings.ToLower(p.label), low) {
			s.pick = i
			return
		}
	}
}

func (s *session) enterPlace(path string, _ bool) {
	path = strings.TrimSpace(path)
	if path == "" || refusedFolder(path) {
		s.notice = "Bu klasör açılamaz."
		return
	}
	info, err := os.Stat(path)
	if err != nil || !info.IsDir() {
		s.notice = "Klasör bulunamadı."
		return
	}
	s.ensureDesk()
	if s.root != "" && !samePath(s.root, path) {
		s.syncProject()
		s.saveDesk()
		s.tracks = nil
		s.notes = nil
		s.attached = nil
		s.openPath = ""
		s.openText = ""
		s.repoLine = ""
		s.hubLine = ""
	}
	s.setRoot(path)
	s.browse = s.root
	s.recoverInterruptedTransaction()
	s.noteOpen(s.root)
}

// recoverInterruptedTransaction automatically recovers an interrupted
// .us-transaction journal when opening a workspace root. External edits are
// never overwritten (recoverProposalBatch fails closed on hash mismatch).
func (s *session) recoverInterruptedTransaction() {
	h, abs, err := s.pinnedRoot()
	if err != nil {
		return
	}
	if !pendingTransactionAt(h, abs) {
		return
	}
	if rerr := recoverProposalBatch(abs); rerr != nil {
		s.notice = "Kesilen işlem kurtarılamadı (dış değişiklik korundu): " + rerr.Error()
		s.noteLog("kurtarma", s.notice)
		return
	}
	s.notice = "Kesilen önceki dosya işlemi otomatik kurtarıldı."
	s.noteLog("kurtarma", s.notice)
}
