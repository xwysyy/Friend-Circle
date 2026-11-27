package scraper

import "testing"

func TestRewriteArticleLink(t *testing.T) {
	cfg, err := loadTestConfig(t, `link_rewrites:
  - match:
      name: Prefix
    rules:
      - type: prefix
        from: https://example.test/api/rss
        to: https://example.test/blog
  - match:
      name: Regex
    rules:
      - type: regex
        pattern: '(\d+)'
        replace: 'v${1}'
        count: 2
  - match:
      name: Chain
    rules:
      - type: prefix
        from: https://example.test/feed
        to: https://staging.test/posts
  - match:
      host: staging.test
    rules:
      - type: prefix
        from: https://staging.test/posts
        to: https://example.test/posts
  - match:
      name: Chain
    rules:
      - type: prefix
        from: https://example.test/feed
        to: https://unused.test/
`)
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name string
		link string
		want string
	}{
		{name: "Prefix", link: "https://example.test/api/rss/123", want: "https://example.test/blog/123"},
		{name: "Regex", link: "https://example.test/1/2/3", want: "https://example.test/v1/v2/3"},
		{name: "Chain", link: "https://example.test/feed/123", want: "https://example.test/posts/123"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			article := Article{ID: "stable-id", Author: tc.name, Link: tc.link}
			rewriteArticleLink(&article, cfg.LinkRewrites, false)
			if article.Link != tc.want {
				t.Errorf("link = %q, want %q", article.Link, tc.want)
			}
			if article.ID != "stable-id" {
				t.Errorf("article ID changed to %q", article.ID)
			}
		})
	}
}
