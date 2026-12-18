package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// This lock serializes proposal commits inside this process. External editors
// and process crashes are not covered by it.
var proposalBatchMu sync.Mutex

type proposalBatchItem struct {
	file   proposedFile
	full   string
	record string
}

// Proposal paths are canonical relative labels, never authority for IO.
func validProposalPath(rel string) bool {
	return rel != "" && rel != "." && rel != ".." && !filepath.IsAbs(rel) &&
		!strings.HasPrefix(rel, "../") && !strings.ContainsAny(rel, "\\\x00") &&
		filepath.ToSlash(filepath.Clean(rel)) == rel && windowsSafeRel(rel)
}

func readProposalFileAt(h *rootHandle, root, rel string) ([]byte, error) {
	b, exists, err := readPinned(h, root, rel, maxBackupBytes)
	if err == nil && !exists {
		err = os.ErrNotExist
	}
	return b, err
}

func checkProposalVersion(root string, f proposedFile) (string, error) {
	h, err := pinRoot(root)
	if err != nil {
		return "", err
	}
	defer h.Close()
	return checkProposalVersionAt(h, root, f)
}

func checkProposalVersionAt(h *rootHandle, root string, f proposedFile) (string, error) {
	if !validProposalPath(f.Path) {
		return "", errors.New("geçersiz dosya yolu")
	}
	full := filepath.Join(root, f.Path) // display label only
	if !f.Existed {
		file, err := openBeneathAt(h, root, f.Path)
		if file != nil {
			_ = file.Close()
		}
		if os.IsNotExist(err) {
			return full, nil
		}
		return "", fmt.Errorf("yeni dosya artık mevcut veya erişilemiyor: %s", f.Path)
	}
	if hashContent([]byte(f.Old)) != f.OldHash {
		return "", fmt.Errorf("yedek içeriği geçersiz: %s", f.Path)
	}
	b, err := readProposalFileAt(h, root, f.Path)
	if err != nil {
		return "", fmt.Errorf("dosya erişilemiyor: %s: %w", f.Path, err)
	}
	if hashContent(b) != f.OldHash {
		return "", fmt.Errorf("dosya değişmiş: %s", f.Path)
	}
	return full, nil
}

// Preflight and snapshot every file before the first write. If a write fails,
// attempt a conflict-aware rollback and retain history for anything unresolved.
// It is not an atomic multi-file filesystem transaction or crash recovery.
func applyProposalBatch(root string, files []proposedFile, write func(*rootHandle, string, string, []byte) error) (string, error) {
	proposalBatchMu.Lock()
	defer proposalBatchMu.Unlock()
	if len(files) == 0 {
		return "", errors.New("boş öneri")
	}
	h, err := pinRoot(root)
	if err != nil {
		return "", err
	}
	defer h.Close()
	if pendingTransactionAt(h, root) {
		return "", errors.New("önce kesilen dosya işlemini kurtarın")
	}
	if err := checkProposedPython(files); err != nil {
		return "", err
	}
	items := make([]proposalBatchItem, 0, len(files))
	seen := map[string]bool{}
	for _, f := range files {
		if seen[strings.ToLower(f.Path)] || proposalHasReadDirective(f.New) {
			return "", errors.New("yinelenen veya geçersiz dosya önerisi")
		}
		seen[strings.ToLower(f.Path)] = true
		full, err := checkProposalVersionAt(h, root, f)
		if err != nil {
			return "", err
		}
		items = append(items, proposalBatchItem{file: f, full: full})
	}
	cleanup := func() {
		for _, item := range items {
			if item.record != "" {
				_ = deleteBeneathAt(h, item.record)
			}
		}
	}
	for i := range items {
		rec, err := recordChangeAt(h, root, items[i].file.Path, []byte(items[i].file.New))
		if err != nil {
			cleanup()
			return "", fmt.Errorf("yedek oluşturulamadı: %w", err)
		}
		items[i].record = rec
		if _, err = checkProposalVersionAt(h, root, items[i].file); err != nil {
			cleanup()
			return "", err
		}
	}
	if err := beginTransactionAt(h, root, items); err != nil {
		cleanup()
		return "", err
	}
	rollback := func(last int) error {
		var failed []string
		for i := last; i >= 0; i-- {
			it := items[i]
			current, err := readProposalFileAt(h, root, it.file.Path)
			if it.file.Existed && err == nil && hashContent(current) == it.file.OldHash {
				continue
			}
			if !it.file.Existed && os.IsNotExist(err) {
				continue
			}
			if err != nil || hashContent(current) != hashContent([]byte(it.file.New)) {
				failed = append(failed, it.file.Path)
				continue
			}
			if it.file.Existed {
				err = writeModelFileAt(h, root, it.file.Path, []byte(it.file.Old))
			} else {
				err = deleteBeneathAt(h, it.file.Path)
			}
			if err != nil {
				failed = append(failed, it.file.Path)
			}
		}
		if len(failed) > 0 {
			return fmt.Errorf("geri alma tamamlanamadı; geçmiş kayıtları korundu: %s", strings.Join(failed, ", "))
		}
		if err := deleteBeneathAt(h, transactionRel); err != nil {
			return errors.New("dosyalar geri alındı ama işlem kaydı kaldırılamadı")
		}
		cleanup()
		return nil
	}
	for i, it := range items {
		if _, err := checkProposalVersionAt(h, root, it.file); err != nil {
			if r := rollback(i - 1); r != nil {
				return "", fmt.Errorf("%w; %v", err, r)
			}
			return "", err
		}
		// The writer shares the apply handle with preflight, history and rollback.
		err := write(h, root, it.file.Path, []byte(it.file.New))
		if err == nil {
			var written []byte
			written, err = readProposalFileAt(h, root, it.file.Path)
			if err == nil && hashContent(written) != hashContent([]byte(it.file.New)) {
				err = errors.New("yazılan dosya doğrulanamadı")
			}
		}
		if err != nil {
			if r := rollback(i); r != nil {
				return "", fmt.Errorf("%w; %v", err, r)
			}
			return "", fmt.Errorf("%s: %w; önceki yazımlar geri alındı", it.file.Path, err)
		}
	}
	if err := deleteBeneathAt(h, transactionRel); err != nil {
		return "", errors.New("dosyalar yazıldı ancak işlem kaydı kaldırılamadı; kurtarmayı inceleyin")
	}
	names := make([]string, 0, len(items))
	for _, it := range items {
		names = append(names, filepath.ToSlash(it.file.Path))
	}
	return "Model dosyaya yazdı: " + strings.Join(names, ", "), nil
}
