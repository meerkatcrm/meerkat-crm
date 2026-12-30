package models

import (
	"cmp"
	"slices"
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
	if n.E164 == "" || n.Extension != "" || slices.Contains(strings.Split(p.Rejected, ","), n.Region) {
		return "", "", ""
	}
	return n.E164, label, n.Region
}

// JoinRejected adds the countries of more to list; both are comma-separated, as Rejected is.
func JoinRejected(list, more string) string {
	for _, country := range strings.Split(more, ",") {
		if country != "" && !slices.Contains(strings.Split(list, ","), country) {
			list = strings.TrimPrefix(list+","+country, ",")
		}
	}
	return list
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
	// A typed text without "+" is read in the default country, so it says nothing about
	// a number that states its own: "+41 …" corrects a stored "+33 …" typed as "06 …".
	sameStored := func(in, s ContactPhone) bool {
		// A national number that is another one in the default country of today replaces
		// the converted one: it was typed over it.
		if IsConverted(s.Value) && !phone.HasPlus(in.Value) {
			number, _ := phone.Split(in.Value)
			if n := phone.Parse(number, region); n.E164 != "" && n.E164 != s.Value {
				return false
			}
		}
		return sameNumber(in.Value, s.Value, region) ||
			(!phone.HasPlus(in.Value) && sameNumber(in.Value, s.Typed, region))
	}
	sameLabel := func(in, s ContactPhone) bool { return strings.EqualFold(in.Type, s.Type) }
	// Closest first, over all entries before the next: a looser match never takes the
	// stored entry that another one matches exactly.
	passes := []func(in, s ContactPhone) bool{
		func(in, s ContactPhone) bool { return in.Value == s.Value && in.Typed == s.Typed },
		func(in, s ContactPhone) bool { return in.Value == s.Value && sameLabel(in, s) },
		func(in, s ContactPhone) bool { return in.Value == s.Value },
		func(in, s ContactPhone) bool { return sameLabel(in, s) && sameStored(in, s) },
		sameStored,
	}
	used := make([]bool, len(stored))
	match := make([]int, len(incoming)) // 1 + the index in stored, 0 for none
	for _, pass := range passes {
		for i, in := range incoming {
			for j := 0; match[i] == 0 && j < len(stored); j++ {
				if !used[j] && pass(in, stored[j]) {
					match[i], used[j] = j+1, true
				}
			}
		}
	}
	for i := range incoming {
		in := &incoming[i]
		if match[i] == 0 {
			// A new number. What came along belongs to it only if typed is the same number.
			if in.Typed != "" && !sameNumber(in.Value, in.Typed, region) {
				in.Typed, in.Rejected, in.Kept = "", "", false
			}
			continue
		}
		s := stored[match[i]-1]
		// A label written into the text of a converted number is new: the entry goes back
		// to review, which proposes it.
		_, label := phone.Split(in.Value)
		_, had := phone.Split(s.Typed)
		relabelled := IsConverted(s.Value) && !IsConverted(in.Value) &&
			label != "" && !strings.EqualFold(label, in.Type) && !strings.EqualFold(label, had)
		in.Typed = cmp.Or(s.Typed, s.Value)
		if relabelled {
			in.Typed = in.Value
		}
		// An unconverted entry that was only the value follows its new spelling.
		if in.Typed == s.Value && !IsConverted(s.Value) && !IsConverted(in.Value) {
			in.Typed = in.Value
		}
		in.Rejected = JoinRejected(s.Rejected, in.Rejected)
		in.Kept = in.Kept || s.Kept
		if !relabelled && !IsConverted(in.Value) && IsConverted(s.Value) {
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
