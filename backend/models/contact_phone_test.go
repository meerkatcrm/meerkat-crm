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
