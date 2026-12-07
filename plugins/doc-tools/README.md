# doc-tools

Reader tools for documentation: instant search, page feedback and a Markdown copy of every doc page. A theme detects the plugin with `GET /p/doc-tools/ping`, which answers 200 JSON with the feedback settings, and draws the search dialog, the feedback form and the Copy page menu itself. The exact JSON and form are in [CONTRACT.md](CONTRACT.md).

## Use

| Route | What it does |
|---|---|
| `GET /p/doc-tools/search?q=&limit=` | up to 10 published docs for the query (every word must match; title counts most, then description, then body), each with title, section, group, path and a plain text excerpt of at most 160 characters; the query is cut at 100 characters |
| `GET /p/doc-tools/md?path=` | the doc as Markdown (`text/markdown`), 404 for a draft, a withheld body, another content type or an unknown path |
| `POST /p/doc-tools/feedback` | form fields `path`, `vote` (`yes` or `no`) and `comment`; answers 303 back to the page with `?fb=thanks` or `?fb=error` |
| `GET /p/doc-tools/ping` | 200 JSON `{"feedback":{"retention_days":N,"comment":bool}}` |

The admin page Feedback shows the last 30 days: votes, share of Yes, comments, pages under 60 percent Yes, and the pages ranked by No votes with the latest comment.

## Permissions

| Permission | Why |
|---|---|
| `entities.read` | list and read published doc entries for search and the Markdown copy |
| `db` | the feedback table, one row per vote |
| `kv` | search and Markdown caches, rate counters |
| `settings` | the plugin settings below |
| `log` | error and cleanup lines |

The plugin declares the request header `sec-fetch-site` to check where a feedback post comes from. It has no `http.fetch` and no `site.scripts`.

## Data kept

Feedback keeps the page path of the doc, the vote, an optional comment (only after a No vote, at most 1000 bytes) and the time. It is kept to improve the page. Entries are deleted after 180 days by default (setting 1 to 730), by a daily job. There is no IP address, no cookie id, no user agent and no visitor key; the plugin reads no visitor data.

Short lived cache entries in the plugin store:

| Key | Holds | Kept |
|---|---|---|
| `idx:meta`, `idx:<n>` | the search index in shards | 5 minutes |
| `md:<id>:<updated_at>` | a converted Markdown page | 7 days |
| `rl:site:<minute>`, `rl:<hash>:<minute>` | vote counters for the rate limits | 2 minutes |

## Settings

| Setting | Default | Meaning |
|---|---|---|
| `schema_slug` | `doc` | slug of the content type that holds the docs |
| `feedback_retention_days` | 180 | days to keep feedback (1 to 730) |
| `feedback_comment` | true | ask for a comment after a No vote |

## Limits

- Search covers the first 1000 published docs and the first 2000 characters of each. The index is rebuilt at most every 5 minutes, so a new doc can take that long to appear.
- A vote is limited to 20 a minute per page and 60 a minute for the site. Over the limit the visitor still sees the thanks answer and nothing is stored. The counters are approximate when posts arrive at the same moment.
- A feedback post is refused when the browser says it is cross-site, or when an `Origin` header names another host than the doc's public address. A post with neither header is accepted.
- A comment longer than 1000 bytes is refused, not cut. Text with many multi-byte characters reaches the limit sooner than 1000 characters.
- `group` comes from the doc tree, not the sidebar menu: docs under a top level `reference`, `api` or `cli` doc are `reference`, other docs with a section are `guide`, a top level doc is `other`.

## Build

```sh
scripts/build-plugin.sh plugins/doc-tools
```
