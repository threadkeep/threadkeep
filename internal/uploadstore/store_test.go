package uploadstore

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/threadkeep/threadkeep/internal/imagepipeline"
)

func TestSaveAndRemoveImage(t *testing.T) {
	dir := t.TempDir()
	store := New(filepath.Join(dir, "uploads"))

	result := imagepipeline.Result{
		Hash:         "abc123",
		ContentType:  imagepipeline.OutputContentType,
		DisplayBytes: []byte("display-bytes"),
		ThumbBytes:   []byte("thumb-bytes"),
	}
	if err := store.SaveImage(result); err != nil {
		t.Fatalf("save: %v", err)
	}

	displayPath := filepath.Join(store.Dir(), "abc123.jpg")
	thumbPath := filepath.Join(store.Dir(), "abc123-thumb.jpg")
	if data, err := os.ReadFile(displayPath); err != nil {
		t.Fatalf("read display: %v", err)
	} else if string(data) != "display-bytes" {
		t.Fatalf("display = %q", data)
	}
	if data, err := os.ReadFile(thumbPath); err != nil {
		t.Fatalf("read thumb: %v", err)
	} else if string(data) != "thumb-bytes" {
		t.Fatalf("thumb = %q", data)
	}

	if err := store.Remove("abc123"); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if _, err := os.Stat(displayPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("display still exists after remove: %v", err)
	}
	if _, err := os.Stat(thumbPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("thumb still exists after remove: %v", err)
	}

	if err := store.Remove("abc123"); err != nil {
		t.Fatalf("remove missing files should be a no-op, got: %v", err)
	}
}

func TestServeFileRejectsTraversal(t *testing.T) {
	dir := t.TempDir()
	store := New(filepath.Join(dir, "uploads"))
	if err := store.SaveImage(imagepipeline.Result{
		Hash:         "abc",
		DisplayBytes: []byte("data"),
		ThumbBytes:   []byte("thumb"),
	}); err != nil {
		t.Fatalf("save: %v", err)
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/uploads/../etc/passwd", nil)
	store.ServeFile(rec, req, "../etc/passwd")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("traversal status = %d, want 404", rec.Code)
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/uploads/abc.jpg", nil)
	store.ServeFile(rec, req, "abc.jpg")
	if rec.Code != http.StatusOK {
		t.Fatalf("good request status = %d, want 200", rec.Code)
	}
	if got := rec.Body.String(); got != "data" {
		t.Fatalf("body = %q", got)
	}
	if got := rec.Header().Get("Content-Type"); got != "image/jpeg" {
		t.Fatalf("content type = %q", got)
	}
}
