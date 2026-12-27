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
