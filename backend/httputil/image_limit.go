package httputil

import (
	"bytes"
	"errors"
	"image"
	"io"
	"sync"

	// Register every format the server decodes anywhere (uploads, vCard photos),
	// so DecodeConfig can read each one's header here whatever the caller imports.
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"

	"github.com/gen2brain/heic"
	_ "golang.org/x/image/webp"
)

// MaxImagePixels caps the images the server will decode. A decoded image costs
// up to 4 bytes per pixel whatever the file size, so a few kilobytes of PNG
// that declare 50000x50000 would allocate 10 GB. 64 megapixels covers current
// phone cameras.
const MaxImagePixels = 64_000_000

// ErrImageTooLarge and ErrImageUnreadable are returned by CheckImageDimensions.
var (
	ErrImageTooLarge   = errors.New("image dimensions are too large")
	ErrImageUnreadable = errors.New("image header could not be read")
)

// CheckImageDimensions reads only the image header and rejects an image with
// more than MaxImagePixels, and one whose header it cannot read: a decoder can
// accept more than its header reader does (a HEIC image sequence, of which every
// frame is then decoded), so an unknown size is not a small one.
//
// A HEIF file is read by its own header reader when the registry does not know
// its brand: the decoder registers "heic" and its variants but not "mif1", which
// some cameras and converters write for an ordinary still, and which the decoder
// itself reads on the builds that ship (it does not with a system libheif).
func CheckImageDimensions(r io.Reader) error {
	data, err := io.ReadAll(r)
	if err != nil {
		return ErrImageUnreadable
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil && len(data) >= 12 && string(data[4:8]) == "ftyp" {
		cfg, err = heic.DecodeConfig(bytes.NewReader(data))
	}
	if err != nil {
		return ErrImageUnreadable
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > MaxImagePixels/cfg.Height {
		return ErrImageTooLarge
	}
	return nil
}

// imageDecodes holds a slot for each image being decoded. An image within
// MaxImagePixels can still take several hundred megabytes while it is decoded and
// scaled (16 bits per channel), so how many are decoded at once is what bounds the
// memory that uploads, imports and syncs can ask for together.
var imageDecodes = make(chan struct{}, 2)

// AcquireImageDecode waits for a decode slot and returns the function that gives it
// back. Hold it until the decoded image is no longer needed.
func AcquireImageDecode() (release func()) {
	imageDecodes <- struct{}{}
	var once sync.Once
	return func() { once.Do(func() { <-imageDecodes }) }
}
