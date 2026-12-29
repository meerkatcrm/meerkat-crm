package carddav

import (
	"fmt"
	"strings"

	"github.com/emersion/go-vcard"
	"github.com/emersion/go-webdav/carddav"
)

// filterAddressObjects answers an addressbook-query (RFC 6352, section 8.6). It
// stands in for go-webdav's carddav.Filter, which compares text by its bytes and
// looks at the first instance of a property only. The default collation of a
// text-match, i;unicode-casemap, ignores case, and a contact is found by any of
// its email addresses, not only the first.
func filterAddressObjects(query *carddav.AddressBookQuery, objects []carddav.AddressObject) ([]carddav.AddressObject, error) {
	out := make([]carddav.AddressObject, 0, len(objects))
	for _, object := range objects {
		matched, err := matchesQuery(query, object.Card)
		if err != nil {
			return nil, err
		}
		if !matched {
			continue
		}
		out = append(out, requestedProperties(query.DataRequest, object))
		if query.Limit > 0 && len(out) >= query.Limit {
			break
		}
	}
	return out, nil
}

// allOf reports whether every test passes (carddav.FilterAllOf) or any does.
func allOf[T any](test carddav.FilterTest, items []T, matches func(T) bool) (bool, error) {
	switch test {
	case carddav.FilterAnyOf, "":
		for _, item := range items {
			if matches(item) {
				return true, nil
			}
		}
		return false, nil
	case carddav.FilterAllOf:
		for _, item := range items {
			if !matches(item) {
				return false, nil
			}
		}
		return true, nil
	}
	return false, fmt.Errorf("unknown filter test %q", test)
}

func matchesQuery(query *carddav.AddressBookQuery, card vcard.Card) (bool, error) {
	var failed error
	matched, err := allOf(query.FilterTest, query.PropFilters, func(filter carddav.PropFilter) bool {
		ok, err := matchesPropFilter(filter, card)
		if err != nil {
			failed = err
		}
		return ok
	})
	if failed != nil {
		return false, failed
	}
	return matched, err
}

func matchesPropFilter(filter carddav.PropFilter, card vcard.Card) (bool, error) {
	// A property may be in a group (item1.EMAIL) and is named in any case.
	var fields []*vcard.Field
	for name, named := range card {
		if strings.EqualFold(name, filter.Name) {
			fields = append(fields, named...)
		}
	}
	if len(fields) == 0 || filter.IsNotDefined {
		return filter.IsNotDefined && len(fields) == 0, nil
	}
	if len(filter.TextMatches) == 0 && len(filter.Params) == 0 {
		return true, nil
	}
	for _, match := range filter.TextMatches {
		if !validMatchType(match.MatchType) {
			return false, fmt.Errorf("unknown text-match type %q", match.MatchType)
		}
	}

	// The property matches when one of its instances passes the tests.
	for _, field := range fields {
		tests := make([]func() bool, 0, len(filter.TextMatches)+len(filter.Params))
		for _, match := range filter.TextMatches {
			tests = append(tests, func() bool { return matchesText(match, field.Value) })
		}
		for _, param := range filter.Params {
			tests = append(tests, func() bool { return matchesParam(param, field) })
		}
		matched, err := allOf(filter.Test, tests, func(test func() bool) bool { return test() })
		if err != nil {
			return false, err
		}
		if matched {
			return true, nil
		}
	}
	return false, nil
}

func matchesParam(filter carddav.ParamFilter, field *vcard.Field) bool {
	var values []string
	for name, named := range field.Params {
		if strings.EqualFold(name, filter.Name) {
			values = append(values, named...)
		}
	}
	if len(values) == 0 || filter.IsNotDefined {
		return filter.IsNotDefined && len(values) == 0
	}
	if filter.TextMatch == nil {
		return true
	}
	for _, value := range values {
		if matchesText(*filter.TextMatch, value) {
			return true
		}
	}
	return false
}

func validMatchType(t carddav.MatchType) bool {
	switch t {
	case carddav.MatchEquals, carddav.MatchContains, carddav.MatchStartsWith, carddav.MatchEndsWith, "":
		return true
	}
	return false
}

// matchesText compares without regard to case, as i;unicode-casemap does.
func matchesText(match carddav.TextMatch, value string) bool {
	value, text := strings.ToLower(value), strings.ToLower(match.Text)
	var ok bool
	switch match.MatchType {
	case carddav.MatchEquals:
		ok = value == text
	case carddav.MatchStartsWith:
		ok = strings.HasPrefix(value, text)
	case carddav.MatchEndsWith:
		ok = strings.HasSuffix(value, text)
	default:
		ok = strings.Contains(value, text)
	}
	return ok != match.NegateCondition
}

// requestedProperties cuts the card down to the properties the query asks for.
// VERSION stays: a card without it cannot be written.
func requestedProperties(request carddav.AddressDataRequest, object carddav.AddressObject) carddav.AddressObject {
	if request.AllProp || len(request.Props) == 0 {
		return object
	}
	card := vcard.Card{vcard.FieldVersion: object.Card[vcard.FieldVersion]}
	for _, wanted := range request.Props {
		for name, fields := range object.Card {
			if strings.EqualFold(name, wanted) {
				card[name] = fields
			}
		}
	}
	object.Card = card
	return object
}
