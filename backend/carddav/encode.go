package carddav

import (
	"bytes"
	"io"

	"github.com/emersion/go-vcard"
)

// EncodeCard writes the card as vCard text.
//
// go-vcard's encoder escapes every backslash and no semicolon, so the "\;" that
// escapeComponent puts into a structured value (N, ADR, ORG) leaves it as "\\;":
// to every other reader a backslash, then the end of the component. The writer
// in between puts "\;" there instead (RFC 6350, section 3.4).
func EncodeCard(w io.Writer, card vcard.Card) error {
	fixed := &semicolonWriter{w: w}
	if err := vcard.NewEncoder(fixed).Encode(card); err != nil {
		return err
	}
	return fixed.Flush()
}

// FixSemicolons does to encoded vCard text what EncodeCard does while it writes.
func FixSemicolons(encoded []byte) []byte {
	return bytes.ReplaceAll(encoded, wrongSemicolon, rightSemicolon)
}

// semicolonWriter passes vCard text on with each `\\;` replaced by `\;`. It holds
// back a backslash or two at the end of a write until it knows what follows.
type semicolonWriter struct {
	w    io.Writer
	held []byte
}

var (
	wrongSemicolon = []byte(`\\;`)
	rightSemicolon = []byte(`\;`)
)

func (s *semicolonWriter) Write(p []byte) (int, error) {
	data := append(s.held, p...)
	keep := 0
	for _, tail := range []string{`\\`, `\`} {
		if bytes.HasSuffix(data, []byte(tail)) {
			keep = len(tail)
			break
		}
	}
	out := bytes.ReplaceAll(data[:len(data)-keep], wrongSemicolon, rightSemicolon)
	s.held = append([]byte(nil), data[len(data)-keep:]...)
	if _, err := s.w.Write(out); err != nil {
		return 0, err
	}
	return len(p), nil
}

// Flush writes what was held back.
func (s *semicolonWriter) Flush() error {
	held := s.held
	s.held = nil
	if len(held) == 0 {
		return nil
	}
	_, err := s.w.Write(held)
	return err
}
