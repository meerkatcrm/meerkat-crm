package services

import (
	"meerkat/models"
	"testing"
)

func TestImportedPhoneNumbers(t *testing.T) {
	for _, tt := range []struct {
		value string
		valid bool
	}{
		{"123", true},
		{"1234", true},
		{"12", false},
		{"+12", false},
		// Same rule as contact editing: a digit of any script counts.
		{"١٢٣", true},
		{"١٢", false},
	} {
		contact := &models.Contact{
			Firstname: "Test",
			Phones:    []models.ContactPhone{{Value: tt.value}},
		}
		got := len(ValidateImportedContact(contact)) == 0
		if got != tt.valid {
			t.Errorf("phone %q: valid=%v, want %v", tt.value, got, tt.valid)
		}
	}
}

func TestPhoneComparisonReadsDigitsOfAnyScript(t *testing.T) {
	for _, tt := range []struct{ value, want string }{
		{"+49 (170) 123-456", "49170123456"},
		{"١٢٣٤٥", "12345"},           // Arabic-Indic
		{"۰۹۱۲۳", "09123"},           // Persian
		{"०१२३४५६७८९", "0123456789"}, // Devanagari
		{"１２３", "123"},               // fullwidth
		{"𝟎𝟗𝟘𝟡", "0909"},             // mathematical: runs of ten without a gap between them
		{"abc", ""},
	} {
		if got := normalizePhoneForComparison(tt.value); got != tt.want {
			t.Errorf("normalizePhoneForComparison(%q) = %q, want %q", tt.value, got, tt.want)
		}
	}
}
