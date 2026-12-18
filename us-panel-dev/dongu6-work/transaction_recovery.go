package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const transactionDir = ".us-transaction"
const transactionRel = transactionDir + "/active.json"

type transactionItem struct {
	Path    string
	Existed bool
	Old     string
	OldHash string
	NewHash string
}
type transactionRecord struct {
	Root  string
	Files []transactionItem
}

func transactionPath(root string) string { return filepath.Join(root, transactionDir, "active.json") }

// Write the recovery description before any target is touched. An existing
// journal blocks new transactions until an operator recovers it.
func beginTransaction(root string, items []proposalBatchItem) error {
	h, err := pinRoot(root)
	if err != nil {
		return err
	}
	defer h.Close()
	return beginTransactionAt(h, root, items)
}

func beginTransactionAt(h *rootHandle, root string, items []proposalBatchItem) error {
	rec := transactionRecord{Root: root}
	for _, it := range items {
		rec.Files = append(rec.Files, transactionItem{Path: it.file.Path, Existed: it.file.Existed, Old: it.file.Old, OldHash: it.file.OldHash, NewHash: hashContent([]byte(it.file.New))})
	}
	data, err := json.Marshal(rec)
	if err != nil || len(data) > 20<<20 {
		return errors.New("işlem kaydı hazırlanamadı")
	}
	f, err := createBeneathExclusiveAt(h, transactionRel)
	if os.IsExist(err) {
		return errors.New("önce kesilen dosya işlemini kurtarın")
	}
	if err != nil {
		return err
	}
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		_ = deleteBeneathAt(h, transactionRel)
		return err
	}
	return nil
}

func pendingTransaction(root string) bool {
	h, err := pinRoot(root)
	if err != nil {
		return true
	}
	defer h.Close()
	return pendingTransactionAt(h, root)
}

func pendingTransactionAt(h *rootHandle, root string) bool {
	f, err := openBeneathAt(h, root, transactionRel)
	if f != nil {
		_ = f.Close()
	}
	return err == nil || !os.IsNotExist(err)
}

// This is recovery, not cross-file atomic visibility. External writers and
// power-loss durability need stronger OS/filesystem guarantees.
func recoverProposalBatch(root string) error {
	proposalBatchMu.Lock()
	defer proposalBatchMu.Unlock()
	h, err := pinRoot(root)
	if err != nil {
		return err
	}
	defer h.Close()
	return recoverProposalBatchAt(h, root)
}

// The caller owns h and serializes recovery against proposal commits.
func recoverProposalBatchAt(h *rootHandle, root string) error {
	data, exists, err := readPinned(h, root, transactionRel, 20<<20)
	if err != nil {
		return fmt.Errorf("işlem kaydı okunamıyor: %w", err)
	}
	if !exists {
		return errors.New("işlem kaydı okunamıyor")
	}
	var rec transactionRecord
	if json.Unmarshal(data, &rec) != nil || rec.Root != root || len(rec.Files) == 0 || len(rec.Files) > 100 {
		return errors.New("işlem kaydı geçersiz")
	}
	seen := map[string]bool{}
	for _, item := range rec.Files {
		key := strings.ToLower(item.Path)
		if seen[key] {
			return errors.New("yinelenen işlem yolu")
		}
		seen[key] = true
		if !validProposalPath(item.Path) || len(item.NewHash) != 64 || item.Existed && hashContent([]byte(item.Old)) != item.OldHash {
			return errors.New("işlem kaydı geçersiz")
		}
		current, e := readProposalFileAt(h, root, item.Path)
		if item.Existed && e == nil && hashContent(current) == item.OldHash {
			continue
		}
		if !item.Existed && os.IsNotExist(e) {
			continue
		}
		if e != nil {
			return fmt.Errorf("dosya dışarıdan değişmiş: %s: %w", item.Path, e)
		}
		if hashContent(current) != item.NewHash {
			return fmt.Errorf("dosya dışarıdan değişmiş: %s", item.Path)
		}
	}
	for i := len(rec.Files) - 1; i >= 0; i-- {
		item := rec.Files[i]
		current, e := readProposalFileAt(h, root, item.Path)
		if item.Existed && e == nil && hashContent(current) == item.OldHash {
			continue
		}
		if !item.Existed && os.IsNotExist(e) {
			continue
		}
		if e != nil {
			return fmt.Errorf("dosya dışarıdan değişmiş: %s: %w", item.Path, e)
		}
		if hashContent(current) != item.NewHash {
			return fmt.Errorf("dosya dışarıdan değişmiş: %s", item.Path)
		}
		if item.Existed {
			e = writeModelFileAt(h, root, item.Path, []byte(item.Old))
		} else {
			e = deleteBeneathAt(h, item.Path)
		}
		if e != nil {
			return fmt.Errorf("%s kurtarılamadı: %w", item.Path, e)
		}
	}
	return deleteBeneathAt(h, transactionRel)
}
