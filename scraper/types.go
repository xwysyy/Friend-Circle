package scraper

import (
	"regexp"
	"time"
)

// Article is an item in the import payload.
type Article struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Created string `json:"created"`
	Link    string `json:"link"`
	Author  string `json:"author"`
	Avatar  string `json:"avatar"`
}

// StatisticalData summarizes a dataset and its source feeds.
type StatisticalData struct {
	FriendsNum      int    `json:"friends_num"`
	ActiveNum       int    `json:"active_num"`
	ErrorNum        int    `json:"error_num"`
	ArticleNum      int    `json:"article_num"`
	LastUpdatedTime string `json:"last_updated_time"`
}

// Result holds one dataset for import.
type Result struct {
	StatisticalData StatisticalData
	ArticleData     []Article
}

// Friend describes a feed and the metadata attached to its articles.
type Friend struct {
	Name    string `json:"name"`
	BlogURL string `json:"blog_url"`
	Avatar  string `json:"avatar"`
	FeedURL string `json:"feed_url"`
}

// Config is the crawler's flat YAML configuration.
type Config struct {
	FriendsURL   string        `yaml:"friends_url"`
	ArticleCount int           `yaml:"article_count"`
	MaxWorkers   int           `yaml:"max_workers"`
	IgnoreURL    string        `yaml:"ignore_url"`
	LinkRewrites []LinkRewrite `yaml:"link_rewrites"`
	SinceTime    time.Time     `yaml:"-"`
	Verbose      bool          `yaml:"-"`
}

// LinkRewrite applies rules in order to articles matching Name or Host.
type LinkRewrite struct {
	Match MatchRule     `yaml:"match"`
	Rules []RewriteRule `yaml:"rules"`
}

type MatchRule struct {
	Name string `yaml:"name"`
	Host string `yaml:"host"`
}

type RewriteRule struct {
	Type    string `yaml:"type"`
	From    string `yaml:"from"`
	To      string `yaml:"to"`
	Pattern string `yaml:"pattern"`
	Replace string `yaml:"replace"`
	Count   int    `yaml:"count"`

	compiled *regexp.Regexp
}
