package models

import (
	"strings"
	"time"
)

// IsBirthday reports whether s is a birthday in the stored format, YYYY-MM-DD or --MM-DD
// when the year is unknown, on a day that exists. Without a year the 29th of February does.
// A birthday may lie in the future: an expected date of birth is one.
func IsBirthday(s string) bool {
	// 2000 is a leap year, so it has every day a birthday without a year can be on.
	if md, yearless := strings.CutPrefix(s, "--"); yearless {
		s = "2000-" + md
	}
	_, err := time.Parse(time.DateOnly, s)
	return err == nil
}
