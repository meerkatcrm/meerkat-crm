// Package phone derives the E.164 form and country of a phone number as typed.
package phone

import (
	"regexp"
	"runtime/debug"
	"slices"
	"strings"
	"unicode"

	"github.com/nyaruka/phonenumbers/v2"
)

// Number is what can be derived from a number. E164 and Region are set only for a valid one.
type Number struct{ E164, Region, Extension, Issue string }

// HasPlus reports whether the number states its country.
func HasPlus(value string) bool {
	v := strings.TrimSpace(value)
	return strings.HasPrefix(v, "+") || strings.HasPrefix(v, "＋")
}

// Parse reads value; defaultRegion (may be "") is the country of a number without "+".
func Parse(value, defaultRegion string) Number {
	if defaultRegion == "" && !HasPlus(value) {
		return Number{Issue: "no_country"}
	}
	n, err := phonenumbers.Parse(strings.TrimSpace(value), defaultRegion)
	if err != nil || !phonenumbers.IsValidNumber(n) {
		return Number{Issue: "invalid"}
	}
	return Number{
		E164:      phonenumbers.Format(n, phonenumbers.E164),
		Region:    phonenumbers.GetRegionCodeForNumber(n),
		Extension: n.GetExtension(),
	}
}

// Text after a number: in parentheses, or bare words after a space, a comma or a spaced
// dash. Neither holds a digit,
// so "(0)" and "ext. 12" stay part of the number.
var (
	parenLabel = regexp.MustCompile(`^(.*\d.*?)\s*\(([^()\d]*\p{L}[^()\d]*)\)\s*$`)
	wordLabel  = regexp.MustCompile(`^(.*\d\)?)(?:\s*,\s*|\s+[-–—]\s+|\s+)(\p{L}[\p{L}'’ .\-]*?)\s*$`)
)

// Split separates a number from a label written after it. The number part needs at least
// 7 digits: in "1 800 FLOWERS" the words are part of the number, not a label. Words after
// 7 or more digits are always read as a label, even if they spell the end of a number.
func Split(value string) (number, label string) {
	for _, re := range []*regexp.Regexp{parenLabel, wordLabel} {
		if m := re.FindStringSubmatch(value); m != nil && len(Digits(m[1])) >= 7 {
			return strings.TrimSpace(m[1]), strings.TrimSpace(m[2])
		}
	}
	return value, ""
}

// Digits reduces a number to its digits, written as ASCII. A digit of any script counts,
// as in middleware.IsValidPhone, so "١٢٣٤٥" and "12345" are the same number.
func Digits(value string) string {
	var b strings.Builder
	for _, r := range value {
		if unicode.IsDigit(r) {
			b.WriteByte(byte('0' + digitValue(r)))
		}
	}
	return b.String()
}

// digitValue returns the value 0-9 of a decimal digit of any script. Unicode encodes each
// script's digits as ten consecutive code points from zero to nine, so the value is the
// distance to the start of that run, modulo ten: some runs follow each other without a gap.
func digitValue(r rune) int {
	start := r
	for unicode.IsDigit(start - 1) {
		start--
	}
	return int(r-start) % 10
}

// Key identifies a number for comparison, its label left out: the digits of its E.164 form
// (and the extension) when it has one, else the digits as typed, followed by its letters
// if any, so that "1 800 FLOWERS" and "1 800 CONTACTS" differ.
func Key(value, defaultRegion string) string {
	number, _ := Split(value)
	n := Parse(number, defaultRegion)
	if n.E164 == "" {
		letters := strings.Map(func(r rune) rune {
			if unicode.IsLetter(r) {
				return unicode.ToLower(r)
			}
			return -1
		}, number)
		if letters != "" {
			return Digits(number) + ";" + letters
		}
		return Digits(number)
	}
	if n.Extension != "" {
		return Digits(n.E164) + ";" + n.Extension
	}
	return Digits(n.E164)
}

// Regions lists the two-letter country codes that can be a default country.
func Regions() []string {
	var out []string
	for code := range phonenumbers.GetSupportedRegions() {
		if len(code) == 2 {
			out = append(out, code)
		}
	}
	slices.Sort(out)
	return out
}

// IsRegion reports whether code can be a default country.
func IsRegion(code string) bool {
	return len(code) == 2 && phonenumbers.GetSupportedRegions()[code]
}

// rules is raised when this package changes what it derives.
const rules = "1"

const parserModule = "github.com/nyaruka/phonenumbers/v2"

// ParserVersion changes whenever stored derived values may be out of date. It ends in
// "unknown" when the binary carries no module information.
func ParserVersion() string {
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, dep := range info.Deps {
			if dep.Path == parserModule {
				return rules + "/" + dep.Version
			}
		}
	}
	return rules + "/unknown"
}
