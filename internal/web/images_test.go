package web

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	authpkg "github.com/threadkeep/threadkeep/internal/auth"
	"github.com/threadkeep/threadkeep/internal/imagepipeline"
	"github.com/threadkeep/threadkeep/internal/storage"
)

func TestEntityFormUploadAttachesImageAndRemoveClearsIt(t *testing.T) {
	ctx := context.Background()
	app, store, manager := newTestApp(t, ctx)
	createCampaignForTest(t, ctx, store)
	npc := createEntityForTest(t, ctx, store, storage.EntityTypeNPC, "Mira Tannen", "alive")

	body, contentType := buildEntityEditMultipart(t, "Mira Tannen", encodePNG(t, 200, 200), "")
	rec := postMultipart(t, app, manager, "/entities/"+intString(npc.ID), body, contentType)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("upload status = %d, body: %s", rec.Code, rec.Body.String())
	}
	attachment, err := store.GetEntityImage(ctx, npc.ID)
	if err != nil {
		t.Fatalf("get entity image after upload: %v", err)
	}
	if attachment.Hash == "" || attachment.ContentType != "image/jpeg" {
		t.Fatalf("attachment after upload = %#v", attachment)
	}

	rec = getAuthed(t, app, manager, "/entities/"+intString(npc.ID))
	if rec.Code != http.StatusOK {
		t.Fatalf("detail status = %d", rec.Code)
	}
	wantSrc := `/uploads/` + attachment.Hash + `.jpg`
	if !strings.Contains(rec.Body.String(), wantSrc) {
		t.Fatalf("detail body missing image src %q:\n%s", wantSrc, rec.Body.String())
	}

	body, contentType = buildEntityEditMultipart(t, "Mira Tannen", nil, "1")
	rec = postMultipart(t, app, manager, "/entities/"+intString(npc.ID), body, contentType)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("remove status = %d, body: %s", rec.Code, rec.Body.String())
	}
	if _, err := store.GetEntityImage(ctx, npc.ID); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("get image after remove err = %v, want ErrNotFound", err)
	}
}

func TestCampaignFormUploadAttachesBanner(t *testing.T) {
	ctx := context.Background()
	app, store, manager := newTestApp(t, ctx)
	createCampaignForTest(t, ctx, store)

	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	addField(t, writer, "name", "Test Campaign")
	addField(t, writer, "system", "D&D 5e")
	addField(t, writer, "premise", "Test premise.")
	addFile(t, writer, "image", "banner.png", encodePNG(t, 320, 180))
	if err := writer.Close(); err != nil {
		t.Fatalf("close writer: %v", err)
	}
	rec := postMultipart(t, app, manager, "/campaign", body, writer.FormDataContentType())
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("campaign upload status = %d, body: %s", rec.Code, rec.Body.String())
	}
	campaign, err := store.GetCampaign(ctx)
	if err != nil {
		t.Fatalf("get campaign: %v", err)
	}
	if campaign.ImageHash == "" {
		t.Fatal("campaign image hash not set after upload")
	}

	rec = getAuthed(t, app, manager, "/")
	if rec.Code != http.StatusOK {
		t.Fatalf("wiki status = %d", rec.Code)
	}
	wantSrc := `/uploads/` + campaign.ImageHash + `.jpg`
	if !strings.Contains(rec.Body.String(), wantSrc) {
		t.Fatalf("wiki body missing banner src %q", wantSrc)
	}
}

func TestCampaignNewUploadAttachesBannerToCreatedCampaign(t *testing.T) {
	ctx := context.Background()
	app, store, manager := newTestApp(t, ctx)
	createCampaignForTest(t, ctx, store)
	first, err := store.GetCampaign(ctx)
	if err != nil {
		t.Fatalf("get first campaign: %v", err)
	}

	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	addField(t, writer, "name", "Second Campaign")
	addField(t, writer, "system", "Blades in the Dark")
	addField(t, writer, "premise", "A different campaign.")
	addField(t, writer, "activate", "0")
	addFile(t, writer, "image", "banner.png", encodePNG(t, 320, 180))
	if err := writer.Close(); err != nil {
		t.Fatalf("close writer: %v", err)
	}
	rec := postMultipart(t, app, manager, "/campaign/new", body, writer.FormDataContentType())
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/settings" {
		t.Fatalf("new campaign upload status = %d location = %q body: %s", rec.Code, rec.Header().Get("Location"), rec.Body.String())
	}

	active, err := store.GetCampaign(ctx)
	if err != nil {
		t.Fatalf("get active campaign: %v", err)
	}
	if active.ID != first.ID {
		t.Fatalf("active campaign id = %q, want first %q", active.ID, first.ID)
	}
	if active.ImageHash != "" {
		t.Fatalf("active campaign image hash = %q, want empty", active.ImageHash)
	}

	campaigns, err := store.ListCampaigns(ctx)
	if err != nil {
		t.Fatalf("list campaigns: %v", err)
	}
	var second storage.Campaign
	for _, campaign := range campaigns {
		if campaign.Name == "Second Campaign" {
			second = campaign
		}
	}
	if second.ID == "" {
		t.Fatal("second campaign was not created")
	}
	second, err = store.GetCampaign(storage.WithCampaignID(ctx, second.ID))
	if err != nil {
		t.Fatalf("get scoped second campaign: %v", err)
	}
	if second.ImageHash == "" {
		t.Fatal("second campaign image hash not set after create upload")
	}
}

func TestEntityFormRejectsOversizedImage(t *testing.T) {
	ctx := context.Background()
	app, store, manager := newTestApp(t, ctx)
	createCampaignForTest(t, ctx, store)
	npc := createEntityForTest(t, ctx, store, storage.EntityTypeNPC, "Mira Tannen", "alive")

	huge := bytes.Repeat([]byte{0xff}, imagepipeline.MaxRawBytes+(2<<20))
	body, contentType := buildEntityEditMultipart(t, "Mira Tannen", huge, "")
	rec := postMultipart(t, app, manager, "/entities/"+intString(npc.ID), body, contentType)
	if rec.Code == http.StatusSeeOther {
		t.Fatalf("oversized image should not redirect; body: %s", rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "http: request body too large") {
		t.Fatalf("oversized image leaked raw HTTP error: %s", rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "max "+imagepipeline.MaxRawBytesLabel()) {
		t.Fatalf("oversized image body missing friendly limit: %s", rec.Body.String())
	}
	if _, err := store.GetEntityImage(ctx, npc.ID); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("image should not be attached on oversize, got err=%v", err)
	}
}

func TestURLEncodedEntityEditStillWorks(t *testing.T) {
	ctx := context.Background()
	app, store, manager := newTestApp(t, ctx)
	createCampaignForTest(t, ctx, store)
	npc := createEntityForTest(t, ctx, store, storage.EntityTypeNPC, "Mira Tannen", "alive")

	form := url.Values{}
	form.Set("name", "Mira Tannen")
	form.Set("field_status", "alive")
	form.Set("field_name_known", "on")
	form.Set("field_visibility", "dm_only")
	form.Set("section_identity", "Mira lives in the apothecary.")
	req := httptest.NewRequest(http.MethodPost, "/entities/"+intString(npc.ID), strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(manager.LoginCookie())
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("url-encoded edit status = %d, body: %s", rec.Code, rec.Body.String())
	}
}

func encodePNG(t *testing.T, width int, height int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := range height {
		for x := range width {
			img.SetRGBA(x, y, color.RGBA{R: uint8(x), G: uint8(y), B: 128, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}

func buildEntityEditMultipart(t *testing.T, name string, image []byte, removeImage string) (*bytes.Buffer, string) {
	t.Helper()
	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	addField(t, writer, "name", name)
	addField(t, writer, "field_status", "alive")
	addField(t, writer, "field_name_known", "on")
	addField(t, writer, "field_visibility", "dm_only")
	addField(t, writer, "section_identity", "Identity content.")
	if removeImage != "" {
		addField(t, writer, "remove_image", removeImage)
	}
	if len(image) > 0 {
		addFile(t, writer, "image", "upload.png", image)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("close writer: %v", err)
	}
	return body, writer.FormDataContentType()
}

func addField(t *testing.T, w *multipart.Writer, name string, value string) {
	t.Helper()
	if err := w.WriteField(name, value); err != nil {
		t.Fatalf("write field %q: %v", name, err)
	}
}

func addFile(t *testing.T, w *multipart.Writer, field string, filename string, data []byte) {
	t.Helper()
	part, err := w.CreateFormFile(field, filename)
	if err != nil {
		t.Fatalf("create form file: %v", err)
	}
	if _, err := io.Copy(part, bytes.NewReader(data)); err != nil {
		t.Fatalf("copy file: %v", err)
	}
}

func postMultipart(t *testing.T, app http.Handler, manager *authpkg.Manager, target string, body io.Reader, contentType string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, target, body)
	req.Header.Set("Content-Type", contentType)
	req.AddCookie(manager.LoginCookie())
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, req)
	return rec
}

func getAuthed(t *testing.T, app http.Handler, manager *authpkg.Manager, target string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, target, nil)
	req.AddCookie(manager.LoginCookie())
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, req)
	return rec
}
