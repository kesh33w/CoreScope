// Package main: default region for first-time visitors (fork: sacmesh).
//
// config defaultRegion names the region selection a visitor gets
// before they have chosen one, e.g. "SMF" or a preset code. It takes the
// same tokens as ?region= (IATA codes, MHz frequencies in frequency mode,
// preset codes). The server writes it into every page's
// <meta name="corescope-default-region"> when it loads the pages, so
// region-filter.js has it synchronously, before any page fetches data; a
// fetched value would arrive after the first requests went out unfiltered.
// A visitor's own choice, "All" included, is saved and always wins.
package main

import (
	"log"
	"regexp"
	"strings"
)

const defaultRegionPlaceholder = "__CORESCOPE_DEFAULT_REGION__"

// Region tokens separated by commas: letters, digits and dots only, so the
// value can never leave the HTML attribute it is written into.
var defaultRegionRe = regexp.MustCompile(`^[A-Z0-9.]+(,[A-Z0-9.]+)*$`)

// DefaultRegionSelection returns config defaultRegion normalised (tokens trimmed and
// upper-cased), or "" when it is unset or invalid; an invalid value is logged.
func (c *Config) DefaultRegionSelection() string {
	if c == nil {
		return ""
	}
	raw := strings.TrimSpace(c.DefaultRegion)
	if raw == "" {
		return ""
	}
	parts := strings.Split(raw, ",")
	tokens := make([]string, 0, len(parts))
	for _, p := range parts {
		if t := strings.ToUpper(strings.TrimSpace(p)); t != "" {
			tokens = append(tokens, t)
		}
	}
	v := strings.Join(tokens, ",")
	if !defaultRegionRe.MatchString(v) {
		log.Printf("[config] warning: defaultRegion %q is not a comma-separated list of region codes; ignoring it", raw)
		return ""
	}
	return v
}

// withDefaultRegion fills the default-region placeholder of every page.
// An empty region leaves the meta tag empty, which means "all regions".
func withDefaultRegion(pages map[string][]byte, region string) {
	for p, body := range pages {
		pages[p] = []byte(strings.ReplaceAll(string(body), defaultRegionPlaceholder, region))
	}
}
