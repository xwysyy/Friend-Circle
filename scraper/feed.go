package scraper

import (
	"bytes"
	"context"
	"crypto/sha1"
	"fmt"
	"log"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/mmcdole/gofeed"
)

var shanghai = func() *time.Location {
	location, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		return time.FixedZone("UTC+8", 8*60*60)
	}
	return location
}()

// MakeArticleID hashes the trimmed feed item link before any link rewrite.
func MakeArticleID(link, title, published, feedURL string) string {
	base := strings.TrimSpace(link)
	if base == "" {
		base = strings.TrimSpace(fmt.Sprintf("%s|%s|%s", feedURL, title, published))
	}
	return fmt.Sprintf("%x", sha1.Sum([]byte(base)))
}

func parseFeed(ctx context.Context, client *http.Client, friend Friend, since time.Time) ([]Article, error) {
	body, err := FetchWithRetry(ctx, client, friend.FeedURL, false)
	if err != nil {
		return nil, err
	}

	parser := gofeed.NewParser()
	feed, err := parser.Parse(bytes.NewReader(body))
	if err != nil {
		body, fetchErr := FetchWithRetry(ctx, client, friend.FeedURL, true)
		if fetchErr != nil {
			return nil, fmt.Errorf("parse feed: %v (alternate request: %w)", err, fetchErr)
		}
		feed, err = parser.Parse(bytes.NewReader(body))
		if err != nil {
			return nil, fmt.Errorf("parse feed: %w", err)
		}
	}

	type datedItem struct {
		item      *gofeed.Item
		published time.Time
	}
	items := make([]datedItem, 0, len(feed.Items))
	for _, item := range feed.Items {
		published := item.PublishedParsed
		if published == nil {
			published = item.UpdatedParsed
		}
		if published != nil && !published.Before(since) {
			items = append(items, datedItem{item: item, published: *published})
		}
	}
	sort.SliceStable(items, func(i, j int) bool {
		return items[i].published.After(items[j].published)
	})

	seen := make(map[string]struct{}, len(items))
	articles := make([]Article, 0, len(items))
	for _, entry := range items {
		link := strings.TrimSpace(entry.item.Link)
		created := entry.published.In(shanghai).Format("2006-01-02 15:04")
		// For linkless entries the fallback hash uses the original feed title.
		id := MakeArticleID(link, entry.item.Title, created, friend.FeedURL)
		if _, exists := seen[id]; exists {
			continue
		}
		seen[id] = struct{}{}
		articles = append(articles, Article{
			ID:       id,
			Title:    strings.Join(strings.Fields(entry.item.Title), " "),
			Created:  created,
			Link:     link,
			Author:   friend.Name,
			Avatar:   friend.Avatar,
			Category: friend.Category,
		})
	}
	return articles, nil
}

// Collect crawls every feed once and derives both datasets. An ignore export
// failure returns the all dataset and an error, with no personal dataset.
func Collect(
	ctx context.Context,
	client *http.Client,
	friends []Friend,
	cfg *Config,
	ignoreURL, token string,
) (all, personal *Result, ignoreErr error) {
	type ignoreResult struct {
		ids map[string]struct{}
		err error
	}
	var ignore ignoreResult
	var exported chan ignoreResult
	if ignoreURL != "" {
		exported = make(chan ignoreResult, 1)
		go func() {
			ids, err := FetchIgnoreIDs(ctx, ignoreURL, token, client)
			exported <- ignoreResult{ids: ids, err: err}
		}()
	}

	feeds := crawlFeeds(ctx, client, friends, cfg)
	if exported != nil {
		ignore = <-exported
	}
	all, personal = deriveResults(feeds, cfg, ignore.ids, time.Now())
	if ignore.err != nil {
		return all, nil, ignore.err
	}
	log.Printf("ignore list loaded ids=%d", len(ignore.ids))
	return all, personal, nil
}

func deriveResults(feeds []feedResult, cfg *Config, ignoreIDs map[string]struct{}, updated time.Time) (*Result, *Result) {
	all := &Result{ArticleData: []Article{}}
	personal := all
	if len(ignoreIDs) > 0 {
		personal = &Result{ArticleData: []Article{}}
	}

	stats := StatisticalData{
		FriendsNum:      len(feeds),
		LastUpdatedTime: updated.In(shanghai).Format("2006-01-02 15:04:05"),
	}
	for _, feed := range feeds {
		if feed.err != nil {
			stats.ErrorNum++
			continue
		}
		stats.ActiveNum++

		personalCount := 0
		for index, article := range feed.articles {
			addAll := index < cfg.ArticleCount
			needsPersonal := personal != all && personalCount < cfg.ArticleCount
			if !addAll && !needsPersonal {
				break
			}
			_, ignored := ignoreIDs[article.ID]
			addPersonal := needsPersonal && !ignored
			if addAll || addPersonal {
				rewriteArticleLink(&article, cfg.LinkRewrites, cfg.Verbose)
			}
			if addAll {
				all.ArticleData = append(all.ArticleData, article)
			}
			if addPersonal {
				personal.ArticleData = append(personal.ArticleData, article)
				personalCount++
			}
		}
	}

	all.StatisticalData = stats
	all.StatisticalData.ArticleNum = len(all.ArticleData)
	SortArticlesByTime(all)
	if personal != all {
		personal.StatisticalData = stats
		personal.StatisticalData.ArticleNum = len(personal.ArticleData)
		SortArticlesByTime(personal)
	}
	return all, personal
}

// SortArticlesByTime orders articles newest first, with ID as the tie-breaker.
func SortArticlesByTime(result *Result) {
	sort.SliceStable(result.ArticleData, func(i, j int) bool {
		a, b := result.ArticleData[i], result.ArticleData[j]
		if a.Created == b.Created {
			return a.ID < b.ID
		}
		return a.Created > b.Created
	})
}
