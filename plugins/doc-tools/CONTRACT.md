# doc-tools contract

These are the canonical names shared by doc-tools, the docs kit, the docs-publish tool and the docs themes: routes, JSON, the feedback form, the content type, HTML classes, theme settings keys and plugin detection. Later releases may append names, never rename or remove one.

## Decisions

- D1 Gate: `scripts/build-plugin.sh plugins/doc-tools` (gofmt, vet, test, wasm build) plus the contract check script.
- D2 Plugin: name `doc-tools`, version `0.1.0`, `sdk ^0.30` (installs on core v1.4.7 and newer), listed in the public registry. Description: "Reader tools for documentation: instant search, page feedback and a Markdown copy of every doc page."
- D3 Permissions, exactly: `entities.read` (list and read published doc entries for search and the Markdown copy), `db` (the feedback table), `kv` (search and Markdown caches, per page rate counters), `settings` (the three plugin settings), `log` (error and cleanup lines). No `http.fetch`, no `site.scripts`, no Handle-with-care permission. `request_headers` is exactly `["sec-fetch-site"]`, for the feedback origin rule.
- D4 Routes. Public, under `/p/doc-tools/`: `GET /search`, `GET /md`, `POST /feedback`, `GET /ping`. Admin, owner only: `GET /admin/feedback`, served at `/api/v1/p/doc-tools/admin/feedback`. The admin page title is "Feedback". `/search?q=&limit=`: limit defaults to 10, at most 10 (larger values are clamped); q is cut at 100 characters; an empty q answers `{"results":[],"all_url":""}`. `/md?path=`: `text/markdown; charset=utf-8`; 404 for an unknown, draft, withheld or private path and for other content types. `/ping`: `200`, see D7.
- D5 `/search` JSON, exactly: `{"results":[{"title":string,"section":string,"group":string,"path":string,"excerpt":string}],"all_url":string}`, at most 10 results. `path` is the site path (`/docs/getting-started/quickstart`). `section` is the nav title of the first path segment, or "" at the root. `group` is one of `guide`, `reference`, `other`; version 0.1 derives it from the doc tree (a top level section `reference`, `api` or `cli` gives `reference`, any other doc inside a section gives `guide`, a root doc without a section gives `other`). `excerpt` is plain text, at most 160 characters. The theme inserts `title`, `section` and `excerpt` as text (`textContent`), never as HTML. `all_url` is `/search?type=<schema_slug>&q=<urlencoded q>` (the core results page). The theme shows All, Guides and Reference tabs and hides them when every result has the same group.
- D6 Feedback form, rendered by the theme as plain HTML without JavaScript: `<form method="post" action="/p/doc-tools/feedback">` with a hidden `path` (site path of the page), `vote` = `yes` or `no`, and an optional `<textarea name="comment" maxlength="1000">` inside a `<details>` shown after No. No token, no cookie. Origin rule (a spam filter, not authentication): the plugin accepts a post only when `sec-fetch-site` is `same-origin`, or when `sec-fetch-site` is absent and the `Origin` (or else `Referer`) host equals the host of the public URL of the doc at `path`; anything else, including a doc with no known public host, is refused. Answer: 303 to the posted `path` when it passes core's safe Location rule (starts with `/`, second byte not `/` or `\`, no control or space bytes, parses as a URL path with no scheme or host), else to `/`, with `?fb=thanks` appended (`&fb=thanks` when the path has a query); refused or invalid input answers 303 the same way with `fb=error` and stores nothing. Rate limits in kv: per page per minute, and 60 feedback rows per minute per site. Per page counters are keyed only on paths that resolve to a published doc; unknown paths count only against the site-wide cap. When `feedback_comment` is false the plugin stores the vote and discards any posted `comment`. Stored: page path, vote, comment (at most 1000 characters), created at. No IP, no cookie id, no user agent. Kept 180 days by default (setting `feedback_retention_days`). The text next to the form states the purpose and the retention days (see D7).
- D7 Detection: `GET /p/doc-tools/ping` answers `200` `application/json` `{"feedback":{"retention_days":<int>,"comment":<bool>}}` with `Cache-Control: public, max-age=300`, the values of the settings `feedback_retention_days` and `feedback_comment`. The theme's one deferred script reads it, sets `data-doc-tools="1"` on `<html>`, writes the retention days into the privacy text and hides the comment box when `comment` is false. Any non-200 answer or bad JSON means the plugin is absent. Blocks marked `[data-needs-doc-tools]` (feedback form, Copy as Markdown, View as Markdown) are visible by default, so they show without JavaScript and on first paint (D6). The theme hides them only after a failed ping, or hides the part a ping reports off (the comment box when `comment` is false). The sidebar `/search` GET form (core `doc-search`) is the search in every case. A core plugin presence value may replace the probe later without changing any other name here.
- D8 Content type `doc`: owned by the docs kit (and the docs-publish bootstrap), not by doc-tools. The reference file is `plugins/doc-tools/contract/doc.json`: core `docs/site/doc-schema.json` in its wrapper form `{name,slug,description,schema,settings}` with `schema.properties.source_path` = `{"type":"string","title":"Source path","x-hm-field":"plaintext"}` right after `source_hash`, nothing else changed. Settings: `url_pattern` `/docs/{path}`, `archive_path` `/docs`, `archive_title` Documentation, `archive_crumb_label` Docs, `section_pages` true, `sitemap_group` docs, `schema_org_type` Article, `editor` post. doc-tools sets no `entity_schema` and ships no `schemas/` directory: core installs every packaged `schemas/<slug>.json` as a content type, so a `schemas/doc.json` would clash with the kit owned `doc` and refuse the install. The kit's `doc` schema entry must equal this file (`jq -S`).
- D9 Converter HTML (docs-publish emits it, the theme styles it, the core sanitiser keeps it). Callout: `<div class="hm-callout hm-callout--note|tip|warning|danger"><p class="hm-callout__title">Note</p><p>...</p></div>`; GitHub `[!NOTE]`, `[!TIP]`, `[!WARNING]`, `[!CAUTION]` map to note, tip, warning, danger. Titled code: `<figure class="hm-code"><figcaption class="hm-code__title">install.sh</figcaption><pre><code class="language-bash">...</code></pre></figure>`; an untitled fence stays `<pre><code class="language-x">`. Tokens: `span.hm-tok.hm-tok--k|s|c` (existing) plus `--n` (number) and `--f` (function); themes style all five and leave any other unstyled. No aside element and no data attributes: the core rich text sanitiser drops both. Themes style `.hm-callout` on any element.
- D10 Theme settings keys (kawaakari `theme.json`): `accent` (colour, default `#2F5BD3`), `version_label`, `announcement_text`, `announcement_url`, `repo_url`, `edit_base_url`, `ai_menu` (boolean, default true), `search_shortcut` (boolean, default true). Edit link = `edit_base_url` + the `source_path` attribute, hidden when either is empty.
- D11 Plugin settings, exactly: `schema_slug` (string, default `doc`), `feedback_retention_days` (integer, default 180, 1 to 730), `feedback_comment` (boolean, default true).
- D12 Reserved future names, not built: `GET /admin/misses`, table `misses`, setting `misses_retention_days`, classes `hm-tabs` and `hm-steps` (on `ol`).
- D13 Names: `doc-tools` and `kawaakari` are used by nothing else. The class prefixes `hm-callout`, `hm-code` and `hm-tok` belong to core's namespace (`hm-tok` exists in core); no theme or plugin gives them another meaning.
- D14 Doc URLs are `/docs/{path}` with parent entries (core); the docs site type seed follows.
- D15 Static export: `/md` and feedback are not available on a static export; the Copy page menu hides the Markdown items there.
- D16 Two copies: this Decisions block is mirrored in the project's planning notes and kept identical by tooling.

## C1 Routes

| Method | Path | Public | Mounted at | Answer |
|---|---|---|---|---|
| GET | `/search` | yes | `/p/doc-tools/search` | JSON, see C2 |
| GET | `/md` | yes | `/p/doc-tools/md` | `text/markdown; charset=utf-8`, 404 when the path is not a published public doc |
| POST | `/feedback` | yes | `/p/doc-tools/feedback` | 303 to the page, see C3 |
| GET | `/ping` | yes | `/p/doc-tools/ping` | 200 JSON, see C7 |
| GET | `/admin/feedback` | no (owner only) | `/api/v1/p/doc-tools/admin/feedback` | JSON for the admin page "Feedback" |

Manifest: permissions are exactly `entities.read`, `db`, `kv`, `settings`, `log` (D3). `request_headers` is exactly `["sec-fetch-site"]`. Settings are exactly `schema_slug`, `feedback_retention_days` and `feedback_comment` (D11). The manifest declares no `entity_schema`.

## C2 /search JSON

`GET /p/doc-tools/search?q=backup` answers:

```json
{"results":[{"title":"Back up and restore","section":"Operating it","group":"guide","path":"/docs/operating/backup","excerpt":"Create a dump, copy it off the host, restore it with one command."}],"all_url":"/search?type=doc&q=backup"}
```

`group` is one of `guide`, `reference`, `other`. At most 10 results, excerpt at most 160 characters of plain text. The theme inserts `title`, `section` and `excerpt` as text, never as HTML.

## C3 Feedback form

```html
<form method="post" action="/p/doc-tools/feedback"><input type="hidden" name="path" value="/docs/operating/backup"><button name="vote" value="yes">Yes</button><button name="vote" value="no">No</button><details><summary>Tell us more</summary><textarea name="comment" maxlength="1000"></textarea><button name="vote" value="no">Send</button></details></form>
```

Origin rule: a post is accepted only when `sec-fetch-site` is `same-origin`, or when `sec-fetch-site` is absent and the `Origin` (or else `Referer`) host equals the host of the public URL of the doc at `path`. Anything else, including a doc with no known public host, is refused.

Answers: 303 to the posted `path` when it passes core's safe Location rule (starts with `/`, second byte not `/` or `\`, no control or space bytes, parses as a URL path with no scheme or host), else to `/`, with `?fb=thanks` appended (`&fb=thanks` when the path has a query); refused or invalid input answers 303 the same way with `fb=error` and stores nothing. Posts are rate limited per page per minute and to 60 per minute for the whole site.

Privacy:

- no IP is stored
- no cookie id is stored, and no user agent
- stored: page path, vote, comment, created at
- comment at most 1000 characters
- kept 180 days by default (setting `feedback_retention_days`), and the theme shows the configured number
- the plugin asks for `entities.read` to check that the page path is a published doc and to read its public URL; it reads no other content

## C4 Content type doc

The reference file is `plugins/doc-tools/contract/doc.json`: core `docs/site/doc-schema.json` in its wrapper form `{name,slug,description,schema,settings}`, plus one property, `schema.properties.source_path` = `{"type":"string","title":"Source path","x-hm-field":"plaintext"}`, right after `source_hash`. Nothing else differs.

It is deliberately not under `schemas/`: core installs every packaged `schemas/<slug>.json` as a content type and refuses the install when the slug is owned by anyone else. The docs kit owns `doc`. The check compares the kit's `doc` schema entry with this file (`jq -S`), and this file with core's schema file (apart from `source_path` until core adds it).

## C5 Callout and code HTML

```html
<div class="hm-callout hm-callout--warning"><p class="hm-callout__title">Warning</p><p>Stop the site before restoring.</p></div>
<figure class="hm-code"><figcaption class="hm-code__title">install.sh</figcaption><pre><code class="language-bash">curl -fsSL https://example.org/install | sh</code></pre></figure>
```

Syntax tokens: `span.hm-tok.hm-tok--k` (keyword), `hm-tok--s` (string), `hm-tok--c` (comment), `hm-tok--n` (number), `hm-tok--f` (function). Themes style all five and leave any other unstyled.

| GitHub alert | Class |
|---|---|
| `[!NOTE]` | `hm-callout--note` |
| `[!TIP]` | `hm-callout--tip` |
| `[!WARNING]` | `hm-callout--warning` |
| `[!CAUTION]` | `hm-callout--danger` |

## C6 Theme settings keys

| Key | Type | Default |
|---|---|---|
| `accent` | colour | `#2F5BD3` |
| `version_label` | string | empty |
| `announcement_text` | string | empty |
| `announcement_url` | string | empty |
| `repo_url` | string | empty |
| `edit_base_url` | string | empty |
| `ai_menu` | boolean | true |
| `search_shortcut` | boolean | true |

The edit link is `edit_base_url` plus the `source_path` attribute, hidden when either is empty.

## C7 Plugin detection

`GET /p/doc-tools/ping` answers `200` `application/json` with `Cache-Control: public, max-age=300`:

```json
{"feedback":{"retention_days":180,"comment":true}}
```

The theme's one deferred script reads it, sets `data-doc-tools="1"` on `<html>`, writes `retention_days` into the privacy text and hides the comment box when `comment` is false. Any non-200 answer or bad JSON means the plugin is absent. `[data-needs-doc-tools]` blocks are visible by default (no JavaScript, first paint) and are hidden only after a failed ping, or when the ping reports their feature off. The sidebar search form is the search in every case.

## C8 Two copies

This file's Decisions block is mirrored in the project's planning notes and kept identical by tooling.

## C9 Changes

- 2026-12-10: D7 and C7: `[data-needs-doc-tools]` blocks are visible by default and hidden only after a failed ping or a ping that reports the feature off (was: hidden until the ping succeeds). No route, JSON or setting name changed.
