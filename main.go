package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/xwysyy/Friend-Circle/scraper"
)

func main() {
	configPath := flag.String("config", "config/conf.yaml", "path to the crawler configuration")
	dryRun := flag.Bool("dry-run", false, "crawl and summarize without importing")
	verbose := flag.Bool("verbose", false, "log feed details and link rewrites")
	flag.Parse()

	log.SetOutput(os.Stdout)
	log.SetFlags(log.LstdFlags)
	if err := run(context.Background(), *configPath, *dryRun, *verbose); err != nil {
		log.Fatalf("run failed error=%q", err.Error())
	}
}

func run(ctx context.Context, configPath string, dryRun, verbose bool) error {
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
	ignoreURL := strings.TrimSpace(os.Getenv("FRIEND_CIRCLE_IGNORE_URL"))
	if ignoreURL == "" {
		ignoreURL = cfg.IgnoreURL
	}

	sources, err := scraper.DiscoverJSONSources(cfg.SourcesDir)
	if err != nil {
		return err
	}
	var friends []scraper.Friend
	for _, source := range sources {
		entries, err := scraper.LoadFriends(source)
		if err != nil {
			return err
		}
		friends = append(friends, entries...)
	}
	log.Printf("sources loaded sources=%d friends=%d", len(sources), len(friends))

	client := scraper.NewHTTPClient()
	defer client.CloseIdleConnections()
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

	if err := importResult(ctx, client, importURL, token, "all", all); err != nil {
		return err
	}
	if ignoreErr != nil {
		return fmt.Errorf("personal import skipped because the ignore export failed")
	}
	return importResult(ctx, client, importURL, token, "personal", personal)
}
