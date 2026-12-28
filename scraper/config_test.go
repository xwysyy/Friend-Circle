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
		if cfg.FriendsURL != "" || cfg.ArticleCount != 20 || cfg.MaxWorkers != 16 || !cfg.SinceTime.IsZero() {
			t.Fatalf("unexpected defaults: %+v", cfg)
		}
	})

	t.Run("settings", func(t *testing.T) {
		cfg, err := loadTestConfig(t, `friends_url: "https://example.test/friends"
article_count: 3
max_workers: 2
since: "2026-12-28"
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
		if cfg.FriendsURL != "https://example.test/friends" || cfg.ArticleCount != 3 || cfg.MaxWorkers != 2 || cfg.IgnoreURL != "https://example.test/ignore" {
			t.Fatalf("unexpected settings: %+v", cfg)
		}
		if got := cfg.SinceTime.Format(time.RFC3339); got != "2026-12-28T00:00:00+08:00" {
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

func TestFetchFriends(t *testing.T) {
	want := []Friend{
		{
			Name:    "Example",
			BlogURL: "https://example.test",
			Avatar:  "https://example.test/avatar.png",
			FeedURL: "https://example.test/feed",
		},
	}

	tests := []struct {
		name      string
		body      string
		token     string
		want      []Friend
		wantError string
	}{
		{
			name:  "export envelope",
			body:  `{"status":200,"data":[{"name":" Example ","blog_url":"https://example.test","avatar":"https://example.test/avatar.png","feed_url":" https://example.test/feed "}]}`,
			token: "test-token",
			want:  want,
		},
		{
			name: "friends object",
			body: `{"friends":[{"name":"Example","blog_url":"https://example.test","avatar":"https://example.test/avatar.png","feed_url":"https://example.test/feed"}]}`,
			want: want,
		},
		{
			name: "plain array",
			body: `[{"name":"Example","blog_url":"https://example.test","avatar":"https://example.test/avatar.png","feed_url":"https://example.test/feed"}]`,
			want: want,
		},
		{name: "empty list", body: `{"status":200,"data":[]}`, wantError: "friends list is empty"},
		{name: "missing feed_url", body: `[{"name":"Example"}]`, wantError: "requires name and feed_url"},
		{name: "export error", body: `{"status":401,"data":[]}`, wantError: "returned status 401"},
		{name: "invalid", body: `{}`, wantError: "expected an array of friends"},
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

			got, err := FetchFriends(context.Background(), server.URL, tc.token, server.Client())
			if tc.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantError) {
					t.Errorf("error = %v, want %q", err, tc.wantError)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("friends = %+v, want %+v", got, tc.want)
			}
		})
	}

	t.Run("local file", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "friends.json")
		if err := os.WriteFile(path, []byte(`[{"name":"Example","blog_url":"https://example.test","avatar":"https://example.test/avatar.png","feed_url":"https://example.test/feed"}]`), 0o600); err != nil {
			t.Fatal(err)
		}
		got, err := FetchFriends(context.Background(), path, "", http.DefaultClient)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(got, want) {
			t.Errorf("friends = %+v, want %+v", got, want)
		}
	})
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
