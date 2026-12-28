package scraper

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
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
			ArticleCount: 20,
			MaxWorkers:   16,
		},
	}
	decoder := yaml.NewDecoder(file)
	decoder.KnownFields(true)
	if err := decoder.Decode(&input); err != nil && err != io.EOF {
		return nil, fmt.Errorf("decode config %q: %w", path, err)
	}

	cfg := &input.Config
	cfg.FriendsURL = strings.TrimSpace(cfg.FriendsURL)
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

const maxConfigBodyBytes = 4 * 1024 * 1024

func readSourceBytes(ctx context.Context, source, token, label string, client *http.Client) ([]byte, error) {
	if strings.HasPrefix(source, "https://") || strings.HasPrefix(source, "http://") {
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, source, nil)
		if err != nil {
			return nil, fmt.Errorf("invalid %s URL", label)
		}
		request.Header.Set("Accept", "application/json")
		request.Header.Set("User-Agent", "Friend-Circle/1.0")
		if token = strings.TrimSpace(token); token != "" {
			request.Header.Set("Authorization", "Bearer "+token)
		}

		data, status, err := FetchAPI(ctx, client, request, maxConfigBodyBytes)
		if err != nil {
			return nil, fmt.Errorf("fetch %s: %w", label, err)
		}
		if status < 200 || status >= 300 {
			return nil, fmt.Errorf("%s export returned HTTP %d", label, status)
		}
		return data, nil
	}

	data, err := os.ReadFile(source)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", label, err)
	}
	return data, nil
}

// FetchFriends loads the flat friend list from an HTTP endpoint or a local JSON file.
func FetchFriends(ctx context.Context, source, token string, client *http.Client) ([]Friend, error) {
	source = strings.TrimSpace(source)
	if source == "" {
		return nil, fmt.Errorf("friends source must not be empty")
	}

	body, err := readSourceBytes(ctx, source, token, "friends list", client)
	if err != nil {
		return nil, err
	}
	rawFriends, err := decodeFriendList(body)
	if err != nil {
		return nil, fmt.Errorf("decode friends list: %w", err)
	}

	friends := make([]Friend, 0, len(rawFriends))
	for i, item := range rawFriends {
		friend := Friend{
			Name:    strings.TrimSpace(item.Name),
			BlogURL: strings.TrimSpace(item.BlogURL),
			Avatar:  strings.TrimSpace(item.Avatar),
			FeedURL: strings.TrimSpace(item.FeedURL),
		}
		if friend.Name == "" || friend.FeedURL == "" {
			return nil, fmt.Errorf("friends list entry %d requires name and feed_url", i+1)
		}
		friends = append(friends, friend)
	}
	if len(friends) == 0 {
		return nil, fmt.Errorf("friends list is empty")
	}
	return friends, nil
}

func decodeFriendList(body []byte) ([]Friend, error) {
	var list []Friend
	if err := json.Unmarshal(body, &list); err == nil && list != nil {
		return list, nil
	}

	var envelope struct {
		Status  *int     `json:"status"`
		Data    []Friend `json:"data"`
		Friends []Friend `json:"friends"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		return nil, err
	}
	if envelope.Status != nil && *envelope.Status != http.StatusOK {
		return nil, fmt.Errorf("friends export returned status %d", *envelope.Status)
	}
	if envelope.Data != nil {
		return envelope.Data, nil
	}
	if envelope.Friends != nil {
		return envelope.Friends, nil
	}
	return nil, fmt.Errorf("expected an array of friends")
}

// FetchIgnoreIDs loads the ignore list from an HTTP endpoint or a local JSON file.
func FetchIgnoreIDs(ctx context.Context, source, token string, client *http.Client) (map[string]struct{}, error) {
	source = strings.TrimSpace(source)
	if source == "" {
		return nil, nil
	}

	body, err := readSourceBytes(ctx, source, token, "ignore list", client)
	if err != nil {
		return nil, err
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
