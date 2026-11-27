package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/xwysyy/Friend-Circle/scraper"
)

func TestImportResultPayload(t *testing.T) {
	result := &scraper.Result{
		StatisticalData: scraper.StatisticalData{
			FriendsNum:      2,
			ActiveNum:       1,
			ErrorNum:        1,
			ArticleNum:      1,
			LastUpdatedTime: "2026-11-27 17:29:13",
		},
		ArticleData: []scraper.Article{
			{
				ID:       "0123456789abcdef0123456789abcdef01234567",
				Title:    "Example article",
				Created:  "2026-11-27 08:10",
				Link:     "https://example.com/article",
				Author:   "Example",
				Avatar:   "https://example.com/avatar.png",
				Category: "ai",
			},
		},
	}
	var want any
	if err := json.Unmarshal([]byte(`{
		"mode": "all",
		"stats": {
			"friends_num": 2,
			"active_num": 1,
			"error_num": 1,
			"article_num": 1,
			"last_updated_time": "2026-11-27 17:29:13"
		},
		"articles": [{
			"id": "0123456789abcdef0123456789abcdef01234567",
			"title": "Example article",
			"created": "2026-11-27 08:10",
			"link": "https://example.com/article",
			"author": "Example",
			"avatar": "https://example.com/avatar.png",
			"category": "ai"
		}]
	}`), &want); err != nil {
		t.Fatal(err)
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Method != http.MethodPost {
			t.Errorf("method = %q, want POST", req.Method)
		}
		if got := req.Header.Get("Authorization"); got != "Bearer test-token" {
			t.Errorf("Authorization = %q, want Bearer test-token", got)
		}
		if got := req.Header.Get("Content-Type"); got != "application/json" {
			t.Errorf("Content-Type = %q, want application/json", got)
		}
		var got any
		if err := json.NewDecoder(req.Body).Decode(&got); err != nil {
			t.Errorf("decode payload: %v", err)
		} else if !reflect.DeepEqual(got, want) {
			t.Errorf("payload = %#v, want %#v", got, want)
		}
		fmt.Fprint(w, `{"status":200,"data":{"mode":"all","articleCount":1,"changed":false,"writeCount":0},"message":"OK"}`)
	}))
	defer server.Close()

	var logs bytes.Buffer
	previousOutput := log.Writer()
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(previousOutput) })

	if err := importResult(t.Context(), server.Client(), server.URL, "test-token", "all", result); err != nil {
		t.Fatal(err)
	}
	if want := "imported mode=all articles=1 changed=false write_count=0"; !strings.Contains(logs.String(), want) {
		t.Errorf("log = %q, want %q", logs.String(), want)
	}
}

func TestImportResultRetry(t *testing.T) {
	tests := []struct {
		name         string
		status       int
		wantAttempts int32
		wantError    string
	}{
		{name: "service unavailable", status: http.StatusServiceUnavailable, wantAttempts: 2},
		{name: "unauthorized", status: http.StatusUnauthorized, wantAttempts: 1, wantError: "HTTP 401"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var attempts atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				var payload struct {
					Mode     string            `json:"mode"`
					Articles []json.RawMessage `json:"articles"`
				}
				if err := json.NewDecoder(req.Body).Decode(&payload); err != nil {
					t.Errorf("decode payload: %v", err)
				} else if payload.Mode != "personal" || payload.Articles == nil || len(payload.Articles) != 0 {
					t.Errorf("payload = %+v, want personal mode and an empty articles array", payload)
				}
				if attempts.Add(1) == 1 {
					w.WriteHeader(tt.status)
					return
				}
				fmt.Fprint(w, `{"status":200,"data":{"mode":"personal","articleCount":0},"message":"OK"}`)
			}))
			defer server.Close()

			err := importResult(t.Context(), server.Client(), server.URL, "test-token", "personal", &scraper.Result{})
			if tt.wantError == "" {
				if err != nil {
					t.Fatal(err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tt.wantError) {
				t.Errorf("error = %v, want %q", err, tt.wantError)
			}
			if got := attempts.Load(); got != tt.wantAttempts {
				t.Errorf("attempts = %d, want %d", got, tt.wantAttempts)
			}
		})
	}
}
