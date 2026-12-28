package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/xwysyy/Friend-Circle/scraper"
)

func main() {
	configPath := flag.String("config", "config/conf.yaml", "path to the crawler configuration")
	friendsPath := flag.String("friends", "", "override friends export URL or local JSON file")
	dryRun := flag.Bool("dry-run", false, "crawl and summarize without importing")
	verbose := flag.Bool("verbose", false, "log feed details and link rewrites")
	flag.Parse()

	log.SetOutput(os.Stdout)
	log.SetFlags(log.LstdFlags)
	if err := run(context.Background(), *configPath, *friendsPath, *dryRun, *verbose); err != nil {
		log.Fatalf("run failed error=%q", err.Error())
	}
}

func run(ctx context.Context, configPath, friendsFlag string, dryRun, verbose bool) error {
	started := time.Now()
	cfg, err := scraper.LoadConfig(configPath)
	if err != nil {
		return err
	}
	cfg.Verbose = verbose

	importURL := strings.TrimSpace(os.Getenv("FRIEND_CIRCLE_IMPORT_URL"))
	token := strings.TrimSpace(os.Getenv("FRIEND_CIRCLE_IMPORT_TOKEN"))
	if !dryRun && (importURL == "") != (token == "") {
		return fmt.Errorf("set FRIEND_CIRCLE_IMPORT_URL and FRIEND_CIRCLE_IMPORT_TOKEN together")
	}
	friendsURL := strings.TrimSpace(friendsFlag)
	if friendsURL == "" {
		friendsURL = strings.TrimSpace(os.Getenv("FRIEND_CIRCLE_FRIENDS_URL"))
	}
	if friendsURL == "" {
		friendsURL = cfg.FriendsURL
	}
	ignoreURL := strings.TrimSpace(os.Getenv("FRIEND_CIRCLE_IGNORE_URL"))
	if ignoreURL == "" {
		ignoreURL = cfg.IgnoreURL
	}

	client := scraper.NewHTTPClient()
	defer client.CloseIdleConnections()

	friends, err := scraper.FetchFriends(ctx, friendsURL, token, client)
	if err != nil {
		return err
	}
	log.Printf("friends loaded friends=%d", len(friends))

	all, personal, ignoreErr := scraper.Collect(ctx, client, friends, cfg, ignoreURL, token)
	personalCount := "unavailable"
	if ignoreErr != nil {
		log.Printf("ignore list failed error=%q", ignoreErr.Error())
	} else {
		personalCount = fmt.Sprint(personal.StatisticalData.ArticleNum)
	}
	log.Printf("crawl complete active=%d errors=%d all=%d personal=%s elapsed=%s",
		all.StatisticalData.ActiveNum, all.StatisticalData.ErrorNum, all.StatisticalData.ArticleNum,
		personalCount, time.Since(started).Round(time.Millisecond))

	if all.StatisticalData.ActiveNum == 0 {
		return fmt.Errorf("no feeds succeeded")
	}
	if dryRun {
		log.Print("import skipped reason=dry-run")
		return nil
	}
	if importURL == "" {
		log.Print("import skipped reason=unconfigured")
		return nil
	}

	if ignoreErr != nil {
		if err := importResult(ctx, client, importURL, token, "all", all); err != nil {
			return err
		}
		return fmt.Errorf("personal import skipped because the ignore export failed")
	}

	var (
		allErr, personalErr error
		wg                  sync.WaitGroup
	)
	wg.Add(2)
	go func() {
		defer wg.Done()
		allErr = importResult(ctx, client, importURL, token, "all", all)
	}()
	go func() {
		defer wg.Done()
		personalErr = importResult(ctx, client, importURL, token, "personal", personal)
	}()
	wg.Wait()
	return errors.Join(allErr, personalErr)
}
