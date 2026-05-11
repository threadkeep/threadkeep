package web

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/threadkeep/threadkeep/internal/imagepipeline"
	"github.com/threadkeep/threadkeep/internal/storage"
)

const uploadFormSlack = 1 << 20 // 1 MiB above MaxRawBytes for multipart overhead

// readFormImage returns the processed image for an inline upload field
// (named "image") and a flag indicating whether the caller asked to remove
// the existing image. Both zero values are returned when the request was not
// multipart or contained no image part.
//
// Must be called after parseEntityMultipartForm.
func readFormImage(r *http.Request) (*imagepipeline.Result, bool, error) {
	remove := r.FormValue("remove_image") == "1"
	if r.MultipartForm == nil {
		return nil, remove, nil
	}
	file, header, err := r.FormFile("image")
	if err != nil {
		return nil, remove, nil
	}
	defer file.Close()
	if header.Size == 0 {
		return nil, remove, nil
	}
	if header.Size > imagepipeline.MaxRawBytes {
		return nil, remove, &imagepipeline.ErrTooLarge{Size: header.Size}
	}
	raw, err := io.ReadAll(io.LimitReader(file, imagepipeline.MaxRawBytes+1))
	if err != nil {
		return nil, remove, err
	}
	if int64(len(raw)) > imagepipeline.MaxRawBytes {
		return nil, remove, &imagepipeline.ErrTooLarge{Size: int64(len(raw))}
	}
	result, err := imagepipeline.Process(raw)
	if err != nil {
		return nil, remove, err
	}
	return &result, false, nil
}

// parseEntityMultipartForm parses an entity form body, accepting either
// multipart/form-data (with an embedded image upload) or the plain
// URL-encoded form post used by older tests and curl flows. Caps the body
// size at MaxRawBytes plus multipart overhead.
func parseEntityMultipartForm(r *http.Request) error {
	r.Body = http.MaxBytesReader(nil, r.Body, imagepipeline.MaxRawBytes+uploadFormSlack)
	contentType := r.Header.Get("Content-Type")
	if strings.HasPrefix(contentType, "multipart/form-data") {
		return r.ParseMultipartForm(imagepipeline.MaxRawBytes + uploadFormSlack)
	}
	return r.ParseForm()
}

func (a *App) handleUploadEntityImage(w http.ResponseWriter, r *http.Request) {
	if a.uploads == nil {
		a.serverError(w, fmt.Errorf("upload store not configured"))
		return
	}
	entity, ok := a.loadEntityFromPath(w, r)
	if !ok {
		return
	}
	raw, err := readUpload(r, "image")
	if err != nil {
		a.handleUploadError(w, err)
		return
	}
	result, err := imagepipeline.Process(raw)
	if err != nil {
		a.handleUploadError(w, err)
		return
	}
	if err := a.uploads.SaveImage(result); err != nil {
		a.serverError(w, err)
		return
	}

	var prevHash string
	err = a.store.WithTx(r.Context(), func(tx storage.Tx) error {
		session, err := createManualSession(r.Context(), tx, "Updated "+entity.Name+" image", "Updated image for "+entity.Name)
		if err != nil {
			return err
		}
		_, prev, err := tx.AttachEntityImage(r.Context(), entity.ID, session.ID, storage.AttachmentInput{
			Hash:        result.Hash,
			ContentType: result.ContentType,
			SizeBytes:   int64(len(result.DisplayBytes)),
		})
		if err != nil {
			return err
		}
		prevHash = prev
		return nil
	})
	if err != nil {
		a.bestEffortRemove(result.Hash)
		a.serverError(w, err)
		return
	}
	a.cleanupOrphanHash(r.Context(), prevHash)
	http.Redirect(w, r, "/entities/"+strconv.FormatInt(entity.ID, 10)+"/edit", http.StatusSeeOther)
}

func (a *App) handleRemoveEntityImage(w http.ResponseWriter, r *http.Request) {
	if a.uploads == nil {
		a.serverError(w, fmt.Errorf("upload store not configured"))
		return
	}
	entity, ok := a.loadEntityFromPath(w, r)
	if !ok {
		return
	}

	var prevHash string
	err := a.store.WithTx(r.Context(), func(tx storage.Tx) error {
		session, err := createManualSession(r.Context(), tx, "Removed "+entity.Name+" image", "Removed image for "+entity.Name)
		if err != nil {
			return err
		}
		prev, err := tx.RemoveEntityImage(r.Context(), entity.ID, session.ID)
		if err != nil {
			return err
		}
		prevHash = prev
		return nil
	})
	if err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			http.Redirect(w, r, "/entities/"+strconv.FormatInt(entity.ID, 10)+"/edit", http.StatusSeeOther)
			return
		}
		a.serverError(w, err)
		return
	}
	a.cleanupOrphanHash(r.Context(), prevHash)
	http.Redirect(w, r, "/entities/"+strconv.FormatInt(entity.ID, 10)+"/edit", http.StatusSeeOther)
}

func (a *App) handleUploadCampaignImage(w http.ResponseWriter, r *http.Request) {
	if a.uploads == nil {
		a.serverError(w, fmt.Errorf("upload store not configured"))
		return
	}
	if _, ok := a.requireCampaign(w, r); !ok {
		return
	}
	raw, err := readUpload(r, "image")
	if err != nil {
		a.handleUploadError(w, err)
		return
	}
	result, err := imagepipeline.Process(raw)
	if err != nil {
		a.handleUploadError(w, err)
		return
	}
	if err := a.uploads.SaveImage(result); err != nil {
		a.serverError(w, err)
		return
	}

	prevHash, err := a.store.SetCampaignImage(r.Context(), result.Hash)
	if err != nil {
		a.bestEffortRemove(result.Hash)
		a.serverError(w, err)
		return
	}
	a.cleanupOrphanHash(r.Context(), prevHash)
	http.Redirect(w, r, "/campaign/edit", http.StatusSeeOther)
}

func (a *App) handleRemoveCampaignImage(w http.ResponseWriter, r *http.Request) {
	if a.uploads == nil {
		a.serverError(w, fmt.Errorf("upload store not configured"))
		return
	}
	if _, ok := a.requireCampaign(w, r); !ok {
		return
	}
	prevHash, err := a.store.SetCampaignImage(r.Context(), "")
	if err != nil {
		a.serverError(w, err)
		return
	}
	a.cleanupOrphanHash(r.Context(), prevHash)
	http.Redirect(w, r, "/campaign/edit", http.StatusSeeOther)
}

func (a *App) handleServeUpload(w http.ResponseWriter, r *http.Request) {
	if a.uploads == nil {
		http.NotFound(w, r)
		return
	}
	a.uploads.ServeFile(w, r, r.PathValue("filename"))
}

func readUpload(r *http.Request, field string) ([]byte, error) {
	r.Body = http.MaxBytesReader(nil, r.Body, imagepipeline.MaxRawBytes+uploadFormSlack)
	if err := r.ParseMultipartForm(imagepipeline.MaxRawBytes + uploadFormSlack); err != nil {
		return nil, &imagepipeline.ErrTooLarge{Size: int64(imagepipeline.MaxRawBytes + uploadFormSlack)}
	}
	file, header, err := r.FormFile(field)
	if err != nil {
		return nil, fmt.Errorf("no image uploaded")
	}
	defer file.Close()
	if header.Size > imagepipeline.MaxRawBytes {
		return nil, &imagepipeline.ErrTooLarge{Size: header.Size}
	}
	raw, err := io.ReadAll(io.LimitReader(file, imagepipeline.MaxRawBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(raw)) > imagepipeline.MaxRawBytes {
		return nil, &imagepipeline.ErrTooLarge{Size: int64(len(raw))}
	}
	return raw, nil
}

func (a *App) handleUploadError(w http.ResponseWriter, err error) {
	var tooLarge *imagepipeline.ErrTooLarge
	var unsupported *imagepipeline.ErrUnsupportedContentType
	switch {
	case errors.As(err, &tooLarge):
		http.Error(w, err.Error(), http.StatusRequestEntityTooLarge)
	case errors.As(err, &unsupported):
		http.Error(w, err.Error(), http.StatusUnsupportedMediaType)
	default:
		http.Error(w, err.Error(), http.StatusBadRequest)
	}
}

func (a *App) cleanupOrphanHash(ctx context.Context, hash string) {
	if hash == "" || a.uploads == nil {
		return
	}
	referenced, err := a.store.IsHashReferenced(ctx, hash)
	if err != nil {
		slog.Error("check hash references", "err", err, "hash", hash)
		return
	}
	if referenced {
		return
	}
	if err := a.uploads.Remove(hash); err != nil {
		slog.Error("remove orphan image", "err", err, "hash", hash)
	}
}

func (a *App) bestEffortRemove(hash string) {
	if hash == "" || a.uploads == nil {
		return
	}
	if err := a.uploads.Remove(hash); err != nil {
		slog.Error("remove orphan image", "err", err, "hash", hash)
	}
}
