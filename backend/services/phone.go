package services

import (
	"meerkat/models"
	"meerkat/phone"
)

// phoneEntryKey tells the entries of two lists apart, whatever the spelling of a number.
func phoneEntryKey(region string) func(models.ContactPhone) string {
	return func(p models.ContactPhone) string { return phone.Key(p.Value, region) }
}
