// Package main: nav logo wordmark (fork: sacmesh).
//
// The nav logo is an inline SVG reading "CORE" + the scope icon + "SCOPE".
// config branding.wordmark replaces the first word, so a deployment branded
// e.g. SacScope reads "SAC" + icon + "SCOPE" and keeps the themed inline logo
// (an operator logoUrl image cannot follow the theme colours). The server
// fills the page placeholder when it loads the pages, like defaultRegion.
package main

import (
	"log"
	"regexp"
	"strings"
)

const (
	wordmarkPlaceholder = "__CORESCOPE_WORDMARK__"
	defaultWordmark     = "CORE"
)

// Up to 4 capitals or digits: the logo viewBox has room for as many as "CORE"
// (the text is right-anchored at the icon), and it is written
// straight into SVG text, so nothing else may get through.
var wordmarkRe = regexp.MustCompile(`^[A-Z0-9]{1,4}$`)

// BrandWordmark returns config branding.wordmark upper-cased, or "CORE" when
// it is unset or invalid; an invalid value is logged.
func (c *Config) BrandWordmark() string {
	if c == nil || c.Branding == nil {
		return defaultWordmark
	}
	raw, ok := c.Branding["wordmark"].(string)
	if !ok || strings.TrimSpace(raw) == "" {
		if v, present := c.Branding["wordmark"]; present && !ok {
			log.Printf("[config] warning: branding.wordmark %v is not a string; using %q", v, defaultWordmark)
		}
		return defaultWordmark
	}
	v := strings.ToUpper(strings.TrimSpace(raw))
	if !wordmarkRe.MatchString(v) {
		log.Printf("[config] warning: branding.wordmark %q must be 1-4 letters or digits; using %q", raw, defaultWordmark)
		return defaultWordmark
	}
	return v
}

// withWordmark fills the wordmark placeholder of every page ("" means CORE).
func withWordmark(pages map[string][]byte, wordmark string) {
	if wordmark == "" {
		wordmark = defaultWordmark
	}
	for p, body := range pages {
		pages[p] = []byte(strings.ReplaceAll(string(body), wordmarkPlaceholder, wordmark))
	}
}
