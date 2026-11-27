package scraper

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// LoadConfig reads the crawl settings and compiles the configured rewrite rules.
func LoadConfig(path string) (*Config, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open config: %w", err)
	}
	defer file.Close()

	input := struct {
		Config `yaml:",inline"`
		Since  string `yaml:"since"`
	}{
		Config: Config{
			SourcesDir:   "config",
			ArticleCount: 20,
			MaxWorkers:   12,
		},
	}
	decoder := yaml.NewDecoder(file)
	decoder.KnownFields(true)
	if err := decoder.Decode(&input); err != nil && err != io.EOF {
		return nil, fmt.Errorf("decode config %q: %w", path, err)
	}

	cfg := &input.Config
	cfg.SourcesDir = strings.TrimSpace(cfg.SourcesDir)
	if cfg.SourcesDir == "" {
		return nil, fmt.Errorf("sources_dir must not be empty")
	}
	if cfg.ArticleCount < 1 || cfg.MaxWorkers < 1 {
		return nil, fmt.Errorf("article_count and max_workers must be positive")
	}
	cfg.IgnoreURL = strings.TrimSpace(cfg.IgnoreURL)
	if since := strings.TrimSpace(input.Since); since != "" {
		cfg.SinceTime, err = time.ParseInLocation("2006-01-02", since, shanghai)
		if err != nil {
			return nil, fmt.Errorf("parse since (expected YYYY-MM-DD): %w", err)
		}
	}

	for groupIndex := range cfg.LinkRewrites {
		group := &cfg.LinkRewrites[groupIndex]
		if group.Match.Name == "" && group.Match.Host == "" {
			return nil, fmt.Errorf("link_rewrites[%d].match requires name or host", groupIndex)
		}
		for ruleIndex := range group.Rules {
			rule := &group.Rules[ruleIndex]
			rule.Type = strings.ToLower(rule.Type)
			switch rule.Type {
			case "prefix":
				if rule.From == "" || rule.To == "" {
					return nil, fmt.Errorf("link_rewrites[%d].rules[%d] requires from and to", groupIndex, ruleIndex)
				}
			case "regex":
				if rule.Pattern == "" {
					return nil, fmt.Errorf("link_rewrites[%d].rules[%d] requires a pattern", groupIndex, ruleIndex)
				}
				rule.compiled, err = regexp.Compile(rule.Pattern)
				if err != nil {
					return nil, fmt.Errorf("compile link_rewrites[%d].rules[%d] regex: %w", groupIndex, ruleIndex, err)
				}
				if rule.Count <= 0 {
					rule.Count = 1
				}
			default:
				return nil, fmt.Errorf("link_rewrites[%d].rules[%d] has unknown type %q", groupIndex, ruleIndex, rule.Type)
			}
		}
	}

	return cfg, nil
}

// JSONSource associates a friend list with its filename-derived category.
type JSONSource struct {
	Path     string
	Category string
}

// DiscoverJSONSources returns the directory's JSON files in filename order.
func DiscoverJSONSources(dir string) ([]JSONSource, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("read sources directory: %w", err)
	}

	var sources []JSONSource
	for _, entry := range entries {
		if !entry.IsDir() && filepath.Ext(entry.Name()) == ".json" {
			sources = append(sources, JSONSource{
				Path:     filepath.Join(dir, entry.Name()),
				Category: strings.TrimSuffix(entry.Name(), ".json"),
			})
		}
	}
	if len(sources) == 0 {
		return nil, fmt.Errorf("no JSON sources in %q", dir)
	}
	return sources, nil
}

// LoadFriends maps the four-string JSON tuples to typed friends.
func LoadFriends(source JSONSource) ([]Friend, error) {
	data, err := os.ReadFile(source.Path)
	if err != nil {
		return nil, fmt.Errorf("read friend list: %w", err)
	}

	var list struct {
		Friends [][]*string `json:"friends"`
	}
	if err := json.Unmarshal(data, &list); err != nil {
		return nil, fmt.Errorf("decode friend list %q: %w", source.Path, err)
	}
	if list.Friends == nil {
		return nil, fmt.Errorf("friend list %q requires a friends array", source.Path)
	}

	friends := make([]Friend, 0, len(list.Friends))
	for i, entry := range list.Friends {
		if len(entry) != 4 || slices.Contains(entry, nil) {
			return nil, fmt.Errorf("friend list %q entry %d must contain four strings", source.Path, i+1)
		}
		friends = append(friends, Friend{
			Name:     *entry[0],
			BlogURL:  *entry[1],
			Avatar:   *entry[2],
			FeedURL:  strings.TrimSpace(*entry[3]),
			Category: source.Category,
		})
	}
	return friends, nil
}

const maxIgnoreBodyBytes = 4 * 1024 * 1024

// FetchIgnoreIDs loads the ignore list from an HTTP endpoint or a local JSON file.
func FetchIgnoreIDs(ctx context.Context, source, token string, client *http.Client) (map[string]struct{}, error) {
	source = strings.TrimSpace(source)
	if source == "" {
		return nil, nil
	}

	var body []byte
	if strings.HasPrefix(source, "https://") || strings.HasPrefix(source, "http://") {
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, source, nil)
		if err != nil {
			return nil, fmt.Errorf("invalid ignore URL")
		}
		request.Header.Set("Accept", "application/json")
		request.Header.Set("User-Agent", "Friend-Circle/1.0")
		if token = strings.TrimSpace(token); token != "" {
			request.Header.Set("Authorization", "Bearer "+token)
		}

		data, status, err := FetchAPI(ctx, client, request, maxIgnoreBodyBytes)
		if err != nil {
			return nil, fmt.Errorf("fetch ignore list: %w", err)
		}
		if status < 200 || status >= 300 {
			return nil, fmt.Errorf("ignore export returned HTTP %d", status)
		}
		body = data
	} else {
		data, err := os.ReadFile(source)
		if err != nil {
			return nil, fmt.Errorf("read ignore list: %w", err)
		}
		body = data
	}

	list, err := decodeIgnoreList(body)
	if err != nil {
		return nil, fmt.Errorf("decode ignore list: %w", err)
	}
	ids := make(map[string]struct{}, len(list))
	for _, id := range list {
		if id = strings.TrimSpace(id); id != "" {
			ids[id] = struct{}{}
		}
	}
	return ids, nil
}

func decodeIgnoreList(body []byte) ([]string, error) {
	var list []string
	if err := json.Unmarshal(body, &list); err == nil && list != nil {
		return list, nil
	}

	var envelope struct {
		Status *int     `json:"status"`
		Data   []string `json:"data"`
		IDs    []string `json:"ids"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		return nil, err
	}
	if envelope.Status != nil && *envelope.Status != http.StatusOK {
		return nil, fmt.Errorf("ignore export returned status %d", *envelope.Status)
	}
	if envelope.Data != nil {
		return envelope.Data, nil
	}
	if envelope.IDs != nil {
		return envelope.IDs, nil
	}
	return nil, fmt.Errorf("expected an array of IDs")
}
