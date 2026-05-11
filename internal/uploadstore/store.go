// Package uploadstore persists processed display + thumbnail image files
// in a content-addressed layout under the campaign's uploads directory.
package uploadstore

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"

	"github.com/threadkeep/threadkeep/internal/imagepipeline"
)

// Store writes and reads files in the configured uploads directory.
type Store struct {
	dir string
}

// New constructs a Store rooted at dir. The directory is created lazily on
// first write.
func New(dir string) *Store {
	return &Store{dir: dir}
}

// Dir returns the on-disk root the store writes to.
func (s *Store) Dir() string {
	return s.dir
}

// SaveImage writes the display and thumbnail bytes for a processed image,
// using the content hash to name both files. Writes are atomic per file
// (write to a temp file then rename) so a crash mid-save can't leave a
// half-written display image with a complete attachments row pointing at it.
func (s *Store) SaveImage(result imagepipeline.Result) error {
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return fmt.Errorf("create uploads dir: %w", err)
	}
	if err := atomicWrite(s.displayPath(result.Hash), result.DisplayBytes); err != nil {
		return fmt.Errorf("write display: %w", err)
	}
	if err := atomicWrite(s.thumbPath(result.Hash), result.ThumbBytes); err != nil {
		return fmt.Errorf("write thumb: %w", err)
	}
	return nil
}

// Remove deletes the display and thumbnail files for a hash. Missing files
// are not an error.
func (s *Store) Remove(hash string) error {
	if hash == "" {
		return nil
	}
	for _, path := range []string{s.displayPath(hash), s.thumbPath(hash)} {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("remove %s: %w", filepath.Base(path), err)
		}
	}
	return nil
}

// ServeFile writes the named upload to the response, handling cache and
// content-type headers. The name must be a leaf filename — no path
// traversal.
func (s *Store) ServeFile(w http.ResponseWriter, r *http.Request, name string) {
	if name == "" || name != filepath.Base(name) || name == "." || name == ".." {
		http.NotFound(w, r)
		return
	}
	path := filepath.Join(s.dir, name)
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		http.NotFound(w, r)
		return
	}
	file, err := os.Open(path)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer file.Close()
	w.Header().Set("Content-Type", imagepipeline.OutputContentType)
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	http.ServeContent(w, r, name, info.ModTime(), file)
}

// ReadFile returns the raw bytes of an upload by filename. Used by the seed
// loader for round-trip imports.
func (s *Store) ReadFile(name string) ([]byte, error) {
	if name == "" || name != filepath.Base(name) {
		return nil, fmt.Errorf("invalid upload name %q", name)
	}
	file, err := os.Open(filepath.Join(s.dir, name))
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return io.ReadAll(file)
}

func (s *Store) displayPath(hash string) string {
	return filepath.Join(s.dir, imagepipeline.DisplayFilename(hash))
}

func (s *Store) thumbPath(hash string) string {
	return filepath.Join(s.dir, imagepipeline.ThumbnailFilename(hash))
}

func atomicWrite(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".tmp.*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}
