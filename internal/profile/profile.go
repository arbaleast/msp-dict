// Package profile defines the three release tiers (lite, standard, full).
package profile

import "fmt"

// Profile describes the filtering and quota policy for a release tier.
type Profile struct {
	Name                 string
	Label                string
	Limit                int     // <= 0 means unlimited
	ExcludeSingle        bool    // Whether to exclude single-unit words
	MaxWordUnits         int     // Max UTF-16 units for base words
	MinFreq              int     // Minimum source frequency
	ExtendedRatio        float64 // Max ratio of extended sources (<= 0 means unlimited / disabled)
	ExtendedMaxWordUnits int     // Max UTF-16 units for extended words
	ExtendedMinWordUnits int     // Min UTF-16 units for extended words
	AliasV               bool    // Whether to derive jv/qv/xv/yv aliases (opt-in)
	MaxTotalEntries      int     // Alias-mode packing budget; 0 disables (only applies when AliasV && > 0)
}

// Describe returns a human-readable summary of the profile.
func (p Profile) Describe() string {
	limitStr := "全量"
	if p.Limit > 0 {
		limitStr = fmt.Sprintf("≤%s 条", formatComma(p.Limit))
	}
	singleStr := "含单字"
	if p.ExcludeSingle {
		singleStr = "剔除单字"
	}
	return fmt.Sprintf("%s（%s，%s，词条≤%d 字）", p.Label, limitStr, singleStr, p.MaxWordUnits)
}

func formatComma(n int) string {
	s := fmt.Sprintf("%d", n)
	if len(s) <= 3 {
		return s
	}
	var out []byte
	rem := len(s) % 3
	if rem > 0 {
		out = append(out, s[:rem]...)
	}
	for i := rem; i < len(s); i += 3 {
		if len(out) > 0 {
			out = append(out, ',')
		}
		out = append(out, s[i:i+3]...)
	}
	return string(out)
}

// DefaultProfile is the recommended tier for built-in Windows Microsoft Pinyin.
const DefaultProfile = "lite"

// Names returns profile names in canonical display order.
func Names() []string {
	return append([]string(nil), order...)
}

// order is private so callers cannot reorder the canonical display sequence.
var order = []string{"lite", "standard", "full"}

// profiles maps tier names to their definitions.
var profiles = map[string]Profile{
	"lite": {
		Name:                 "lite",
		Label:                "核心主力档",
		Limit:                200000,
		ExcludeSingle:        true,
		MaxWordUnits:         8,
		MinFreq:              0,
		ExtendedRatio:        0.15,
		ExtendedMaxWordUnits: 5,
		ExtendedMinWordUnits: 2,
		AliasV:               false,
		MaxTotalEntries:      200000,
	},
	"standard": {
		Name:                 "standard",
		Label:                "全能进阶档",
		Limit:                800000,
		ExcludeSingle:        false,
		MaxWordUnits:         16,
		MinFreq:              0,
		ExtendedRatio:        0.35,
		ExtendedMaxWordUnits: 5,
		ExtendedMinWordUnits: 2,
		AliasV:               false,
		MaxTotalEntries:      0,
	},
	"full": {
		Name:                 "full",
		Label:                "全量档",
		Limit:                0,
		ExcludeSingle:        false,
		MaxWordUnits:         64,
		MinFreq:              0,
		ExtendedRatio:        0,
		ExtendedMaxWordUnits: 6,
		ExtendedMinWordUnits: 2,
		AliasV:               false,
		MaxTotalEntries:      0,
	},
}

// Get returns the Profile for name or an error if unknown.
func Get(name string) (Profile, error) {
	p, ok := profiles[name]
	if !ok {
		return Profile{}, fmt.Errorf("未知的 profile: %q，可选: lite, standard, full", name)
	}
	return p, nil
}
