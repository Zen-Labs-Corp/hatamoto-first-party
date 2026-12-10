# docs kit

Sets a site up as a documentation site: the `doc-tools` plugin (instant search, page feedback,
a Markdown copy of every doc page), the `kawaakari` theme, the `doc` content type, five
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
  replace. Docs home is a hero with an install-command chip and three path cards (Getting started,
  Quickstart, Support), all starter text; the hero search appears when Docs home is the site's homepage (the kit makes it the
  homepage on a fresh site). Getting started and Quickstart are empty doc entries: you fill them
  in the editor, or your docs tool fills them when it publishes.
- Docs home is a new page `docs`. It does not replace a first-start `home` page: that page stays,
  unpublish or delete it yourself.
- Menus: Header with Docs, Getting started, Changelog and Support. Sidebar with Getting started and
  Quickstart (two flat links, see below). Footer with Docs, Changelog and Support.
- The header has no Guides, Reference or repository link yet: add them once those sections and your
  repository URL exist.

## The sidebar menu is yours to build

Kit menus are flat: the kit format has no nested items and no label items, so the kit's sidebar
has two links and no sections. In Appearance > Menus, open the menu with the location `sidebar`
and build a tree: top-level parents with children, or label items followed by their links. That
tree drives the doc tree in the sidebar, the "Browse by section" cards on the home page and the
previous/next links. Until you build it, "Browse by section" has no cards.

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
3. Replace the starter text in the Docs home hero and cards, and on Changelog and Support. In the
   hero, replace the chip command (`install your-product`) with your install command. Fill
   Getting started and Quickstart in the editor or publish them with your docs tool.
   Also set the site tagline in Settings: the home page uses it as its meta description.
4. Add Guides, Reference and the repository link to the header, and a Privacy page and footer item
   if you need one.
5. Read the **Feedback** admin page of doc-tools now and then.

## Updating

Applying the kit again never edits a page or menu that already exists. To update, update
`doc-tools` and `kawaakari` first, then apply the kit again.

On a site with kit 0.1.0 or 0.1.1, the first apply of 0.1.2 prints `recorded kit docs 0.1.2` and
changes no page or menu; later applies print `kit docs 0.1.2 is already applied: nothing to change`.
The existing Docs home stays as it is. A 0.1.1 home gets the chip by adding a `commandChip` text
(your install command, no leading `$`) to the hero block by hand. On a 0.1.1 home also change the path-card link text "Start" and "Follow" to "Install and run it" and "Follow the quickstart". A 0.1.0 home has no Hero and
Features blocks: add them by hand, or delete
the Docs home page (the child doc pages are separate and stay) and apply again: it is re-created.
To make it the homepage again, apply with `--homepage` or tick the homepage box on the review
screen; core only sets the homepage on a fresh site or when asked.

## Apply

```
hatamoto kit apply docs
hatamoto kit apply docs --activate-theme --homepage   # existing site
```

Add `--dry-run` to see the plan first.
