package httputil

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

// pngHeader builds a PNG that declares the given size and carries no pixels.
func pngHeader(width, height uint32) []byte {
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:], width)
	binary.BigEndian.PutUint32(ihdr[4:], height)
	ihdr[8], ihdr[9] = 8, 6 // 8-bit RGBA
	chunk := append([]byte("IHDR"), ihdr...)
	out := []byte("\x89PNG\r\n\x1a\n")
	out = binary.BigEndian.AppendUint32(out, 13)
	out = append(out, chunk...)
	return binary.BigEndian.AppendUint32(out, crc32.ChecksumIEEE(chunk))
}

// webpHeader builds an extended-format (VP8X) WebP header declaring the given
// canvas size, with no image data.
func webpHeader(width, height uint32) []byte {
	chunk := []byte{0, 0, 0, 0} // flags + reserved
	for _, v := range []uint32{width - 1, height - 1} {
		chunk = append(chunk, byte(v), byte(v>>8), byte(v>>16))
	}
	body := append([]byte("WEBPVP8X"), binary.LittleEndian.AppendUint32(nil, uint32(len(chunk)))...)
	body = append(body, chunk...)
	out := append([]byte("RIFF"), binary.LittleEndian.AppendUint32(nil, uint32(len(body)))...)
	return append(out, body...)
}

func TestCheckImageDimensions_WebP(t *testing.T) {
	if err := CheckImageDimensions(bytes.NewReader(webpHeader(20000, 20000))); err != ErrImageTooLarge {
		t.Errorf("20000x20000 WebP header: got %v, want ErrImageTooLarge", err)
	}
	if err := CheckImageDimensions(bytes.NewReader(webpHeader(4000, 3000))); err != nil {
		t.Errorf("12 megapixel WebP rejected: %v", err)
	}
}

func TestCheckImageDimensions(t *testing.T) {
	var small bytes.Buffer
	if err := png.Encode(&small, image.NewRGBA(image.Rect(0, 0, 10, 10))); err != nil {
		t.Fatal(err)
	}
	if err := CheckImageDimensions(bytes.NewReader(small.Bytes())); err != nil {
		t.Errorf("small image rejected: %v", err)
	}
	if err := CheckImageDimensions(bytes.NewReader(pngHeader(50000, 50000))); err != ErrImageTooLarge {
		t.Errorf("50000x50000 header: got %v, want ErrImageTooLarge", err)
	}
	if err := CheckImageDimensions(bytes.NewReader(pngHeader(8000, 8000))); err != nil {
		t.Errorf("64 megapixels rejected: %v", err)
	}
	if err := CheckImageDimensions(bytes.NewReader([]byte("not an image"))); err != ErrImageUnreadable {
		t.Errorf("unreadable header: got %v, want ErrImageUnreadable", err)
	}
}

// Real HEIC files pass the size check and decode: an 8-bit still, a grayscale
// one and a sequence, under every brand the upload and the vCard photo take for
// HEIC. "mif1" is the generic one that some cameras and converters write for an
// ordinary still. The size check finds a decoder by the brand, so one the decoder
// stopped registering would refuse such a file as unreadable.
func TestCheckImageDimensionsReadsHEIC(t *testing.T) {
	for _, name := range []string{"test8.heic", "gray.heic", "anim.heic"} {
		data, err := os.ReadFile(filepath.Join("testdata", name))
		if err != nil {
			t.Fatal(err)
		}
		for _, brand := range []string{"", "heic", "heix", "hevc", "hevx", "mif1"} {
			file := bytes.Clone(data)
			if brand != "" {
				copy(file[8:12], brand)
			}
			if err := CheckImageDimensions(bytes.NewReader(file)); err != nil {
				t.Errorf("%s under brand %q: size check: %v", name, brand, err)
			}
			if _, err := DecodeHEIC(bytes.NewReader(file)); err != nil {
				t.Errorf("%s under brand %q: decode: %v", name, brand, err)
			}
		}
	}
}

// A HEIC file under a brand the registry does not know is refused by the size
// check only if the decoder does not read it either: the check loses no file that
// would decode.
func TestCheckImageDimensionsRefusesNoHEICThatDecodes(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "test8.heic"))
	if err != nil {
		t.Fatal(err)
	}
	for _, brand := range []string{"heim", "heis", "hevm", "hevs", "msf1", "avci", "jpeg", "isom", "xxxx"} {
		file := bytes.Clone(data)
		copy(file[8:12], brand)
		if CheckImageDimensions(bytes.NewReader(file)) == nil {
			continue
		}
		if _, err := DecodeHEIC(bytes.NewReader(file)); err == nil {
			t.Errorf("brand %q is refused by the size check but decodes", brand)
		}
	}
}

// DecodeHEIC refuses a frame larger than its limit, whatever the header says.
func TestDecodeHEICHasAFrameLimit(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "test8.heic"))
	if err != nil {
		t.Fatal(err)
	}
	if heicFrameLimit != 2*MaxImagePixels {
		t.Errorf("the frame limit is %d pixels, want twice MaxImagePixels", heicFrameLimit)
	}
	defer func(limit int) { heicFrameLimit = limit }(heicFrameLimit)
	// The sample is 512x512.
	heicFrameLimit = 512 * 512
	if _, err := DecodeHEIC(bytes.NewReader(data)); err != nil {
		t.Errorf("a frame at the limit: %v", err)
	}
	heicFrameLimit = 512*512 - 1
	if _, err := DecodeHEIC(bytes.NewReader(data)); err == nil {
		t.Error("a frame over the limit decoded")
	}
}

// A photo taken with the phone upright is stored turned, with the rotation in the
// file. Left to its default the decoder returns it as stored, i.e. sideways.
func TestDecodeHEICAppliesTheRotationOfTheFile(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "rotated.heic"))
	if err != nil {
		t.Fatal(err)
	}
	img, err := DecodeHEIC(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if size := img.Bounds().Size(); size != image.Pt(480, 640) {
		t.Errorf("decoded as %v, want the 640x480 image turned to 480x640", size)
	}
}
