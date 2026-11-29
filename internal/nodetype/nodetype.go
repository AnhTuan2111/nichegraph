// Package nodetype holds the Entity types a graph can show: the "Graph node" variants of the Figma file (component set
// 6:472), each with the Phosphor icon, the --icon-* color and the shadow color drawn there. The model picks every
// Entity's type from this list, so each node is drawn as Figma draws it; types.json is exported from Figma.
package nodetype

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"
)

// Type is one Entity type.
type Type struct {
	// Key is the type in kebab-case, as the model writes it and the store keeps it ("market-stall").
	Key string `json:"key"`
	// Name is the Figma variant's name, in English ("Market stall").
	Name string `json:"name"`
	// Covers says what the model files under the type, so several kinds of thing share one icon ("markets, market
	// stalls, street vendors").
	Covers string `json:"covers"`
	// Icon is the Phosphor icon in kebab-case ("basket").
	Icon string `json:"icon"`
	// Color is the icon's fill, an --icon-* token ("yellow").
	Color string `json:"color"`
	// Shadow is the hard shadow's token, "primary" (red) or "secondary" (blue).
	Shadow string `json:"shadow"`
}

// Other is the type used when none fits, and for types stored before this list existed.
const Other = "other"

//go:embed types.json
var raw []byte

var (
	all   []Type
	byKey = map[string]Type{}
)

func init() {
	if err := json.Unmarshal(raw, &all); err != nil {
		panic(fmt.Sprintf("nodetype: reading types.json: %v", err))
	}

	for _, t := range all {
		byKey[t.Key] = t
	}

	if _, ok := byKey[Other]; !ok {
		panic("nodetype: types.json has no " + Other)
	}
}

// All returns every type, in the Figma file's order.
func All() []Type {
	return append([]Type(nil), all...)
}

// Prompt lists every type for the model, one per line as "key: what it covers".
func Prompt() string {
	lines := make([]string, len(all))
	for i, t := range all {
		lines[i] = "- " + t.Key + ": " + t.Covers
	}

	return strings.Join(lines, "\n")
}

// Lookup returns the type with the given key; a key not in the list, such as one the model made up or one stored
// before the list existed, is drawn as Other.
func Lookup(key string) Type {
	if t, ok := byKey[Normalize(key)]; ok {
		return t
	}

	return byKey[Other]
}

// Normalize turns what the model wrote into a key: lower case, spaces and underscores as hyphens ("Market stall" and
// "market_stall" are "market-stall"). It does not check that the key is in the list.
func Normalize(key string) string {
	key = strings.ToLower(strings.TrimSpace(key))
	key = strings.NewReplacer(" ", "-", "_", "-").Replace(key)

	return key
}
