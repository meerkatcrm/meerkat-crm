package carddav

import (
	"bytes"
	"io"
	"strings"

	"github.com/emersion/go-vcard"
)

// EncodeCard writes the card as vCard text.
//
// go-vcard's encoder escapes every backslash and no semicolon, so the "\;" that
// escapeComponent puts into a structured value (N, ADR, ORG) leaves it as "\\;":
// to every other reader a backslash, then the end of the component. The writer
// in between puts "\;" there instead (RFC 6350, section 3.4).
//
// It also makes the card's parameters safe to write: see QuoteParams.
func EncodeCard(w io.Writer, card vcard.Card) error {
	QuoteParams(card)
	fixed := &semicolonWriter{w: w}
	if err := vcard.NewEncoder(fixed).Encode(card); err != nil {
		return err
	}
	return fixed.Flush()
}

// QuoteParams puts double quotes around each parameter value of the card that
// holds a colon or a semicolon (RFC 6350, section 3.3). go-vcard's encoder writes
// a parameter value as it is, so a service named "a:b" in X-SERVICE-TYPE would end
// the parameters at its colon, and the reader would take the rest for the value.
// Its decoder takes the quotes off again.
//
// A double quote cannot be written in a parameter value at all and becomes an
// apostrophe; a control character becomes a space. A comma becomes a semicolon:
// the encoder writes it as "\,", which a quoted value has no escape for (go-vcard's
// own decoder then drops the property) and which splits a bare value in two.
// A value that is quoted already is left alone, so a card can pass through here
// more than once.
//
// Every card that leaves the server passes through here before go-vcard or
// go-webdav encodes it. The parameters of a stored original are shared with the
// card, so a changed field gets parameters of its own.
func QuoteParams(card vcard.Card) {
	for _, fields := range card {
		for _, field := range fields {
			var quoted vcard.Params
			for name, values := range field.Params {
				for i, value := range values {
					safe := quoteParamValue(value)
					if safe == value {
						continue
					}
					if quoted == nil {
						quoted = make(vcard.Params, len(field.Params))
						for n, vs := range field.Params {
							quoted[n] = append([]string(nil), vs...)
						}
					}
					quoted[name][i] = safe
				}
			}
			if quoted != nil {
				field.Params = quoted
			}
		}
	}
}

func quoteParamValue(value string) string {
	inner := value
	isQuoted := len(value) >= 2 && strings.HasPrefix(value, `"`) && strings.HasSuffix(value, `"`)
	if isQuoted {
		inner = value[1 : len(value)-1]
	}
	clean := strings.Map(func(r rune) rune {
		switch {
		case r == '"':
			return '\''
		case r == ',':
			return ';'
		case r < ' ' && r != '\t', r == 0x7f:
			return ' '
		}
		return r
	}, inner)
	if isQuoted || strings.ContainsAny(clean, ":;") {
		return `"` + clean + `"`
	}
	return clean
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
