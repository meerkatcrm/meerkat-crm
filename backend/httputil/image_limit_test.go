package httputil

import (
	"bytes"
	"encoding/binary"
	"github.com/gen2brain/heic"
	"hash/crc32"
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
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

// Real HEIC files pass the size check: stills, grayscale and a sequence. The
// samples are the decoder library's own. Under the brand "mif1", which the library
// does not register, the check refuses only what the decoder does not read either
// (which of the two depends on how the library is built), so it loses no upload
// that works.
func TestCheckImageDimensionsReadsHEIC(t *testing.T) {
	out, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", "github.com/gen2brain/heic").Output()
	if err != nil {
		t.Skipf("cannot locate the heic module: %v", err)
	}
	dir := filepath.Join(strings.TrimSpace(string(out)), "testdata")
	// The library decodes with a system libheif where there is one and with its
	// built-in decoder otherwise (the release image); the two differ on mif1.
	for _, wasm := range []bool{false, true} {
		heic.ForceWasmMode = wasm
		for _, name := range []string{"test8.heic", "gray.heic", "anim.heic"} {
			data, err := os.ReadFile(filepath.Join(dir, name))
			if err != nil {
				t.Skipf("no sample %s: %v", name, err)
			}
			if err := CheckImageDimensions(bytes.NewReader(data)); err != nil {
				t.Errorf("%s: %v", name, err)
			}
			// The same file under a brand the library does not register.
			mif1 := bytes.Clone(data)
			copy(mif1[8:12], "mif1")
			if CheckImageDimensions(bytes.NewReader(mif1)) == nil {
				continue
			}
			if _, err := heic.Decode(bytes.NewReader(mif1)); err == nil {
				t.Errorf("%s with brand mif1 is refused by the check but decodes", name)
			}
		}
	}
	heic.ForceWasmMode = false
}
