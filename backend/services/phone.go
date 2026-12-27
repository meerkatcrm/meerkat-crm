package services

import (
	"strings"
	"unicode"
)

// normalizePhoneForComparison reduces a phone number to its digits, written as
// ASCII, for comparison. A digit of any script counts, as in
// middleware.IsValidPhone, so "١٢٣٤٥" and "12345" are the same number.
func normalizePhoneForComparison(phone string) string {
	var normalized strings.Builder
	for _, r := range phone {
		if unicode.IsDigit(r) {
			normalized.WriteByte(byte('0' + digitValue(r)))
		}
	}
	return normalized.String()
}

// digitValue returns the value 0-9 of a decimal digit of any script. Unicode
// encodes each script's digits as ten consecutive code points from zero to nine,
// so the value is the distance to the start of that run, modulo ten: some runs
// follow each other without a gap.
func digitValue(r rune) int {
	start := r
	for unicode.IsDigit(start - 1) {
		start--
	}
	return int(r-start) % 10
}
