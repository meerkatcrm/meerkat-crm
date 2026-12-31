package phone

import "testing"

func TestE164(t *testing.T) {
	for _, tt := range []struct{ value, region, want string }{
		{"06 12 34 56 78", "FR", "+33612345678"},
		{"+33 (0)6 12 34 56 78", "", "+33612345678"},
		{"06 12 34 56 78", "", ""},
		{"06 12 34 56 78 (mum)", "FR", ""},
		{"+33 1 23 45 67 89 ext. 12", "", ""},
		{"112", "FR", ""},
	} {
		if got := E164(tt.value, tt.region); got != tt.want {
			t.Errorf("E164(%q, %q) = %q, want %q", tt.value, tt.region, got, tt.want)
		}
	}
}

func TestDisplay(t *testing.T) {
	if got := Display("+33612345678"); got != "+33 6 12 34 56 78" {
		t.Errorf("Display = %q", got)
	}
	if got := Display("06 12-34"); got != "06 12-34" {
		t.Errorf("Display = %q", got)
	}
}

func TestKeyAndSearchTerm(t *testing.T) {
	if Key("06 12 34 56 78", "FR") != Key("+33612345678", "FR") {
		t.Error("national and E.164 differ")
	}
	for term, want := range map[string]string{
		"06 12 34 56 78": "612345678", "+33612345678": "612345678", "0612": "0612", "mum": "mum",
	} {
		if got := SearchTerm(term, "FR"); got != want {
			t.Errorf("SearchTerm(%q) = %q, want %q", term, got, want)
		}
	}
}
