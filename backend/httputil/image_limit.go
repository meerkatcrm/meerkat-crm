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

	"github.com/gen2brain/h265/heic"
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
// HEIC is read through the registry too: importing the decoder registers its
// brands, the generic "mif1" and "msf1" included. A HEIF file under a brand the
// registry does not know goes to the decoder's own header reader, so the check
// refuses no file that DecodeHEIC would decode.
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

// DecodeHEIC decodes a HEIC image the way it is meant to be seen: the decoder
// leaves the rotation, mirroring and crop the file asks for to the caller unless
// told to apply them, and a photo from a phone held upright is stored sideways.
// Call CheckImageDimensions first. The frame limit is a second bound, on what the
// bitstream itself codes: twice MaxImagePixels, since a coded frame is padded and
// can be cropped to the size the header declares.
func DecodeHEIC(r io.Reader) (image.Image, error) {
	return heic.Decode(r, heic.Options{AutoRotate: true, FrameSizeLimit: heicFrameLimit})
}

// heicFrameLimit is the coded frame size DecodeHEIC accepts, in pixels. A variable
// so that a test can lower it to the size of its samples.
var heicFrameLimit = 2 * MaxImagePixels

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
