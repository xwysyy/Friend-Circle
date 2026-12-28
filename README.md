# Friend Circle

[![CI](https://github.com/xwysyy/Friend-Circle/actions/workflows/friend_circle.yml/badge.svg)](https://github.com/xwysyy/Friend-Circle/actions/workflows/friend_circle.yml)
![Go 1.24+](https://img.shields.io/badge/Go-1.24%2B-00ADD8)
[![MIT License](https://img.shields.io/badge/license-MIT-blue)](LICENSE)

Friend Circle collects RSS and Atom articles from a flat list of blogs fetched from a remote export endpoint or local JSON file. A single crawl builds two datasets. `all` includes the newest articles from each feed, and `personal` skips ignored articles and fills their places with older eligible articles from the same feed.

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
| `-friends` | Override the friends export URL or point to a local JSON file. |
| `-dry-run` | Crawl and summarize without sending imports. |
| `-verbose` | Include per-feed details and link rewrites. |

## Configuration

Edit [`config/conf.yaml`](config/conf.yaml) to control the crawl.

| Key | Purpose |
| --- | --- |
| `friends_url` | Remote friends export URL or local JSON file. |
| `article_count` | Maximum articles per feed in each dataset. Defaults to 20. |
| `max_workers` | Maximum number of feeds processed concurrently. Defaults to 16. |
| `since` | Optional inclusive date cutoff at midnight in Asia/Shanghai, in `YYYY-MM-DD` format. |
| `ignore_url` | Optional ignore export URL or local JSON file for the `personal` dataset. |
| `link_rewrites` | Optional groups that match a friend by `name` or a link by `host`. A `prefix` rule uses `from` and `to`. A `regex` rule uses `pattern`, `replace`, and an optional `count` to limit replacements (default 1). |

Friends JSON accepts `{"status":200,"data":[...]}`, `{"friends":[...]}`, or a plain JSON array of objects:

```json
[
  {
    "name": "Example Blog",
    "blog_url": "https://example.com",
    "avatar": "https://example.com/avatar.png",
    "feed_url": "https://example.com/feed.xml"
  }
]
```

## Remote sync

| Environment variable | Purpose |
| --- | --- |
| `FRIEND_CIRCLE_IMPORT_URL` | Endpoint for JSON imports. Set it together with the import token. |
| `FRIEND_CIRCLE_IMPORT_TOKEN` | Bearer token for imports and the friends/ignore exports. |
| `FRIEND_CIRCLE_FRIENDS_URL` | Overrides the configured `friends_url`. |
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
    "last_updated_time": "2026-12-28 19:00:00"
  },
  "articles": [
    {
      "id": "833d03178109cdfcbcf8d6415751cc78bfe04c52",
      "title": "An example post",
      "created": "2026-12-28 08:10",
      "link": "https://example.com/post",
      "author": "Example Blog",
      "avatar": "https://example.com/avatar.png"
    }
  ]
}
```

Article timestamps use the published time or, when it is unavailable, the updated time. Undated articles are skipped. Timestamps use Asia/Shanghai. Article IDs are derived from feed links before link rewrites. A successful import returns JSON with `status: 200`. If present, `data.changed` and `data.writeCount` appear in the import log.

Friend Circle fetches the friends and ignore exports with GET and sends the Bearer token if configured. An empty ignore list produces identical datasets. If the configured ignore export fails, the crawl reports `personal` as unavailable. A run configured for imports can still send `all` and exits with an error.

## GitHub Actions

The [workflow](.github/workflows/friend_circle.yml) runs tests on pushes to `main` (outside Markdown changes) and supports manual sync via `workflow_dispatch`.

## Development

```sh
go test ./...
go build .
```

## License and acknowledgements

Friend Circle is distributed under the [MIT License](LICENSE). Thanks to Qinyang Liu for the original MIT-licensed [Friend-Circle-Lite](https://github.com/willow-god/Friend-Circle-Lite).
