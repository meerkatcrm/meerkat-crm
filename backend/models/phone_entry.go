package models

import (
	"cmp"
	"strings"

	"meerkat/phone"
)

// IsConverted reports whether value is a valid number in E.164 form.
func IsConverted(value string) bool {
	return value != "" && phone.Parse(value, "").E164 == value
}

// SettlePhone derives the fields of one entry and converts a number that states its
// country and nothing else.
func SettlePhone(p *ContactPhone, region string) {
	p.Typed = cmp.Or(p.Typed, p.Value)
	if IsConverted(p.Value) {
		p.Region, p.Issue = phone.Parse(p.Value, "").Region, ""
		return
	}
	number, label := phone.Split(p.Value)
	n := phone.Parse(number, region)
	p.Region, p.Issue = "", n.Issue
	if label == "" && n.E164 != "" && n.Extension == "" && phone.HasPlus(number) {
		p.Value, p.Region = n.E164, n.Region
	}
}

// Proposal is what the review offers for an unconverted entry; e164 is "" for none.
func Proposal(p ContactPhone, region string) (e164, label, country string) {
	if IsConverted(p.Value) {
		return "", "", ""
	}
	number, label := phone.Split(p.Value)
	n := phone.Parse(number, region)
	if n.E164 == "" || n.Extension != "" || n.Region == p.Rejected {
		return "", "", ""
	}
	if r := []rune(label); len(r) > 30 { // the limit of Type
		label = string(r[:30])
	}
	return n.E164, label, n.Region
}

// sameNumber reports whether two spellings are one number. A converted one says which
// country the other is read in, whatever the default country is now.
func sameNumber(a, b, region string) bool {
	if a == "" || b == "" {
		return false
	}
	if IsConverted(b) {
		a, b = b, a
	}
	if IsConverted(a) {
		region = phone.Parse(a, "").Region
	}
	return a == b || phone.Key(a, region) == phone.Key(b, region)
}

// ReconcilePhones carries what only the server keeps from the stored entries to the
// incoming ones: a card or a request holds the value alone.
func ReconcilePhones(incoming, stored []ContactPhone, region string) {
	used := make([]bool, len(stored))
	// Closest first: the very same entry, then the same label, then only the number.
	passes := []func(in, s ContactPhone) bool{
		func(in, s ContactPhone) bool { return in.Value == s.Value && in.Typed == s.Typed },
		func(in, s ContactPhone) bool { return strings.EqualFold(in.Type, s.Type) },
		func(ContactPhone, ContactPhone) bool { return true },
	}
	find := func(in ContactPhone) int {
		for _, pass := range passes {
			for j, s := range stored {
				if !used[j] && pass(in, s) &&
					(sameNumber(in.Value, s.Value, region) || sameNumber(in.Value, s.Typed, region)) {
					return j
				}
			}
		}
		return -1
	}
	for i := range incoming {
		in := &incoming[i]
		j := find(*in)
		if j < 0 {
			// A new number. What came along belongs to it only if typed is the same number.
			if in.Typed != "" && !sameNumber(in.Value, in.Typed, region) {
				in.Typed, in.Rejected, in.Kept = "", "", false
			}
			continue
		}
		used[j] = true
		s := stored[j]
		in.Typed = cmp.Or(s.Typed, s.Value)
		in.Rejected = cmp.Or(in.Rejected, s.Rejected)
		in.Kept = in.Kept || s.Kept
		if !IsConverted(in.Value) && IsConverted(s.Value) {
			in.Value = s.Value
		}
	}
}

// DedupePhones merges converted entries with the same number and label, keeping the one
// typed with "+".
func DedupePhones(phones []ContactPhone) []ContactPhone {
	out := make([]ContactPhone, 0, len(phones))
	at := map[[2]string]int{}
	for _, p := range phones {
		if p.Region == "" || p.Kept {
			out = append(out, p)
			continue
		}
		key := [2]string{p.Value, strings.ToLower(p.Type)}
		if i, ok := at[key]; ok {
			if phone.HasPlus(p.Typed) && !phone.HasPlus(out[i].Typed) {
				out[i] = p
			}
			continue
		}
		at[key] = len(out)
		out = append(out, p)
	}
	return out
}
