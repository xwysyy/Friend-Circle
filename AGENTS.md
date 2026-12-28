# Repository Guidelines

## Structure

- `main.go` loads configuration, fetches the friend list, runs the crawl, and coordinates imports.
- `importer.go` posts datasets to the remote import API.
- `scraper/` loads the friend list and ignore IDs, fetches and parses feeds, rewrites links, and derives the datasets.
- `config/conf.yaml` controls the crawl, including `friends_url`, `ignore_url`, `since`, and `link_rewrites`.
- `.github/workflows/friend_circle.yml` tests on push and runs manual syncs via `workflow_dispatch`.

## Development

- Run `go test ./...` and `go build .` for Go changes.
- Run `go run . -dry-run` (or `-friends path/to/friends.json`) to check live feeds without sending imports. Use `-config` to select a YAML file and `-verbose` for feed and rewrite details.
- Format Go changes with `gofmt`. Use `httptest` for HTTP tests and write runtime logs to standard output.

## Data contracts

- `MakeArticleID` hashes the trimmed feed item link before any rewrite. For an empty link, it hashes the trimmed `feed_url|title|published` string. Preserve these inputs so stored ignore IDs continue to match.
- Both datasets come from the same crawl. The `personal` limit applies after ignore filtering so older eligible articles can fill the feed's quota.
- Preserve the import payload keys `mode`, `stats`, and `articles`, plus their documented nested fields. Format article timestamps as `YYYY-MM-DD HH:MM` and the crawl timestamp as `YYYY-MM-DD HH:MM:SS`, in Asia/Shanghai.
- Read remote endpoints and credentials from `FRIEND_CIRCLE_IMPORT_URL`, `FRIEND_CIRCLE_IMPORT_TOKEN`, `FRIEND_CIRCLE_FRIENDS_URL`, and `FRIEND_CIRCLE_IGNORE_URL`. The friends and ignore URLs fall back to `friends_url` and `ignore_url` in YAML. Keep credentials out of source files.
