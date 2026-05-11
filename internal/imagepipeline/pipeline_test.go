package imagepipeline

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"strings"
	"testing"
)

func TestProcessPNGProducesBoundedJPEGs(t *testing.T) {
	raw := encodeTestPNG(t, 2400, 1800)

	first, err := Process(raw)
	if err != nil {
		t.Fatalf("process: %v", err)
	}
	if first.ContentType != "image/jpeg" {
		t.Fatalf("content type = %q, want image/jpeg", first.ContentType)
	}
	if first.Hash == "" {
		t.Fatal("hash is empty")
	}
	if len(first.DisplayBytes) == 0 || len(first.ThumbBytes) == 0 {
		t.Fatalf("display=%d thumb=%d", len(first.DisplayBytes), len(first.ThumbBytes))
	}

	displayImg := decodeJPEG(t, first.DisplayBytes)
	if got := longerEdge(displayImg); got > 1600 {
		t.Fatalf("display longer edge = %d, want <= 1600", got)
	}
	thumbImg := decodeJPEG(t, first.ThumbBytes)
	if got := longerEdge(thumbImg); got > 200 {
		t.Fatalf("thumb longer edge = %d, want <= 200", got)
	}
	if len(first.DisplayBytes) > 800*1024 {
		t.Fatalf("display size = %d, expected well below 800KB", len(first.DisplayBytes))
	}

	second, err := Process(raw)
	if err != nil {
		t.Fatalf("second process: %v", err)
	}
	if second.Hash != first.Hash {
		t.Fatalf("hash mismatch on identical input: %q vs %q", first.Hash, second.Hash)
	}
}

func TestProcessRejectsUnsupportedAndOversize(t *testing.T) {
	if _, err := Process([]byte("not an image")); err == nil {
		t.Fatal("expected error for non-image input")
	} else {
		var unsupported *ErrUnsupportedContentType
		if !asError(err, &unsupported) {
			t.Fatalf("error = %T %v, want ErrUnsupportedContentType", err, err)
		}
	}

	oversized := bytes.Repeat([]byte{0xff}, MaxRawBytes+1)
	_, err := Process(oversized)
	if err == nil {
		t.Fatal("expected error for oversize input")
	}
	var tooLarge *ErrTooLarge
	if !asError(err, &tooLarge) {
		t.Fatalf("error = %T %v, want ErrTooLarge", err, err)
	}
}

func TestProcessThumbnailEvenForSmallInput(t *testing.T) {
	raw := encodeTestPNG(t, 64, 64)
	result, err := Process(raw)
	if err != nil {
		t.Fatalf("process: %v", err)
	}
	thumb := decodeJPEG(t, result.ThumbBytes)
	if w, h := thumb.Bounds().Dx(), thumb.Bounds().Dy(); w > 200 || h > 200 {
		t.Fatalf("thumb %dx%d exceeds 200px cap", w, h)
	}
}

func TestFilenamesUseHashAndJPEGExt(t *testing.T) {
	if got := DisplayFilename("abc"); got != "abc.jpg" {
		t.Fatalf("display filename = %q", got)
	}
	if got := ThumbnailFilename("abc"); got != "abc-thumb.jpg" {
		t.Fatalf("thumb filename = %q", got)
	}
	if !strings.HasSuffix(OutputExtension, ".jpg") {
		t.Fatalf("output extension = %q", OutputExtension)
	}
}

func encodeTestPNG(t *testing.T, width int, height int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := range height {
		for x := range width {
			img.SetRGBA(x, y, color.RGBA{R: uint8(x % 256), G: uint8(y % 256), B: 64, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}

func decodeJPEG(t *testing.T, data []byte) image.Image {
	t.Helper()
	img, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("decode jpeg: %v", err)
	}
	return img
}

func longerEdge(img image.Image) int {
	b := img.Bounds()
	return max(b.Dx(), b.Dy())
}

func asError[T error](err error, target *T) bool {
	for cur := err; cur != nil; {
		if t, ok := cur.(T); ok {
			*target = t
			return true
		}
		type unwrapper interface{ Unwrap() error }
		if u, ok := cur.(unwrapper); ok {
			cur = u.Unwrap()
			continue
		}
		break
	}
	return false
}
