package backup

import (
	"io/fs"
	"path"
	"path/filepath"
	"runtime"
	"strings"

	"client/internal/errs"
	"client/internal/repository"
)

type repositoryManifest struct {
	Format  int
	Records []repositoryRecord
}

type repositoryRecord struct {
	Entry
	CRC64  uint64
	Blocks []repository.BlockID
	Link   string
}

func validateRepositoryManifest(m repositoryManifest, ids []repository.BlockID) error {
	if m.Format != 1 {
		return errs.ErrCorrupted
	}
	entries := make(map[string]Kind, len(m.Records))
	references := make(map[repository.BlockID]bool, len(ids))
	for _, id := range ids {
		references[id] = false
	}
	for _, r := range m.Records {
		if !validRepositoryPath(r.Path) || r.Size < 0 || r.Mode != r.Mode.Perm() {
			return errs.ErrCorrupted.At(r.Path)
		}
		key := repositoryPathKey(r.Path)
		if _, exists := entries[key]; exists {
			return errs.ErrCorrupted.At(r.Path)
		}
		entries[key] = r.Kind
		if err := validateRepositoryRecord(r, references); err != nil {
			return err
		}
	}
	for _, r := range m.Records {
		parent := path.Dir(r.Path)
		if parent != "." && entries[repositoryPathKey(parent)] != KindDir {
			return errs.ErrCorrupted.At(r.Path)
		}
	}
	for _, used := range references {
		if !used {
			return errs.ErrCorrupted
		}
	}
	return nil
}

func validateRepositoryRecord(r repositoryRecord, references map[repository.BlockID]bool) error {
	switch r.Kind {
	case KindFile:
		count := r.Size / repositoryBlockSize
		if r.Size%repositoryBlockSize != 0 {
			count++
		}
		if count != int64(len(r.Blocks)) || r.Link != "" {
			return errs.ErrCorrupted.At(r.Path)
		}
		for _, id := range r.Blocks {
			if _, ok := references[id]; !ok {
				return errs.ErrCorrupted.At(r.Path)
			}
			references[id] = true
		}
	case KindDir:
		if r.Size != 0 || len(r.Blocks) != 0 || r.Link != "" {
			return errs.ErrCorrupted.At(r.Path)
		}
	case KindSymlink:
		if int64(len(r.Link)) != r.Size || len(r.Blocks) != 0 {
			return errs.ErrCorrupted.At(r.Path)
		}
	default:
		return errs.ErrCorrupted.At(r.Path)
	}
	return nil
}

func validRepositoryPath(name string) bool {
	if name == "." || !fs.ValidPath(name) || strings.ContainsRune(name, 0) {
		return false
	}
	if _, err := filepath.Localize(name); err != nil {
		return false
	}
	if runtime.GOOS == "windows" {
		for _, part := range strings.Split(name, "/") {
			if strings.TrimRight(part, " .") != part || strings.ContainsAny(part, "<>:\"\\|?*") || strings.IndexFunc(part, func(r rune) bool { return r < 32 }) >= 0 {
				return false
			}
		}
	}
	return true
}

func repositoryPathKey(name string) string {
	if runtime.GOOS == "windows" {
		return strings.ToUpper(name)
	}
	return name
}
