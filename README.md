# Friend Circle

[![CI](https://github.com/xwysyy/Friend-Circle/actions/workflows/friend_circle.yml/badge.svg)](https://github.com/xwysyy/Friend-Circle/actions/workflows/friend_circle.yml)
![Go 1.24+](https://img.shields.io/badge/Go-1.24%2B-00ADD8)
[![MIT License](https://img.shields.io/badge/license-MIT-blue)](LICENSE)

Friend Circle collects RSS and Atom articles from a categorized list of blogs. A single crawl builds two datasets. `all` includes the newest articles from each feed, and `personal` skips ignored articles and fills their places with older eligible articles from the same feed.

## Quick start

Use Go 1.24.7 or later and run these commands from the repository root.

```sh
go run . -dry-run
go run .
```

The dry run crawls feeds, loads the ignore list, and prints a summary without sending imports. A regular run sends both datasets when the import URL and token are configured. Logs go to standard output.

| Flag | Purpose |
| --- | --- |
| `-config` | Read a different YAML file. Defaults to `config/conf.yaml`. |
| `-dry-run` | Crawl and summarize without sending imports. |
| `-verbose` | Include per-feed details and link rewrites. |

## Configuration

Edit [`config/conf.yaml`](config/conf.yaml) to control the crawl.

| Key | Purpose |
| --- | --- |
| `sources_dir` | Directory containing the friend lists, relative to the working directory. Defaults to `config`. |
| `article_count` | Maximum articles per feed in each dataset. Defaults to 20. |
| `max_workers` | Maximum number of feeds processed concurrently. Defaults to 12. |
| `since` | Optional inclusive date cutoff at midnight in Asia/Shanghai, in `YYYY-MM-DD` format. |
| `ignore_url` | Optional ignore export URL or local JSON file for the `personal` dataset. |
| `link_rewrites` | Optional groups that match a friend by `name` or a link by `host`. A `prefix` rule uses `from` and `to`. A `regex` rule uses `pattern`, `replace`, and an optional `count` to limit replacements (default 1). |

Each `*.json` file in `sources_dir` defines a category named after the file without its extension, such as `ai`, `friend`, or `lang`. Each entry contains `[name, blog_url, avatar, feed_url]`.

```json
{
  "friends": [
    ["Example Blog", "https://example.com", "https://example.com/avatar.png", "https://example.com/feed.xml"]
  ]
}
```

## Remote sync

| Environment variable | Purpose |
| --- | --- |
| `FRIEND_CIRCLE_IMPORT_URL` | Endpoint for JSON imports. Set it together with the import token. |
| `FRIEND_CIRCLE_IMPORT_TOKEN` | Bearer token for imports and the ignore export. |
| `FRIEND_CIRCLE_IGNORE_URL` | Overrides the configured `ignore_url`. |

Friend Circle sends a POST with `Content-Type: application/json` and `Authorization: Bearer <token>` for each mode. Both modes use the same payload shape.

```json
{
  "mode": "all",
  "stats": {
    "friends_num": 1,
    "active_num": 1,
    "error_num": 0,
    "article_num": 1,
    "last_updated_time": "2026-11-27 17:29:13"
  },
  "articles": [
    {
      "id": "833d03178109cdfcbcf8d6415751cc78bfe04c52",
      "title": "An example post",
      "created": "2026-11-27 08:10",
      "link": "https://example.com/post",
      "author": "Example Blog",
      "avatar": "https://example.com/avatar.png",
      "category": "friend"
    }
  ]
}
```

Article timestamps use the published time or, when it is unavailable, the updated time. Undated articles are skipped. Timestamps use Asia/Shanghai. Article IDs are derived from feed links before link rewrites. A successful import returns JSON with `status: 200`. If present, `data.changed` and `data.writeCount` appear in the import log.

Friend Circle fetches the ignore export with GET and sends the Bearer token if configured. It reads `{"status":200,"data":["id"]}`, `{"ids":["id"]}`, or a plain array of IDs. An empty ignore list produces identical datasets. If the configured export fails, the crawl reports `personal` as unavailable. A run configured for imports can still send `all` and exits with an error.

## GitHub Actions

The [workflow](.github/workflows/friend_circle.yml) runs daily at 01:00 UTC (09:00 Asia/Shanghai), on manual dispatch, and on pushes to `master` that include a change outside Markdown. It runs tests before crawling and reads the remote sync variables from repository secrets.

## Development

```sh
go test ./...
go build .
```

## License and acknowledgements

Friend Circle is distributed under the [MIT License](LICENSE). Thanks to Qinyang Liu for the original MIT-licensed [Friend-Circle-Lite](https://github.com/willow-god/Friend-Circle-Lite).
