# docs kit

Sets a site up as a documentation site: the `doc-tools` plugin (instant search, page feedback,
a Markdown copy of every doc page), the `kawaakari` theme, the `doc` content type, five starter
pages and a header, a sidebar and a footer menu. It needs Hatamoto v1.4.7 or newer (`sdk ^0.30`).
Plugin details: [doc-tools](../../plugins/doc-tools/README.md).

## What you get

- Content type **Doc** (`doc`) at `/docs/<path>`, archive `/docs`, section pages on. If the site
  already has a `doc` type, an existing `doc` type is kept as it is: the kit does not overwrite it.
  A kept `doc` type whose address pattern has no `{path}` or `{parent}` (for example `/docs/{slug}`)
  cannot apply the kit, because core refuses the child page there: change the pattern first.
- 5 pages: Docs home (`/docs`, also the homepage when you tick it), Getting started
  (`/docs/getting-started`), Quickstart (`/docs/getting-started/quickstart`), Changelog
  (`/changelog`) and Support (`/support`). Docs home, Changelog and Support carry starter text you
  replace. Getting started and Quickstart are empty doc entries: you fill them in the editor, or
  your docs tool fills them when it publishes.
- Docs home is a new page `docs`. It does not replace a first-start `home` page: that page stays,
  unpublish or delete it yourself.
- Menus: Header with Docs, Getting started, Changelog and Support. Sidebar with Getting started and
  Quickstart. Footer with Docs, Changelog and Support.
- The header has no Guides, Reference or repository link yet: add them once those sections and your
  repository URL exist.

## What the owner ticks on the review screen

- Use **Docs home** as the homepage (a fresh site does this by itself).
- Make `kawaakari` the active theme (a fresh site does this by itself).
- Comments stay off: the kit does not turn them on.

## Permissions

`grant: "all"` covers `doc-tools`: `entities.read`, `db`, `kv`, `settings` and `log`. There is
no Handle with care permission in the kit, so there is nothing extra to tick.

## After applying

1. In the kawaakari theme settings, set the repository URL (`repo_url`), the edit base URL
   (`edit_base_url`) and the version label (`version_label`), and add your logo.
2. In the doc-tools settings, choose how long feedback is kept (180 days by default) and whether a
   No vote may add a comment.
3. Replace the starter text on Docs home, Changelog and Support, and fill Getting started and
   Quickstart in the editor or publish them with your docs tool.
4. Add Guides, Reference and the repository link to the header, and a Privacy page and footer item
   if you need one.
5. Read the **Feedback** admin page of doc-tools now and then.

## Updating

Applying the kit again changes nothing that already exists. To update, update `doc-tools` and
`kawaakari` first, then apply the kit again.

## Apply

```
hatamoto kit apply docs
hatamoto kit apply docs --activate-theme --homepage   # existing site
```

Add `--dry-run` to see the plan first.
