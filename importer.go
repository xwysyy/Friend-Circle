package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/xwysyy/Friend-Circle/scraper"
)

const importTimeout = 60 * time.Second

type importPayload struct {
	Mode     string                  `json:"mode"`
	Stats    scraper.StatisticalData `json:"stats"`
	Articles []scraper.Article       `json:"articles"`
}

func importResult(ctx context.Context, client *http.Client, importURL, token, mode string, result *scraper.Result) error {
	articles := result.ArticleData
	if articles == nil {
		articles = []scraper.Article{}
	}
	body, err := json.Marshal(importPayload{
		Mode:     mode,
		Stats:    result.StatisticalData,
		Articles: articles,
	})
	if err != nil {
		return fmt.Errorf("encode %s import: %w", mode, err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, importURL, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("invalid %s import URL", mode)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Friend-Circle-Importer/1.0")

	importClient := *client
	importClient.Timeout = importTimeout
	responseBody, status, err := scraper.FetchAPI(ctx, &importClient, req, 4096)
	if err != nil {
		return fmt.Errorf("import %s: %w", mode, err)
	}
	if status < 200 || status >= 300 {
		return fmt.Errorf("import %s: HTTP %d", mode, status)
	}

	var response struct {
		Status int `json:"status"`
		Data   struct {
			Changed    *bool `json:"changed"`
			WriteCount *int  `json:"writeCount"`
		} `json:"data"`
	}
	if err := json.Unmarshal(responseBody, &response); err != nil {
		return fmt.Errorf("decode %s import response: %w", mode, err)
	}
	if response.Status != http.StatusOK {
		return fmt.Errorf("import %s: API status %d", mode, response.Status)
	}

	summary := fmt.Sprintf("imported mode=%s articles=%d", mode, len(articles))
	if response.Data.Changed != nil {
		summary += fmt.Sprintf(" changed=%t", *response.Data.Changed)
	}
	if response.Data.WriteCount != nil {
		summary += fmt.Sprintf(" write_count=%d", *response.Data.WriteCount)
	}
	log.Print(summary)
	return nil
}
