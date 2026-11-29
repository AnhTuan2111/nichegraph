package run

import (
	"regexp"
	"strings"
)

// adWords are the signs of advertising issue #1 lists (vision's examples; "zl", "dm" and a few easy signs: owner,
// 2026-11-28). They are matched as whole words, case aside, so "dm" does not match inside another word.
var adWords = []string{"inbox", "ib", "zalo", "zl", "dm", "liên hệ", "lh", "hotline"}

var (
	adWordPattern = regexp.MustCompile(`(?i)(^|[^\p{L}\p{N}])(` + strings.Join(quoteAll(adWords), "|") +
		`)($|[^\p{L}\p{N}])`)
	// phonePattern matches a Vietnamese phone number: 0 or +84, then nine digits, spaces or dots allowed between
	// groups ("0912 345 678", "+84.912.345.678").
	phonePattern = regexp.MustCompile(`(^|[^\d])(\+84|0)[\s.]?[1-9](\d[\s.]?){7}\d($|[^\d])`)
)

// isAd says whether a Post's text carries a sign of advertising: a phone number or one of adWords. No model is asked
// (issue #1, step 3); advertising is researched further later.
func isAd(text string) bool {
	return phonePattern.MatchString(text) || adWordPattern.MatchString(text)
}

func quoteAll(words []string) []string {
	out := make([]string, len(words))
	for i, w := range words {
		out[i] = regexp.QuoteMeta(w)
	}

	return out
}
