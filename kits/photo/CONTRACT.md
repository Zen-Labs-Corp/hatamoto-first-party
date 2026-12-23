# Photo kit contract

Canonical names for the `photo` kit, the `photo` site type and the photo theme. Later releases may append; never rename or renumber. Photo words live here, in the kit, the site type and the theme, never in `plugins/client-gallery` (its names are in `plugins/client-gallery/CONTRACT.md`).

The Owner column names the part that ships each item: `photo-kit` (`kit.json`, README), `site-type-photo` (seed), `new-photo-theme` (theme), `client-gallery` (the plugin phases).

This folder has no `kit.json` yet, so `scripts/changed-kits.sh` and the kit gate ignore it until `photo-kit` adds one. `photo-kit` decides whether `CONTRACT.md` and `schemas/` stay (adding them to the `scripts/check-kit.sh` step 1 allow list, as for `dealer` and `tours`) or move into the README before the first release.

## 1. Content types

`schemas/project.json` and `schemas/package.json` are each one kit `schemas[]` entry (`slug`, `name`, `settings`, `schema`). `photo-kit` inlines them verbatim; `site-type-photo` copies `.schema.properties`. The third type, `gallery`, belongs to client-gallery: the kit copies `plugins/client-gallery/schemas/gallery.json` unchanged (`scripts/check-kit.sh` step 4 parity) and applies only settings.

| Name | Value | Owner | Notes |
|---|---|---|---|
| `project` | name "Work", title "Story", `url_pattern` `/work/{slug}`, `archive_path` `/work` | photo-kit | `schemas/project.json` |
| `package` | name "Packages", title "Package", `url_pattern` `/investment/{slug}`, `archive_path` `/investment` | photo-kit | `schemas/package.json` |
| `gallery` | settings `{"url_pattern":"/g/{slug}","sitemap":{"exclude":true},"comments":{"mode":"hidden"}}`, no `archive_path` | photo-kit | schema from client-gallery; entries made by the plugin, never indexed |

`project` fields:

| Name | Type | Owner | Notes |
|---|---|---|---|
| `category` | string enum `Weddings`, `Portraits`, `Commercial` | photo-kit | the category pages `/weddings`, `/portraits`, `/commercial` list by it |
| `date` | string, date | photo-kit | |
| `location` | string, plain text, at most 120 | photo-kit | |
| `venue` | string, plain text, at most 120 | photo-kit | |
| `story` | string, rich text | photo-kit | |
| `gallery` | array of images, at most 60 | photo-kit | public images only |
| `vendors` | array of `{name, url}`, at most 30 | photo-kit | credits |
| `consent_on_file` | boolean, default false | photo-kit | owner only; the theme never renders it |
| `consent_date` | string, date | photo-kit | owner only; the theme never renders it |

`package` fields:

| Name | Type | Owner | Notes |
|---|---|---|---|
| `specialty` | string enum `Weddings`, `Portraits`, `Commercial` | photo-kit | |
| `from_price` | integer, minimum 0 | photo-kit | whole currency units |
| `currency` | string `^[A-Z]{3}$` | photo-kit | no default; the seed and the owner set it |
| `hours` | number 0..24 | photo-kit | |
| `includes` | array of strings, lines, at most 12 | photo-kit | |

## 2. Forms

`kit.json` `forms[]` (fleet core contract section 7): `{slug, name, fields, settings}`; `fields` in the form designer JSON; `settings` without `notify_email` (a kit form notifies the site admin email). Every form: `retention_days` `365`, `no_ip` `true`, `store_submissions` `true`. The kit lists `kit.forms` in `requires`.

| Slug | Name | Fields (`name`: type) | Owner | Page |
|---|---|---|---|---|
| `enquiry` | Check my date | `date`: date (required); `venue_area`: text; `type`: select `Wedding`, `Portrait`, `Commercial`, `Other` (required); `guests`: number; `budget`: select (bands set by the owner); `how_heard`: text; `message`: textarea; `name`: text (required); `email`: email (required); `consent`: consent (required); `newsletter`: checkbox, unticked | photo-kit | `/enquire` |
| `quote-request` | Quote request | `company`: text; `name`: text (required); `email`: email (required); `use`: textarea (required); `territory`: text; `duration`: text; `deadline`: date; `budget`: text; `files_link`: url; `message`: textarea; `consent`: consent (required) | photo-kit | `/enquire#quote` |
| `contact` | Contact | `name`: text (required); `email`: email (required); `message`: textarea (required); `consent`: consent (required) | photo-kit | `/enquire#contact` |
| `newsletter` | Newsletter | `email`: email (required); `consent`: consent (required) | photo-kit | footer section |

## 3. Pages, menus, switches, requires

Pages (17 of 32):

| Slug | Path | Owner | Notes |
|---|---|---|---|
| `home` | `/` | photo-kit | homepage |
| `work` | `/work` | photo-kit | `project` archive |
| `weddings` | `/weddings` | photo-kit | projects with `category` Weddings |
| `portraits` | `/portraits` | photo-kit | projects with `category` Portraits |
| `commercial` | `/commercial` | photo-kit | projects with `category` Commercial |
| `investment` | `/investment` | photo-kit | `package` archive, steps, FAQ |
| `process` | `/process` | photo-kit | |
| `about` | `/about` | photo-kit | |
| `reviews` | `/reviews` | photo-kit | reviews plugin |
| `journal` | `/journal` | photo-kit | posts |
| `enquire` | `/enquire` | photo-kit | forms `enquiry`, `quote-request` (`#quote`), `contact` (`#contact`) |
| `thank-you` | `/thank-you` | photo-kit | call booking (appointments) |
| `licensing` | `/licensing` | photo-kit | |
| `faq` | `/faq` | photo-kit | |
| `privacy` | `/privacy` | photo-kit | |
| `terms` | `/terms` | photo-kit | gallery licence and downloads |
| `galleries` | `/galleries` | photo-kit | section `client_gallery_find` (plugin page path) |

Menus:

| Name | Items (label -> path) | Owner |
|---|---|---|
| `header` (7) | Work `/work`, Weddings `/weddings`, Portraits `/portraits`, Commercial `/commercial`, Investment `/investment`, About `/about`, Enquire `/enquire` | photo-kit |
| `footer` (8) | Journal `/journal`, Reviews `/reviews`, FAQ `/faq`, Client galleries `/galleries`, Licensing `/licensing`, Terms `/terms`, Privacy `/privacy`, Contact `/enquire#contact` | photo-kit |

| Name | Value | Owner | Notes |
|---|---|---|---|
| `switches.homepage` | `home` | photo-kit | owner tick |
| comments | `{"mode":"hidden"}` on every type | photo-kit | in `settings` of `project`, `package` and `gallery` |
| `sdk` | `^0.32` | photo-kit | fleet core contract section 1 |
| `requires` | `plugin.entity-write`, `media.private`, `kit.forms` | photo-kit | `media.private` and `kit.forms` from the fleet core contract section 2; `plugin.entity-write` is an existing core feature name |
| plugin `client-gallery` | `^0.1`, grants `db`, `settings`, `mail.send`, `media.read`, `entities.write.own`; owner ticks `media.private`, `client.key`, `site.scripts` | photo-kit | |

## 4. Theme hooks

| Name | Value | Owner | Notes |
|---|---|---|---|
| plugin sections styled | `client_gallery_door`, `client_gallery_grid`, `client_gallery_photo`, `client_gallery_picks`, `client_gallery_find` | new-photo-theme | styled through the `cg-*` classes; the theme never defines `section-client_gallery_*` |
| gallery dark mode | `.cg[data-cg-mode="dark"]` | new-photo-theme | galleries are always dark, whatever the site colour mode |
| site colour mode | theme setting `color_mode` `light`, `dark`, `auto`, default `light` | new-photo-theme | |
| state attributes | `aria-current="page"` (tab), `aria-pressed` (pick), `disabled` | new-photo-theme | styled as attributes, not classes |
