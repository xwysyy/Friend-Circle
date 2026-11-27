package scraper

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestLoadConfig(t *testing.T) {
	t.Run("defaults", func(t *testing.T) {
		cfg, err := loadTestConfig(t, "{}")
		if err != nil {
			t.Fatal(err)
		}
		if cfg.SourcesDir != "config" || cfg.ArticleCount != 20 || cfg.MaxWorkers != 12 || !cfg.SinceTime.IsZero() {
			t.Fatalf("unexpected defaults: %+v", cfg)
		}
	})

	t.Run("settings", func(t *testing.T) {
		cfg, err := loadTestConfig(t, `sources_dir: feeds
article_count: 3
max_workers: 2
since: "2026-09-24"
ignore_url: "https://example.test/ignore"
link_rewrites:
  - match:
      name: Example
    rules:
      - type: regex
        pattern: 'old-(\d+)'
        replace: 'new-${1}'
`)
		if err != nil {
			t.Fatal(err)
		}
		if cfg.SourcesDir != "feeds" || cfg.ArticleCount != 3 || cfg.MaxWorkers != 2 || cfg.IgnoreURL != "https://example.test/ignore" {
			t.Fatalf("unexpected settings: %+v", cfg)
		}
		if got := cfg.SinceTime.Format(time.RFC3339); got != "2026-09-24T00:00:00+08:00" {
			t.Errorf("since time = %s", got)
		}
		if len(cfg.LinkRewrites) != 1 || len(cfg.LinkRewrites[0].Rules) != 1 {
			t.Fatalf("expected one rewrite rule, got %+v", cfg.LinkRewrites)
		}
		rule := cfg.LinkRewrites[0].Rules[0]
		if rule.compiled == nil || !rule.compiled.MatchString("old-123") || rule.Count != 1 {
			t.Errorf("unexpected compiled regex: %+v", rule)
		}
	})

	t.Run("invalid since", func(t *testing.T) {
		_, err := loadTestConfig(t, "since: 2026-02-30")
		if err == nil || !strings.Contains(err.Error(), "parse since") {
			t.Fatalf("expected since parsing error, got %v", err)
		}
	})

	t.Run("invalid regex", func(t *testing.T) {
		_, err := loadTestConfig(t, `link_rewrites:
  - match:
      name: Example
    rules:
      - type: regex
        pattern: '['
        replace: x
`)
		if err == nil || !strings.Contains(err.Error(), "compile link_rewrites[0].rules[0] regex") {
			t.Fatalf("expected regex compilation error, got %v", err)
		}
	})
}

func TestDiscoverJSONSources(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"lang.json", "README.md", "friend.json", "ai.json"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(dir, "nested.json"), 0o700); err != nil {
		t.Fatal(err)
	}

	got, err := DiscoverJSONSources(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := []JSONSource{
		{Path: filepath.Join(dir, "ai.json"), Category: "ai"},
		{Path: filepath.Join(dir, "friend.json"), Category: "friend"},
		{Path: filepath.Join(dir, "lang.json"), Category: "lang"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("sources = %+v, want %+v", got, want)
	}
}

func TestLoadFriends(t *testing.T) {
	source := JSONSource{Path: filepath.Join(t.TempDir(), "ai.json"), Category: "ai"}
	if err := os.WriteFile(source.Path, []byte(`{"friends":[["Example","https://example.test","https://example.test/avatar.png","https://example.test/feed"]]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := LoadFriends(source)
	if err != nil {
		t.Fatal(err)
	}
	want := []Friend{
		{
			Name:     "Example",
			BlogURL:  "https://example.test",
			Avatar:   "https://example.test/avatar.png",
			FeedURL:  "https://example.test/feed",
			Category: "ai",
		},
	}
	if !slices.Equal(got, want) {
		t.Errorf("friends = %+v, want %+v", got, want)
	}

	if err := os.WriteFile(source.Path, []byte(`{"friends":[["Example","https://example.test",""]]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadFriends(source); err == nil || !strings.Contains(err.Error(), "must contain four strings") {
		t.Errorf("expected invalid tuple error, got %v", err)
	}
}

func TestFetchIgnoreIDs(t *testing.T) {
	tests := []struct {
		name      string
		body      string
		token     string
		want      []string
		wantError string
	}{
		{name: "export", body: `{"status":200,"data":["a"," b ","a",""]}`, token: "test-token", want: []string{"a", "b"}},
		{name: "object", body: `{"ids":["a"]}`, want: []string{"a"}},
		{name: "array", body: `["a"]`, want: []string{"a"}},
		{name: "empty", body: `{"status":200,"data":[]}`},
		{name: "invalid", body: `{}`, wantError: "expected an array of IDs"},
		{name: "export error", body: `{"status":401,"data":[]}`, wantError: "returned status 401"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet {
					t.Errorf("method = %s, want GET", r.Method)
				}
				wantAuth := ""
				if tc.token != "" {
					wantAuth = "Bearer " + tc.token
				}
				if auth := r.Header.Get("Authorization"); auth != wantAuth {
					t.Errorf("Authorization = %q, want %q", auth, wantAuth)
				}
				io.WriteString(w, tc.body)
			}))
			defer server.Close()

			got, err := FetchIgnoreIDs(context.Background(), server.URL, tc.token, server.Client())
			if tc.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantError) {
					t.Errorf("error = %v, want %q", err, tc.wantError)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != len(tc.want) {
				t.Errorf("IDs = %v, want %v", got, tc.want)
			}
			for _, id := range tc.want {
				if _, ok := got[id]; !ok {
					t.Errorf("missing ID %q in %v", id, got)
				}
			}
		})
	}
}

func loadTestConfig(t *testing.T, content string) (*Config, error) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "conf.yaml")
	if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return LoadConfig(file)
}
