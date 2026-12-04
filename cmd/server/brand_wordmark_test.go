package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBrandWordmark(t *testing.T) {
	cases := []struct {
		in   interface{}
		want string
	}{
		{nil, "CORE"},
		{"", "CORE"},
		{"  ", "CORE"},
		{"SAC", "SAC"},
		{" sac ", "SAC"},
		{"BAY9", "BAY9"},
		{"TOOLONG", "CORE"},
		{"S&C", "CORE"},
		{`<x>`, "CORE"},
		{42, "CORE"},
	}
	for _, c := range cases {
		cfg := &Config{Branding: map[string]interface{}{}}
		if c.in != nil {
			cfg.Branding["wordmark"] = c.in
		}
		if got := cfg.BrandWordmark(); got != c.want {
			t.Errorf("BrandWordmark(%v) = %q, want %q", c.in, got, c.want)
		}
	}
	if got := (*Config)(nil).BrandWordmark(); got != "CORE" {
		t.Errorf("nil config: got %q", got)
	}
	if got := (&Config{}).BrandWordmark(); got != "CORE" {
		t.Errorf("no branding: got %q", got)
	}
}

func TestSpaHandlerFillsWordmark(t *testing.T) {
	dir := t.TempDir()
	page := `<html><body><text>` + wordmarkPlaceholder + `</text>SCOPE</body></html>`
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte(page), 0o644); err != nil {
		t.Fatal(err)
	}
	for wm, want := range map[string]string{"SAC": "<text>SAC</text>", "": "<text>CORE</text>"} {
		h := spaHandler(dir, http.FileServer(http.Dir(dir)), "", pageVars{Wordmark: wm})
		for _, path := range []string{"/", "/index.html", "/some/spa/route"} {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
			body := rec.Body.String()
			if !strings.Contains(body, want) || strings.Contains(body, wordmarkPlaceholder) {
				t.Errorf("wordmark %q, %s: body %q lacks %s", wm, path, body, want)
			}
		}
	}
}

// index.html must carry the placeholder, or the setting silently does nothing.
func TestIndexHTMLHasWordmarkPlaceholder(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "public", "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `>`+wordmarkPlaceholder+`</text>`) {
		t.Fatal("public/index.html nav logo lacks the wordmark placeholder")
	}
}
