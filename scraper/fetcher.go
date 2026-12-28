package scraper

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	requestTimeout = 20 * time.Second
	feedTimeout    = 45 * time.Second
	maxFeedBytes   = 8 * 1024 * 1024
	feedAccept     = "application/atom+xml,application/rss+xml,application/xml;q=0.9,text/xml;q=0.8,*/*;q=0.7"
	feedUserAgent  = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Safari/537.36"
)

// NewHTTPClient reuses connections across feeds and API requests.
func NewHTTPClient() *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	transport.MaxIdleConnsPerHost = 16
	transport.MaxConnsPerHost = 16

	return &http.Client{Transport: transport, Timeout: requestTimeout}
}

// FetchWithRetry downloads a feed. The alternate Accept header is used for a
// single request after a successful download fails to parse.
func FetchWithRetry(ctx context.Context, client *http.Client, feedURL string, alternateAccept bool) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, feedURL, nil)
	if err != nil {
		return nil, fmt.Errorf("invalid feed URL")
	}
	req.Header.Set("User-Agent", feedUserAgent)
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")
	req.Header.Set("Accept", feedAccept)
	retries := 3
	if alternateAccept {
		req.Header.Set("Accept", "*/*")
		retries = 0
	}

	body, status, err := fetchWithRetry(ctx, client, req, maxFeedBytes, retries, retryFeedStatus)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, fmt.Errorf("HTTP %d", status)
	}
	return body, nil
}

// FetchAPI sends an API request with up to two retries. It returns a body only
// for a 2xx status. Retried requests with bodies must provide Request.GetBody.
func FetchAPI(ctx context.Context, client *http.Client, req *http.Request, maxBodyBytes int64) ([]byte, int, error) {
	return fetchWithRetry(ctx, client, req, maxBodyBytes, 2, func(status int) bool {
		return status == http.StatusTooManyRequests || (status >= 500 && status <= 599)
	})
}

func retryFeedStatus(status int) bool {
	switch status {
	case http.StatusRequestTimeout, http.StatusTooEarly, http.StatusTooManyRequests,
		http.StatusInternalServerError, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	default:
		return false
	}
}

func fetchWithRetry(
	ctx context.Context,
	client *http.Client,
	request *http.Request,
	maxBodyBytes int64,
	retries int,
	retryStatus func(int) bool,
) ([]byte, int, error) {
	for attempt := 0; ; attempt++ {
		req := request.Clone(ctx)
		if attempt > 0 && request.Body != nil && request.Body != http.NoBody {
			if request.GetBody == nil {
				return nil, 0, fmt.Errorf("request body cannot be replayed")
			}
			body, err := request.GetBody()
			if err != nil {
				return nil, 0, fmt.Errorf("reopen request body: %w", err)
			}
			req.Body = body
		}

		body, status, retryAfter, err := fetchOnce(client, req, maxBodyBytes)
		if ctx.Err() != nil {
			return nil, status, ctx.Err()
		}
		retry := retryStatus(status)
		if err != nil {
			retry = isTransientNetworkError(err)
		}
		if !retry || attempt >= retries {
			return body, status, err
		}

		timer := time.NewTimer(retryDelay(status, retryAfter, attempt))
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, status, ctx.Err()
		case <-timer.C:
		}
	}
}

func fetchOnce(client *http.Client, req *http.Request, maxBodyBytes int64) ([]byte, int, string, error) {
	resp, err := client.Do(req)
	if err != nil {
		// The request URL can contain credentials. Keep the underlying cause.
		var requestErr *url.Error
		if errors.As(err, &requestErr) {
			err = requestErr.Err
		}
		return nil, 0, "", fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()

	status := resp.StatusCode
	if status < 200 || status >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil, status, resp.Header.Get("Retry-After"), nil
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes+1))
	if err != nil {
		return nil, status, "", fmt.Errorf("read response: %w", err)
	}
	if int64(len(body)) > maxBodyBytes {
		return nil, status, "", fmt.Errorf("response exceeds %d bytes", maxBodyBytes)
	}
	return body, status, "", nil
}

func isTransientNetworkError(err error) bool {
	var networkErr net.Error
	return (errors.As(err, &networkErr) && (networkErr.Timeout() || networkErr.Temporary())) ||
		errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) ||
		errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, syscall.EPIPE)
}

func retryDelay(status int, retryAfter string, attempt int) time.Duration {
	if status == http.StatusTooManyRequests || status == http.StatusServiceUnavailable {
		if seconds, err := strconv.ParseUint(strings.TrimSpace(retryAfter), 10, 64); err == nil {
			return time.Duration(min(seconds, 5)) * time.Second
		}
	}
	return (600 * time.Millisecond) << attempt
}

type feedResult struct {
	articles []Article
	err      error
}

func crawlFeeds(ctx context.Context, client *http.Client, friends []Friend, cfg *Config) []feedResult {
	results := make([]feedResult, len(friends))
	jobs := make(chan int)
	var workers sync.WaitGroup

	for range min(len(friends), cfg.MaxWorkers) {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for index := range jobs {
				friend := friends[index]
				feedCtx, cancel := context.WithTimeout(ctx, feedTimeout)
				articles, err := parseFeed(feedCtx, client, friend, cfg.SinceTime)
				cancel()

				results[index] = feedResult{articles: articles, err: err}
				if err != nil {
					log.Printf("feed failed name=%q url=%q error=%q", friend.Name, logURL(friend.FeedURL), err.Error())
				} else if cfg.Verbose {
					log.Printf("feed processed name=%q url=%q articles=%d", friend.Name, logURL(friend.FeedURL), len(articles))
				}
			}
		}()
	}
	for index := range friends {
		jobs <- index
	}
	close(jobs)
	workers.Wait()
	return results
}

func logURL(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return ""
	}
	u.User = nil
	u.RawQuery = ""
	u.ForceQuery = false
	u.Fragment = ""
	u.RawFragment = ""
	return u.String()
}
