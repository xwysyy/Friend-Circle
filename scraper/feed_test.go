package scraper

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync/atomic"
	"testing"
	"time"
)

func TestMakeArticleID(t *testing.T) {
	const link = " \thttps://example.test/feed/raw\n"
	if got := MakeArticleID(link, "Changed title", "2026-11-27 08:10", "https://other.test/feed"); got != "5472a5921a51c08121d69d60b11fe33e5a928acd" {
		t.Errorf("link ID = %s", got)
	}
	if got := MakeArticleID(" \t", " Raw\nTitle ", "2026-09-24 09:00 ", " https://example.test/feed "); got != "92d765736f3cdd50bbe1dee618ac24e69e0c0aae" {
		t.Errorf("fallback ID = %s", got)
	}
}

func TestCollectDerivesBothDatasets(t *testing.T) {
	const rss = `<rss version="2.0"><channel><title>Example</title>
		<item><title>Backfill</title><link>https://example.test/feed/older</link><pubDate>Thu, 24 Sep 2026 01:00:00 GMT</pubDate></item>
		<item><title>Before cutoff</title><link>https://example.test/feed/early</link><pubDate>Wed, 23 Sep 2026 15:59:00 GMT</pubDate></item>
		<item><title>Undated</title><link>https://example.test/feed/undated</link></item>
		<item><title>Older duplicate</title><link>https://example.test/feed/raw</link><pubDate>Fri, 25 Sep 2026 08:12:00 GMT</pubDate></item>
		<item><title>Ignored</title><link>https://example.test/feed/ignored</link><pubDate>Sun, 27 Sep 2026 08:00:00 GMT</pubDate></item>
		<item><title><![CDATA[  Top   article
			with	gaps  ]]></title><link>  https://example.test/feed/raw  </link><pubDate>Sat, 26 Sep 2026 08:12:32 GMT</pubDate></item>
		<item><title>Later entry with same time</title><link>https://example.test/feed/raw</link><pubDate>Sat, 26 Sep 2026 08:12:32 GMT</pubDate></item>
	</channel></rss>`
	const atom = `<feed xmlns="http://www.w3.org/2005/Atom"><title>Other</title>
		<entry><id>other</id><title>At cutoff</title><link href="https://example.test/other"/><updated>2026-09-23T16:00:00Z</updated></entry>
	</feed>`

	cfg, err := loadTestConfig(t, `article_count: 2
max_workers: 2
since: "2026-09-24"
link_rewrites:
  - match:
      name: Example
    rules:
      - type: prefix
        from: https://example.test/feed/
        to: https://example.test/posts/
`)
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	ignoreStarted := make(chan struct{})
	feedStarted := make(chan struct{})
	var feedRequests, otherRequests, ignoreRequests, failedRequests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ignore":
			if ignoreRequests.Add(1) == 1 {
				close(ignoreStarted)
			}
			select {
			case <-feedStarted:
				fmt.Fprintf(w, `{"status":200,"data":[%q]}`, MakeArticleID("https://example.test/feed/ignored", "", "", ""))
			case <-r.Context().Done():
			}
		case "/feed":
			if feedRequests.Add(1) == 1 {
				close(feedStarted)
			}
			select {
			case <-ignoreStarted:
				io.WriteString(w, rss)
			case <-r.Context().Done():
			}
		case "/other":
			otherRequests.Add(1)
			io.WriteString(w, atom)
		case "/failed":
			failedRequests.Add(1)
			w.WriteHeader(http.StatusForbidden)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	friends := []Friend{
		{Name: "Example", FeedURL: server.URL + "/feed", Avatar: "https://example.test/avatar.png", Category: "ai"},
		{Name: "Other", FeedURL: server.URL + "/other", Category: "lang"},
		{Name: "Failed", FeedURL: server.URL + "/failed", Category: "friend"},
	}
	started := time.Now().Truncate(time.Second)
	all, personal, err := Collect(ctx, server.Client(), friends, cfg, server.URL+"/ignore", "")
	if err != nil {
		t.Fatal(err)
	}
	if feedRequests.Load() != 1 || otherRequests.Load() != 1 || ignoreRequests.Load() != 1 || failedRequests.Load() != 1 {
		t.Errorf("requests: feed=%d other=%d ignore=%d failed=%d", feedRequests.Load(), otherRequests.Load(), ignoreRequests.Load(), failedRequests.Load())
	}
	for _, result := range []*Result{all, personal} {
		stats := result.StatisticalData
		if stats.FriendsNum != 3 || stats.ActiveNum != 2 || stats.ErrorNum != 1 || stats.ArticleNum != 3 {
			t.Errorf("unexpected statistics: %+v", stats)
		}
		updated, err := time.ParseInLocation("2006-01-02 15:04:05", stats.LastUpdatedTime, time.FixedZone("UTC+8", 8*60*60))
		if err != nil || updated.Before(started) || updated.After(time.Now()) {
			t.Errorf("last_updated_time = %q, want a timestamp for this run in UTC+8", stats.LastUpdatedTime)
		}
	}
	if all.StatisticalData.LastUpdatedTime != personal.StatisticalData.LastUpdatedTime {
		t.Error("datasets have different crawl timestamps")
	}

	links := func(result *Result) []string {
		var links []string
		for _, article := range result.ArticleData {
			links = append(links, article.Link)
		}
		return links
	}
	wantAll := []string{"https://example.test/posts/ignored", "https://example.test/posts/raw", "https://example.test/other"}
	if got := links(all); !slices.Equal(got, wantAll) {
		t.Errorf("all links = %v, want %v", got, wantAll)
	}
	wantPersonal := []string{"https://example.test/posts/raw", "https://example.test/posts/older", "https://example.test/other"}
	if got := links(personal); !slices.Equal(got, wantPersonal) {
		t.Fatalf("personal links = %v, want %v", got, wantPersonal)
	}
	wantArticle := Article{
		ID:       "5472a5921a51c08121d69d60b11fe33e5a928acd",
		Title:    "Top article with gaps",
		Created:  "2026-09-26 16:12",
		Link:     "https://example.test/posts/raw",
		Author:   "Example",
		Avatar:   "https://example.test/avatar.png",
		Category: "ai",
	}
	if got := personal.ArticleData[0]; got != wantArticle {
		t.Errorf("first personal article = %+v, want %+v", got, wantArticle)
	}
	if got := personal.ArticleData[2]; got.Created != "2026-09-24 00:00" || got.Category != "lang" {
		t.Errorf("cutoff article = %+v", got)
	}
}

func TestParseFeedAlternateAccept(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if requests.Add(1) == 1 {
			if got := r.Header.Get("Accept"); got == "*/*" {
				t.Error("first request uses alternate Accept header")
			}
			io.WriteString(w, "not a feed")
			return
		}
		if got := r.Header.Get("Accept"); got != "*/*" {
			t.Errorf("alternate Accept = %q, want */*", got)
		}
		io.WriteString(w, `<rss version="2.0"><channel><title>Example</title></channel></rss>`)
	}))
	defer server.Close()

	articles, err := parseFeed(t.Context(), server.Client(), Friend{FeedURL: server.URL}, time.Time{})
	if err != nil || len(articles) != 0 || requests.Load() != 2 {
		t.Errorf("articles = %v, error = %v, requests = %d; want an empty feed and two requests", articles, err, requests.Load())
	}
}

func TestSortArticlesByTime(t *testing.T) {
	result := &Result{ArticleData: []Article{
		{ID: "c", Created: "2026-09-24 00:00"},
		{ID: "b", Created: "2026-09-25 18:13"},
		{ID: "0", Created: "2026-09-25 18:12"},
		{ID: "a", Created: "2026-09-25 18:13"},
	}}
	SortArticlesByTime(result)

	var ids []string
	for _, article := range result.ArticleData {
		ids = append(ids, article.ID)
	}
	if want := []string{"a", "b", "0", "c"}; !slices.Equal(ids, want) {
		t.Errorf("order = %v, want %v", ids, want)
	}
}
