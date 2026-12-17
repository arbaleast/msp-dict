package profile

import (
	"strings"
	"testing"
)

func TestProfilesConfig(t *testing.T) {
	if DefaultProfile != "lite" {
		t.Fatalf("DefaultProfile = %q, want lite", DefaultProfile)
	}
	if len(Names()) != 3 || Names()[0] != "lite" || Names()[1] != "standard" || Names()[2] != "full" {
		t.Fatalf("unexpected Names(): %v", Names())
	}

	cases := []struct {
		name         string
		limit        int
		exclSingle   bool
		maxUnits     int
		extRatio     float64
		extMinUnits  int
		extMaxUnits  int
		wantDescPart string
	}{
		{"lite", 200000, true, 8, 0.15, 2, 5, "≤200,000 条"},
		{"standard", 800000, false, 16, 0.35, 2, 5, "≤800,000 条"},
		{"full", 0, false, 64, 0, 2, 6, "全量"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p, err := Get(tc.name)
			if err != nil {
				t.Fatalf("Get(%q) failed: %v", tc.name, err)
			}
			if p.Limit != tc.limit {
				t.Errorf("Limit = %d, want %d", p.Limit, tc.limit)
			}
			if p.ExcludeSingle != tc.exclSingle {
				t.Errorf("ExcludeSingle = %v, want %v", p.ExcludeSingle, tc.exclSingle)
			}
			if p.MaxWordUnits != tc.maxUnits {
				t.Errorf("MaxWordUnits = %d, want %d", p.MaxWordUnits, tc.maxUnits)
			}
			if p.ExtendedRatio != tc.extRatio {
				t.Errorf("ExtendedRatio = %v, want %v", p.ExtendedRatio, tc.extRatio)
			}
			if p.ExtendedMinWordUnits != tc.extMinUnits {
				t.Errorf("ExtendedMinWordUnits = %d, want %d", p.ExtendedMinWordUnits, tc.extMinUnits)
			}
			if p.ExtendedMaxWordUnits != tc.extMaxUnits {
				t.Errorf("ExtendedMaxWordUnits = %d, want %d", p.ExtendedMaxWordUnits, tc.extMaxUnits)
			}
			desc := p.Describe()
			if !strings.Contains(desc, tc.wantDescPart) {
				t.Errorf("Describe() = %q, missing %q", desc, tc.wantDescPart)
			}
		})
	}
}

func TestGetInvalidProfile(t *testing.T) {
	for _, bad := range []string{"", "unknown", "LITE", "mini"} {
		t.Run("invalid_"+bad, func(t *testing.T) {
			if _, err := Get(bad); err == nil {
				t.Errorf("expected error for profile %q", bad)
			}
		})
	}
}
