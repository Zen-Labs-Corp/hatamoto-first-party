# doc-tools

Reader tools for documentation: instant search, page feedback and a Markdown copy of every doc page.

Status: contract scaffold. Search, Markdown copy and feedback arrive in a later release; until then every route answers a safe empty stub. The shared names are in [CONTRACT.md](CONTRACT.md).

## Permissions

| Permission | Why |
|---|---|
| `entities.read` | list and read published doc entries for search and the Markdown copy |
| `db` | the feedback table |
| `kv` | search and Markdown caches, per page rate counters |
| `settings` | the plugin settings below |
| `log` | error and cleanup lines |

The plugin declares the request header `sec-fetch-site` to check where a feedback post comes from. It has no `http.fetch` and no `site.scripts`.

## Data kept

Feedback keeps the page path, the vote, an optional comment (at most 1000 characters) and the time. No IP, no cookie id, no user agent. Entries are deleted after 180 days by default.

## Settings

| Setting | Default | Meaning |
|---|---|---|
| `schema_slug` | `doc` | slug of the content type that holds the docs |
| `feedback_retention_days` | 180 | days to keep feedback (1 to 730) |
| `feedback_comment` | true | ask for a comment after a No vote |
