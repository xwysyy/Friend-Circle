package scraper

import (
	"log"
	"net/url"
	"strings"
)

// rewriteArticleLink applies configured rules in order without changing the article ID.
func rewriteArticleLink(article *Article, rewrites []LinkRewrite, verbose bool) {
	originalLink := strings.TrimSpace(article.Link)
	if originalLink == "" {
		return
	}

	updatedLink := originalLink
	for _, group := range rewrites {
		if !matchesLinkRewrite(article.Author, updatedLink, group.Match) {
			continue
		}
		for _, rule := range group.Rules {
			switch rule.Type {
			case "prefix":
				if suffix, ok := strings.CutPrefix(updatedLink, rule.From); ok {
					updatedLink = rule.To + suffix
				}
			case "regex":
				updatedLink = rule.replaceRegex(updatedLink)
			}
		}
	}

	if updatedLink != originalLink {
		article.Link = updatedLink
		if verbose {
			log.Printf("link rewritten name=%q from=%q to=%q", article.Author, logURL(originalLink), logURL(updatedLink))
		}
	}
}

func matchesLinkRewrite(author, link string, match MatchRule) bool {
	if match.Name != "" && strings.TrimSpace(author) == match.Name {
		return true
	}
	if match.Host == "" {
		return false
	}
	parsed, err := url.Parse(link)
	return err == nil && strings.EqualFold(parsed.Hostname(), match.Host)
}

func (rule RewriteRule) replaceRegex(link string) string {
	matches := rule.compiled.FindAllStringSubmatchIndex(link, rule.Count)
	if len(matches) == 0 {
		return link
	}
	updated := make([]byte, 0, len(link))
	last := 0
	for _, match := range matches {
		updated = append(updated, link[last:match[0]]...)
		updated = rule.compiled.ExpandString(updated, rule.Replace, link, match)
		last = match[1]
	}
	return string(append(updated, link[last:]...))
}
