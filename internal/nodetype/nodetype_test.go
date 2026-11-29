package nodetype

import (
	"regexp"
	"testing"
)

var kebab = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

var colors = map[string]bool{
	"red": true, "blue": true, "sky": true, "white": true, "grey": true, "magenta": true, "violet": true,
	"cyan": true, "teal": true, "lime": true, "yellow": true, "orange": true, "brown": true,
}

func TestTypesAreWellFormed(t *testing.T) {
	seen := map[string]bool{}

	for _, ty := range All() {
		if !kebab.MatchString(ty.Key) || !kebab.MatchString(ty.Icon) {
			t.Errorf("%+v: key and icon must be kebab-case", ty)
		}

		if ty.Covers == "" {
			t.Errorf("%q does not say what it covers", ty.Key)
		}

		if seen[ty.Key] {
			t.Errorf("%q is listed twice", ty.Key)
		}

		seen[ty.Key] = true

		if !colors[ty.Color] {
			t.Errorf("%q: color %q is not an --icon-* token", ty.Key, ty.Color)
		}

		if ty.Shadow != "primary" && ty.Shadow != "secondary" {
			t.Errorf("%q: shadow %q is neither primary nor secondary", ty.Key, ty.Shadow)
		}
	}
}

func TestLookup(t *testing.T) {
	tests := []struct {
		key, want, icon string
	}{
		{"homestay", "homestay", "house"},
		{"Market stall", "market-stall", "basket"},
		{" market_stall ", "market-stall", "basket"},
		{"bus-station", Other, "hexagon"},
		{"", Other, "hexagon"},
	}

	for _, tt := range tests {
		got := Lookup(tt.key)
		if got.Key != tt.want || got.Icon != tt.icon {
			t.Errorf("Lookup(%q) = %+v, want key %q icon %q", tt.key, got, tt.want, tt.icon)
		}
	}
}
