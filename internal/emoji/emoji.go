// Package emoji is GitHub's emoji shortcodes (:books:) and the Unicode emoji
// each stands for, from gemoji (github/gemoji, db/emoji.json, MIT), the
// table GitHub renders them with. gemoji.json is that table cut down to each
// emoji and its aliases, at the commit specs/github/pins.env pins
// (GEMOJI_COMMIT); specs/github/refresh.sh update remakes it. GitHub's custom
// emoji (:octocat:, :shipit:), which it renders as images, aren't in it.
package emoji

import (
	_ "embed"
	"encoding/json"
	"strings"
	"sync"
)

//go:embed gemoji.json
var table []byte

// entry is one of gemoji's emoji.
type entry struct {
	Emoji   string   `json:"emoji"`
	Aliases []string `json:"aliases"`
}

// byAlias is the embedded table read once, then only read.
var byAlias = sync.OnceValue(func() map[string]string { //nolint:gochecknoglobals // a constant table, parsed on first use
	var entries []entry
	if err := json.Unmarshal(table, &entries); err != nil {
		panic("emoji: gemoji.json: " + err.Error())
	}
	out := make(map[string]string, len(entries))
	for _, e := range entries {
		for _, a := range e.Aliases {
			out[a] = e.Emoji
		}
	}
	return out
})

// Unicode is the emoji a shortcode such as ":books:" stands for, and false
// for anything else: a shortcode gemoji doesn't have (GitHub's custom
// emoji among them), or text that isn't one shortcode.
func Unicode(shortcode string) (string, bool) {
	alias, ok := strings.CutPrefix(shortcode, ":")
	if !ok {
		return "", false
	}
	alias, ok = strings.CutSuffix(alias, ":")
	if !ok || alias == "" {
		return "", false
	}
	u, ok := byAlias()[alias]
	return u, ok
}
