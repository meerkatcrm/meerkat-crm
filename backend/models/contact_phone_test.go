package models

import (
	"reflect"
	"testing"
)

func TestSettlePhones(t *testing.T) {
	stored := []ContactPhone{{Type: "cell", Value: "+33612345678", Typed: "06 12 34 56 78"}}
	for name, tt := range map[string]struct{ in, want []ContactPhone }{
		"converts and keeps the typed text": {
			[]ContactPhone{{Value: "01 23 45 67 89"}},
			[]ContactPhone{{Value: "+33123456789", Typed: "01 23 45 67 89"}},
		},
		"a value alone gets its typed text back": {
			[]ContactPhone{{Type: "cell", Value: "+33612345678", Display: "x"}},
			[]ContactPhone{{Type: "cell", Value: "+33612345678", Typed: "06 12 34 56 78"}},
		},
		"typed text of another number is dropped": {
			[]ContactPhone{{Value: "+33123456789", Typed: "06 12 34 56 78"}},
			[]ContactPhone{{Value: "+33123456789"}},
		},
		"two spellings of one number become one": {
			[]ContactPhone{{Type: "cell", Value: "+33612345678"}, {Type: "cell", Value: "0612345678"}},
			[]ContactPhone{{Type: "cell", Value: "+33612345678", Typed: "06 12 34 56 78"}},
		},
		"a label is not lost to an unlabelled twin": {
			[]ContactPhone{{Value: "+33123456789"}, {Type: "work", Value: "01 23 45 67 89"}},
			[]ContactPhone{{Type: "work", Value: "+33123456789", Typed: "01 23 45 67 89"}},
		},
		"not derivable stays as typed": {
			[]ContactPhone{{Value: "12-34"}},
			[]ContactPhone{{Value: "12-34"}},
		},
	} {
		if got := settlePhones(tt.in, stored, "FR"); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

// Two entries of one number each keep their own typed text, whatever their order.
func TestSettlePhonesPrefersTheSameLabel(t *testing.T) {
	stored := []ContactPhone{
		{Type: "home", Value: "+33612345678", Typed: "06 12 34 56 78"},
		{Type: "work", Value: "+33612345678", Typed: "0612345678"},
	}
	got := settlePhones([]ContactPhone{{Type: "work", Value: "+33612345678"}, {Type: "home", Value: "+33612345678"}}, stored, "FR")
	if got[0].Typed != "0612345678" || got[1].Typed != "06 12 34 56 78" {
		t.Errorf("%+v", got)
	}
}

func TestSettlePhonesKeepsNumberWhenCountryChanges(t *testing.T) {
	stored := []ContactPhone{{Value: "+41795551234", Typed: "079 555 12 34"}}
	for _, region := range []string{"US", ""} {
		got := settlePhones([]ContactPhone{{Value: "079 555 12 34"}}, stored, region)
		if !reflect.DeepEqual(got, stored) {
			t.Errorf("region %q: %+v", region, got)
		}
	}
}
