package models

import (
	"slices"
	"strings"
)

// Modes of a per-user circle filter. A user has two: one for the built-in CardDAV
// server (CardDAVCircleMode) and one for upcoming birthdays (BirthdayCircleMode).
const (
	CircleFilterAll     = "all"
	CircleFilterInclude = "include"
	CircleFilterExclude = "exclude"
)

// CircleFilterMatches reports whether a contact in contactCircles passes the
// given filter. "include" passes contacts in at least one of filterCircles,
// "exclude" drops them, any other mode passes all.
// Circle names compare case-insensitively, as they do in validateUniqueCircles.
func CircleFilterMatches(mode string, filterCircles, contactCircles []string) bool {
	if mode != CircleFilterInclude && mode != CircleFilterExclude {
		return true
	}
	inFilter := slices.ContainsFunc(contactCircles, func(c string) bool {
		return slices.ContainsFunc(filterCircles, func(f string) bool {
			return strings.EqualFold(strings.TrimSpace(c), strings.TrimSpace(f))
		})
	})
	return inFilter == (mode == CircleFilterInclude)
}
