package models

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func settled(value, region string) ContactPhone {
	p := ContactPhone{Type: "cell", Value: value}
	SettlePhone(&p, region)
	return p
}

func TestSettlePhone(t *testing.T) {
	for in, want := range map[string]string{
		"+33 6 12 34 56 78":         "+33612345678",
		"+33 (0)6 12 34 56 78":      "+33612345678",
		"06 12 34 56 78":            "06 12 34 56 78",
		"0033 6 12 34 56 78":        "0033 6 12 34 56 78",
		"112":                       "112",
		"+33 1 23 45 67 89 ext. 12": "+33 1 23 45 67 89 ext. 12",
		"+33 6 12 34 56 78 (mum)":   "+33 6 12 34 56 78 (mum)",
	} {
		p := settled(in, "FR")
		assert.Equal(t, want, p.Value, in)
		assert.Equal(t, in, p.Typed, in)
		assert.Equal(t, p.Value == "+33612345678", p.Region == "FR", in)
	}
}

func TestProposal(t *testing.T) {
	e164, label, country := Proposal(settled("06 12 34 56 78 (mum)", "FR"), "FR")
	assert.Equal(t, []string{"+33612345678", "mum", "FR"}, []string{e164, label, country})

	rejected := settled("06 12 34 56 78", "FR")
	rejected.Rejected = "FR"
	e164, _, _ = Proposal(rejected, "FR")
	assert.Empty(t, e164)
	e164, _, _ = Proposal(rejected, "CH")
	assert.Equal(t, "+41612345678", e164)

	e164, _, _ = Proposal(settled("+33612345678", "FR"), "CH")
	assert.Empty(t, e164, "a converted number is final")
}

func TestReconcilePhones(t *testing.T) {
	stored := []ContactPhone{{Type: "cell", Value: "+33612345678", Typed: "06 12 34 56 78", Region: "FR"}}
	for in, want := range map[string][2]string{ // value, typed
		"+33612345678":      {"+33612345678", "06 12 34 56 78"},
		"+33 6 12-34-56-78": {"+33612345678", "06 12 34 56 78"},
		// Read in Switzerland now, it is another number than the French one.
		"06 12 34 56 78":    {"06 12 34 56 78", "06 12 34 56 78"},
		"+33 7 98 76 54 32": {"+33798765432", "+33 7 98 76 54 32"},
		"07 98 76 54 32":    {"07 98 76 54 32", "07 98 76 54 32"},
	} {
		incoming := []ContactPhone{{Type: "cell", Value: in}}
		ReconcilePhones(incoming, stored, "CH")
		SettlePhone(&incoming[0], "CH")
		assert.Equal(t, want, [2]string{incoming[0].Value, incoming[0].Typed}, in)
	}
}

func TestReconcilePhonesReviewsANewLabel(t *testing.T) {
	stored := []ContactPhone{{Type: "cell", Value: "+33612345678", Typed: "06 12 34 56 78", Region: "FR"}}
	for in, want := range map[string]string{
		"06 12 34 56 78 (mum)":  "06 12 34 56 78 (mum)",
		"+33612345678 (mum)":    "+33612345678 (mum)",
		"06 12 34 56 78 (Cell)": "+33612345678", // the label the entry has already
	} {
		got := reconciled(stored, []ContactPhone{{Type: "cell", Value: in}}, "FR")
		assert.Equal(t, want, got[0].Value, in)
		if want == in {
			assert.Equal(t, in, got[0].Typed, in)
		}
	}
}

// The stored text already had the label: the entry was accepted with another one, so the
// same text coming back from a card or a file is not new.
func TestReconcilePhonesKeepsAConversionWhenTheLabelledTextReturns(t *testing.T) {
	stored := []ContactPhone{{Type: "cell", Value: "+33612345678", Typed: "06 12 34 56 78 (mum)", Region: "FR"}}
	got := reconciled(stored, []ContactPhone{{Type: "cell", Value: "06 12 34 56 78 (mum)"}}, "FR")
	assert.Equal(t, "+33612345678", got[0].Value)
}

func TestDedupePhones(t *testing.T) {
	a := ContactPhone{Type: "cell", Value: "+33612345678", Typed: "06 12 34 56 78", Region: "FR"}
	b := ContactPhone{Type: "cell", Value: "+33612345678", Typed: "+33 6 12 34 56 78", Region: "FR"}
	work := a
	work.Type = "work"
	assert.Equal(t, []ContactPhone{b, work}, DedupePhones([]ContactPhone{a, b, work}))
}

func TestContactSaveConvertsPhones(t *testing.T) {
	db := setupTestDB(t)
	country := "FR"
	user := User{Username: "u", Email: "u@example.com", DefaultCountry: &country}
	require.NoError(t, db.Create(&user).Error)
	region, err := DefaultRegion(db, user.ID)
	require.NoError(t, err)
	assert.Equal(t, "FR", region)

	contact := Contact{UserID: user.ID, Firstname: "Jane", Phones: []ContactPhone{{Type: "cell", Value: "+33 6 12 34 56 78"}}}
	require.NoError(t, db.Create(&contact).Error)
	want := []ContactPhone{{Type: "cell", Value: "+33612345678", Typed: "+33 6 12 34 56 78", Region: "FR"}}
	var got Contact
	require.NoError(t, db.First(&got, contact.ID).Error)
	assert.Equal(t, want, got.Phones)
	assert.Equal(t, "+33612345678", got.Phone)

	got.Phones = []ContactPhone{{Type: "cell", Value: "+33612345678"}}
	require.NoError(t, db.Save(&got).Error)
	var again Contact
	require.NoError(t, db.First(&again, contact.ID).Error)
	assert.Equal(t, want, again.Phones)
}

// reconciled runs a save: stored entries, then the incoming ones, settled.
func reconciled(stored, incoming []ContactPhone, region string) []ContactPhone {
	ReconcilePhones(incoming, stored, region)
	for i := range incoming {
		SettlePhone(&incoming[i], region)
	}
	return incoming
}

func TestReconcilePhonesKeepsACorrection(t *testing.T) {
	// Read in Switzerland, the old typed text is the very number of the correction.
	got := reconciled(
		[]ContactPhone{{Type: "cell", Value: "+33612345678", Typed: "06 12 34 56 78", Region: "FR"}},
		[]ContactPhone{{Type: "cell", Value: "+41 61 234 56 78"}}, "CH")
	assert.Equal(t, []ContactPhone{{Type: "cell", Value: "+41612345678", Typed: "+41 61 234 56 78", Region: "CH"}}, got)
}

func TestReconcilePhonesTakesExactMatchesFirst(t *testing.T) {
	fr := ContactPhone{Type: "cell", Value: "+33612345678", Typed: "06 12 34 56 78", Region: "FR"}
	got := reconciled([]ContactPhone{fr},
		[]ContactPhone{{Type: "work", Value: "06 12 34 56 78"}, {Type: "cell", Value: "+33612345678"}}, "FR")
	assert.Equal(t, []ContactPhone{{Type: "work", Value: "06 12 34 56 78", Typed: "06 12 34 56 78"}, fr}, got)

	ch := ContactPhone{Type: "cell", Value: "+41612345678", Typed: "+41 61 234 56 78", Region: "CH"}
	got = reconciled([]ContactPhone{fr, ch},
		[]ContactPhone{{Type: "cell", Value: "+41612345678"}, {Type: "cell", Value: "+33612345678"}}, "CH")
	assert.Equal(t, []ContactPhone{ch, fr}, got)
}

func TestReconcilePhonesFollowsARespelledUnconvertedNumber(t *testing.T) {
	got := reconciled(
		[]ContactPhone{{Type: "cell", Value: "06 12 34 56 78", Typed: "06 12 34 56 78", Rejected: "FR"}},
		[]ContactPhone{{Type: "cell", Value: "06.12.34.56.78"}}, "FR")
	assert.Equal(t, []ContactPhone{{Type: "cell", Value: "06.12.34.56.78", Typed: "06.12.34.56.78", Rejected: "FR"}}, got)

	// A converted number typed as E.164 keeps its typed text however it is written.
	plus := ContactPhone{Type: "cell", Value: "+33612345678", Typed: "+33612345678", Region: "FR"}
	got = reconciled([]ContactPhone{plus}, []ContactPhone{{Type: "cell", Value: "+33 6 12 34 56 78"}}, "FR")
	assert.Equal(t, []ContactPhone{plus}, got)
}

func TestRejectedCountries(t *testing.T) {
	both := JoinRejected(JoinRejected("", "FR"), "CH")
	assert.Equal(t, "FR,CH", both)
	assert.Equal(t, both, JoinRejected(both, "FR"))
	for _, region := range []string{"FR", "CH"} {
		e164, _, _ := Proposal(ContactPhone{Value: "06 12 34 56 78", Rejected: both}, region)
		assert.Empty(t, e164, region)
	}
	in := []ContactPhone{{Value: "06 12 34 56 78", Rejected: "CH"}}
	ReconcilePhones(in, []ContactPhone{{Value: "06 12 34 56 78", Typed: "06 12 34 56 78", Rejected: "FR"}}, "FR")
	assert.Equal(t, "FR,CH", in[0].Rejected)
}

func TestReconcilePhonesNationalNumberOverAConvertedOne(t *testing.T) {
	swiss := ContactPhone{Type: "cell", Value: "+41612345678", Typed: "06 12 34 56 78", Region: "CH"}
	edited := ContactPhone{Type: "cell", Value: "06 12 34 56 78", Typed: "06 12 34 56 78"}
	for region, want := range map[string]ContactPhone{
		"FR": edited, // another number: waits for review
		"CH": swiss,  // the same number
		"US": swiss,  // not a number there
		"":   swiss,  // no country to read it in
	} {
		got := reconciled([]ContactPhone{swiss}, []ContactPhone{{Type: "cell", Value: "06 12 34 56 78"}}, region)
		assert.Equal(t, []ContactPhone{want}, got, region)
	}
	e164, _, _ := Proposal(edited, "FR")
	assert.Equal(t, "+33612345678", e164)

	unchanged := reconciled([]ContactPhone{swiss}, []ContactPhone{{Type: "cell", Value: swiss.Value}}, "FR")
	assert.Equal(t, []ContactPhone{swiss}, unchanged, "the default country alone changes nothing")
}
