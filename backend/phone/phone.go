// Package phone derives the normalized (E.164) form of a phone number as typed.
package phone

import (
	"slices"
	"strings"
	"unicode"

	"github.com/nyaruka/phonenumbers/v2"
)

// valid reads a number that is valid and holds nothing E.164 would lose: text or an
// extension. defaultRegion (may be "") is the country of a number without "+".
func valid(value, defaultRegion string) *phonenumbers.PhoneNumber {
	if strings.ContainsFunc(value, unicode.IsLetter) {
		return nil
	}
	n, err := phonenumbers.Parse(strings.TrimSpace(value), defaultRegion)
	if err != nil || !phonenumbers.IsValidNumber(n) || n.GetExtension() != "" {
		return nil
	}
	return n
}

// E164 is the normalized form of value, "" when it cannot be derived reliably.
func E164(value, defaultRegion string) string {
	if n := valid(value, defaultRegion); n != nil {
		return phonenumbers.Format(n, phonenumbers.E164)
	}
	return ""
}

// Display spaces a normalized number for reading; any other text is returned as it is.
func Display(value string) string {
	if n := valid(value, ""); n != nil && E164(value, "") == value {
		return phonenumbers.Format(n, phonenumbers.INTERNATIONAL)
	}
	return value
}

// Key identifies a number for comparison: the digits of its normalized form, else the
// digits as typed.
func Key(value, defaultRegion string) string {
	if e := E164(value, defaultRegion); e != "" {
		value = e
	}
	return Digits(value)
}

// SearchTerm reduces a complete number to its national part, which every spelling of it
// contains. Other terms are returned as they are.
func SearchTerm(term, defaultRegion string) string {
	if n := valid(term, defaultRegion); n != nil {
		return phonenumbers.GetNationalSignificantNumber(n)
	}
	return term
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

// IsRegion reports whether code can be a default country.
func IsRegion(code string) bool {
	return len(code) == 2 && phonenumbers.GetSupportedRegions()[code]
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
