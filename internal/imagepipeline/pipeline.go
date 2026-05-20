// Package imagepipeline turns raw uploaded image bytes into compact display
// and thumbnail JPEGs ready for the attachment store.
package imagepipeline

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"net/http"

	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

// MaxRawBytes is the upper bound on a single upload's raw payload.
const MaxRawBytes = 25 * 1024 * 1024

const (
	displayLongerEdge   = 1600
	thumbnailLongerEdge = 200
	displayQuality      = 82
	thumbnailQuality    = 80

	// OutputContentType is the content type of every processed file we
	// write out, regardless of input format. Stdlib JPEG re-encoding strips
	// embedded metadata as a side effect.
	OutputContentType = "image/jpeg"
	// OutputExtension is the file extension for processed files.
	OutputExtension = ".jpg"
)

// Result is the payload the storage and upload layers persist together.
type Result struct {
	Hash         string
	ContentType  string
	DisplayBytes []byte
	ThumbBytes   []byte
}

// ErrUnsupportedContentType is returned when the upload is not an accepted
// image format.
type ErrUnsupportedContentType struct {
	ContentType string
}

func (e *ErrUnsupportedContentType) Error() string {
	return fmt.Sprintf("unsupported image content type %q", e.ContentType)
}

// ErrTooLarge is returned when the raw upload exceeds MaxRawBytes.
type ErrTooLarge struct {
	Size int64
}

func (e *ErrTooLarge) Error() string {
	if e.Size > 0 {
		return fmt.Sprintf("image is %s; max %s", byteSizeLabel(e.Size), MaxRawBytesLabel())
	}
	return fmt.Sprintf("image is too large; max %s", MaxRawBytesLabel())
}

// MaxRawBytesLabel returns a short user-facing label for the upload limit.
func MaxRawBytesLabel() string {
	return byteSizeLabel(MaxRawBytes)
}

// Process decodes raw image bytes, resizes to the display and thumbnail
// targets, and returns JPEG-encoded outputs plus the display content hash.
func Process(raw []byte) (Result, error) {
	if len(raw) == 0 {
		return Result{}, fmt.Errorf("image is empty")
	}
	if int64(len(raw)) > MaxRawBytes {
		return Result{}, &ErrTooLarge{Size: int64(len(raw))}
	}
	if err := validateContentType(detectContentType(raw)); err != nil {
		return Result{}, err
	}
	img, err := decodeImage(raw)
	if err != nil {
		return Result{}, fmt.Errorf("decode image: %w", err)
	}
	display, err := encodeJPEG(resize(img, displayLongerEdge), displayQuality)
	if err != nil {
		return Result{}, fmt.Errorf("encode display: %w", err)
	}
	thumb, err := encodeJPEG(resize(img, thumbnailLongerEdge), thumbnailQuality)
	if err != nil {
		return Result{}, fmt.Errorf("encode thumbnail: %w", err)
	}
	sum := sha256.Sum256(display)
	return Result{
		Hash:         hex.EncodeToString(sum[:]),
		ContentType:  OutputContentType,
		DisplayBytes: display,
		ThumbBytes:   thumb,
	}, nil
}

// ThumbnailFilename returns the on-disk name of the thumbnail for a given hash.
func ThumbnailFilename(hash string) string {
	return hash + "-thumb" + OutputExtension
}

// DisplayFilename returns the on-disk name of the display image for a given hash.
func DisplayFilename(hash string) string {
	return hash + OutputExtension
}

func validateContentType(contentType string) error {
	switch contentType {
	case "image/jpeg", "image/png", "image/gif", "image/webp":
		return nil
	}
	return &ErrUnsupportedContentType{ContentType: contentType}
}

func detectContentType(raw []byte) string {
	return http.DetectContentType(raw[:min(len(raw), 512)])
}

func byteSizeLabel(size int64) string {
	const mib = 1024 * 1024
	if size >= mib {
		value := float64(size) / mib
		if value == float64(int64(value)) {
			return fmt.Sprintf("%d MB", int64(value))
		}
		return fmt.Sprintf("%.1f MB", value)
	}
	const kib = 1024
	if size >= kib {
		value := float64(size) / kib
		if value == float64(int64(value)) {
			return fmt.Sprintf("%d KB", int64(value))
		}
		return fmt.Sprintf("%.1f KB", value)
	}
	return fmt.Sprintf("%d bytes", size)
}

func decodeImage(raw []byte) (image.Image, error) {
	contentType := detectContentType(raw)
	switch contentType {
	case "image/jpeg":
		return jpeg.Decode(bytes.NewReader(raw))
	case "image/png":
		return png.Decode(bytes.NewReader(raw))
	case "image/gif":
		return gif.Decode(bytes.NewReader(raw))
	}
	// WebP and anything else registered via image.RegisterFormat
	// (golang.org/x/image/webp registers itself on import).
	img, _, err := image.Decode(bytes.NewReader(raw))
	return img, err
}

func resize(src image.Image, longerEdge int) image.Image {
	bounds := src.Bounds()
	srcW := bounds.Dx()
	srcH := bounds.Dy()
	if srcW <= 0 || srcH <= 0 {
		return src
	}
	dstW, dstH := scaledDimensions(srcW, srcH, longerEdge)
	if dstW == srcW && dstH == srcH {
		// Still copy to drop any backing storage that may include EXIF
		// orientation context the rest of the pipeline doesn't honor.
		nrgba := image.NewNRGBA(image.Rect(0, 0, srcW, srcH))
		xdraw.Copy(nrgba, image.Point{}, src, src.Bounds(), xdraw.Src, nil)
		return nrgba
	}
	dst := image.NewNRGBA(image.Rect(0, 0, dstW, dstH))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), src, src.Bounds(), xdraw.Over, nil)
	return dst
}

func scaledDimensions(srcW int, srcH int, longerEdge int) (int, int) {
	if max(srcW, srcH) <= longerEdge {
		return srcW, srcH
	}
	if srcW >= srcH {
		ratio := float64(longerEdge) / float64(srcW)
		return longerEdge, max(1, int(float64(srcH)*ratio+0.5))
	}
	ratio := float64(longerEdge) / float64(srcH)
	return max(1, int(float64(srcW)*ratio+0.5)), longerEdge
}

func encodeJPEG(img image.Image, quality int) ([]byte, error) {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: quality}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
