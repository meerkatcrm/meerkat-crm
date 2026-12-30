package phone

import (
	"os"
	"runtime/debug"
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	for _, tt := range []struct {
		value, region string
		want          Number
	}{
		{"06 12 34 56 78", "FR", Number{E164: "+33612345678", Region: "FR"}},
		{"06 12 34 56 78", "", Number{Issue: "no_country"}},
		{"+33 (0)6 12 34 56 78", "", Number{E164: "+33612345678", Region: "FR"}},
		{"+33 1 23 45 67 89 ext. 12", "", Number{E164: "+33123456789", Region: "FR", Extension: "12"}},
		{"112", "FR", Number{Issue: "invalid"}},
		{"+33 00", "", Number{Issue: "invalid"}},
	} {
		if got := Parse(tt.value, tt.region); got != tt.want {
			t.Errorf("Parse(%q, %q) = %+v, want %+v", tt.value, tt.region, got, tt.want)
		}
	}
}

func TestSplit(t *testing.T) {
	for value, want := range map[string][2]string{
		"06 12 34 56 78 (mum)":    {"06 12 34 56 78", "mum"},
		"06 12 34 56 78 mum":      {"06 12 34 56 78", "mum"},
		"06 12 34 56 78 - mum":    {"06 12 34 56 78", "mum"},
		"06 12 34 56 78, mum":     {"06 12 34 56 78", "mum"},
		"06-12-34-56-78":          {"06-12-34-56-78", ""},
		"+33612345678,123":        {"+33612345678,123", ""},
		"0800 00-FLOWERS":         {"0800 00-FLOWERS", ""},
		"+33 (0)6 12 34 56 78":    {"+33 (0)6 12 34 56 78", ""},
		"01 23 45 67 89 ext. 12":  {"01 23 45 67 89 ext. 12", ""},
		"01 23 45 67 89 (ext 12)": {"01 23 45 67 89 (ext 12)", ""},
		"1-800-FLOWERS":           {"1-800-FLOWERS", ""},
		"mum":                     {"mum", ""},
		"1 800 FLOWERS":           {"1 800 FLOWERS", ""},
		"0800 00 FLOWERS":         {"0800 00 FLOWERS", ""},
	} {
		number, label := Split(value)
		if number != want[0] || label != want[1] {
			t.Errorf("Split(%q) = %q, %q", value, number, label)
		}
	}
}

func TestKey(t *testing.T) {
	if a, b := Key("06 12 34 56 78 (mum)", "FR"), Key("+33612345678", "FR"); a != b {
		t.Errorf("%q != %q", a, b)
	}
	if a, b := Key("+33 1 23 45 67 89 ext. 12", ""), Key("+33 1 23 45 67 89 ext. 13", ""); a == b {
		t.Errorf("extensions ignored: %q", a)
	}
	if a, b := Key("1 800 FLOWERS", ""), Key("1 800 CONTACTS", ""); a == b {
		t.Errorf("vanity words ignored: %q", a)
	}
	if a, b := Key("1-800-FLOWERS", ""), Key("1 800 flowers", ""); a != b {
		t.Errorf("%q != %q", a, b)
	}
	if got := Key("06 12 34 56 78", ""); got != "0612345678" {
		t.Errorf("Key = %q", got)
	}
}

func TestRegions(t *testing.T) {
	if !IsRegion("FR") || IsRegion("XX") || IsRegion("") {
		t.Error("IsRegion")
	}
}

func TestParserVersion(t *testing.T) {
	gomod, err := os.ReadFile("../go.mod")
	if err != nil || !strings.Contains(string(gomod), parserModule+" ") {
		t.Errorf("go.mod does not require %q: %v", parserModule, err)
	}
	// A test binary lists its dependencies only from Go 1.27 on; a built one always does.
	if info, ok := debug.ReadBuildInfo(); ok && len(info.Deps) > 0 {
		if v := ParserVersion(); strings.HasSuffix(v, "unknown") {
			t.Errorf("ParserVersion() = %q", v)
		}
	}
}
