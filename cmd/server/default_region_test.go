package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDefaultRegionSelection(t *testing.T) {
	cases := map[string]string{
		"":              "",
		"   ":           "",
		"SMF":           "SMF",
		" smf ":         "SMF",
		"smf, sjc":      "SMF,SJC",
		"909.875,SMF":   "909.875,SMF",
		"SMF909":        "SMF909",
		`SMF"><script>`: "",
		"SMF;SJC":       "",
		"SMF,,SJC":      "SMF,SJC",
	}
	for in, want := range cases {
		if got := (&Config{DefaultRegion: in}).DefaultRegionSelection(); got != want {
			t.Errorf("DefaultRegionSelection(%q) = %q, want %q", in, got, want)
		}
	}
	if got := (*Config)(nil).DefaultRegionSelection(); got != "" {
		t.Errorf("nil config: got %q", got)
	}
}

// The server fills the meta tag of every page it serves; with no default the
// tag is left empty (all regions).
func TestSpaHandlerFillsDefaultRegion(t *testing.T) {
	dir := t.TempDir()
	page := `<html><head><meta name="corescope-default-region" content="__CORESCOPE_DEFAULT_REGION__"></head></html>`
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte(page), 0o644); err != nil {
		t.Fatal(err)
	}
	for region, want := range map[string]string{
		"SMF": `content="SMF"`,
		"":    `content=""`,
	} {
		h := spaHandler(dir, http.FileServer(http.Dir(dir)), "", pageVars{DefaultRegion: region})
		for _, path := range []string{"/", "/index.html", "/some/spa/route"} {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
			body := rec.Body.String()
			if !strings.Contains(body, want) || strings.Contains(body, defaultRegionPlaceholder) {
				t.Errorf("region %q, %s: body %q lacks %s", region, path, body, want)
			}
		}
	}
}

// index.html must carry the placeholder, or the setting silently does nothing.
func TestIndexHTMLHasDefaultRegionMeta(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "public", "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `<meta name="corescope-default-region" content="`+defaultRegionPlaceholder+`">`) {
		t.Fatal("public/index.html lacks the corescope-default-region meta tag")
	}
}
