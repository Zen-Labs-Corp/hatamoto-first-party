# Band kit contract

Canonical names for the `band` kit, the `band` site type and the band additions to the shared image-first theme. Later releases may append; never rename or renumber. Band words live here, in the kit, the site type and the theme, never in `plugins/event-calendar` (its names are in `plugins/event-calendar/CONTRACT-0.9.md`).

The Owner column names the part that ships each item: `band-kit` (`kit.json`, README), `site-type-band` (seed), `photo-theme-band` (theme), `event-calendar-music` (the plugin).

Status: fixed by part `band-contract`. The form shape in section 4 follows the fleet core contract section 7 (`core/contract.md`, fixed 2026-12-11); `band-kit` re-checks it.

Folder: `contract/release.json` and `contract/video.json` are each one kit `schemas[]` entry (`slug`, `name`, `settings`, `schema`). `band-kit` inlines them verbatim into `kit.json`; `site-type-band` copies `.schema.properties`. The folder is `contract/` and not `schemas/` (the `photo` and `saas` precedent: `scripts/check-kit.sh` allows only listed files, and `kit pack` leaves `contract/` out). `band-kit` adds a `band)` case to the `allow` list in `scripts/check-kit.sh` (`CONTRACT.md`, `contract/release.json`, `contract/video.json`). Until `kits/band/kit.json` exists, `scripts/changed-kits.sh` ignores this folder.

## 1. Content types

| Name | Value | Owner | Notes |
|---|---|---|---|
| `release` | name "Releases", title "Release", `url_pattern` `/music/{slug}`, no `archive_path`, comments `hidden`, `x-schema-org-type` `MusicAlbum` | band-kit | page `music` is the archive (hotel precedent) |
| `video` | name "Videos", title "Video", `url_pattern` `/videos/{slug}`, no `archive_path`, comments `hidden`, `x-schema-org-type` `VideoObject` | band-kit | page `videos` is the archive |
| `calendar-event` | not in the kit; the owner sets `url_pattern` `/events/{slug}` (section 2); the schema is the plugin's, unchanged | owner | page `tour` lists the shows |

`release` fields (annotation in the last column):

| Name | Type | Notes | schema.org |
|---|---|---|---|
| `cover` | string, `x-hm-field` `image` | square cover art | `image` |
| `release_type` | string enum `album`, `ep`, `single`, default `album` | | `albumReleaseType`, enum map `AlbumRelease`, `EPRelease`, `SingleRelease` |
| `release_date` | string, `format` date | | `datePublished` |
| `listen_spotify`, `listen_apple_music`, `listen_youtube_music`, `listen_bandcamp`, `listen_tidal`, `listen_deezer`, `listen_amazon`, `listen_soundcloud` | string, `format` uri | an empty one hides its button | none |
| `buy_url` | string, `format` uri | | none |
| `buy_label` | string, at most 80 | for example "Get the vinyl · £24" | none |
| `presave_url` | string, `format` uri | shown until `release_date` | none |
| `player_url` | string, `format` uri | the address from the service's Share > Embed dialog; rendered as a player only when `embedAllowed` is true, else a text link | none |
| `tracks` | array, at most 60, each `x-schema-org-type` `MusicRecording` | | `track` |
| `tracks[].title` | string, at most 200 | | `name` |
| `tracks[].length` | string, at most 10 | text, "3:41" | none |
| `tracks[].lyrics` | string, `x-hm-field` `textarea` | | none |
| `tracks[].credits` | string, at most 1000, `x-hm-field` `textarea` | | none |

`video` fields:

| Name | Type | Notes | schema.org |
|---|---|---|---|
| `video_url` | string, `format` uri | a YouTube or Vimeo address | `embedUrl` |
| `video_date` | string, `format` date | | `uploadDate` |
| `thumbnail` | string, `x-hm-field` `image` | | `thumbnailUrl` |
| `release` | string, at most 200 | slug of a release, optional, shows "from the album" | none |

## 2. calendar-event setup (owner)

The kit carries no calendar-event entry: the type is created by `event-calendar` at install, and a kit entry for it would be applied only on a second apply. The owner sets the URL pattern `/events/{slug}` (README, After applying). Plugin settings (`event_type`, `performer_name`, `performer_type`, `bandsintown_key`) are owner setup: a kit cannot set plugin settings, so the README tells the owner to choose "Music event" in the plugin settings (default stays `Event`).

## 3. Pages and menus

Pages (16):

| Slug | Path | Owner | Notes |
|---|---|---|---|
| `home` | `/` | band-kit | homepage: `release_hero`, `show_list` (upcoming), `video_grid`, `members_signup` |
| `music` | `/music` | band-kit | `release_grid` (the `release` archive) |
| `tour` | `/tour` | band-kit | `show_list` upcoming and past |
| `videos` | `/videos` | band-kit | `video_grid` |
| `store` | `/store` | band-kit | merch and store links |
| `press` | `/press` | band-kit | `press_bio`, `press_photos`, `content` (add-photos hint), `press_contacts` |
| `about` | `/about` | band-kit | |
| `links` | `/links` | band-kit | `link_list`, `social_row`, `members_signup` |
| `contact` | `/contact` | band-kit | form `booking` (anchor `booking`) |
| `subscribe` | `/subscribe` | band-kit | members page path, `members_signup` |
| `signin` | `/signin` | band-kit | members page path |
| `welcome` | `/welcome` | band-kit | members page path |
| `account` | `/account` | band-kit | members page path |
| `privacy` | `/privacy` | band-kit | names the player services |
| `terms` | `/terms` | band-kit | |
| `email-policy` | `/email-policy` | band-kit | |

Menus:

| Name | Items (label -> path) | Owner |
|---|---|---|
| `header` (6) | Music `/music`, Tour `/tour`, Videos `/videos`, Store `/store`, About `/about`, Join `/subscribe` | band-kit |
| `footer` (7) | Press kit `/press`, Book the band `/contact#booking`, Links `/links`, Tour calendar `/p/event-calendar/events.ics`, Account `/account`, Privacy `/privacy`, Terms `/terms` | band-kit |

`check-kit.sh` ignores the `#section` ending of `/contact#booking` and accepts a kit plugin's public GET route without parameters, such as the `.ics` feed address.

## 4. Forms

`kit.json` `forms[]` (fleet core contract section 7): `{slug, name, fields, settings}`; `fields` in the form designer JSON (`id` equals `name`, `position` from 0); `settings` without `notify_email` (the form notifies the site admin email; the README says to change it in Forms). The kit lists `kit.forms` in `requires`.

| Slug | Name | Fields (`name`: type) | Page |
|---|---|---|---|
| `booking` | Booking enquiry | `name`: text (required); `email`: email (required); `date`: date; `city`: text; `venue`: text; `capacity`: number (min 0); `offer`: text, hint "Fee or door deal"; `message`: textarea; `consent`: consent (required, link `/privacy`) | `/contact#booking` |

Settings: `store_submissions` `true`, `retention_days` `365`, `no_ip` `true`, `submit_button_text` "Send enquiry", `success_message` "Thank you. We will reply as soon as we can.", `success_redirect_url` unset.

## 5. Sign-up wording

`members_signup` props on `subscribe`, `home`, `links` and the release pages. The section takes an email only and records consent itself.

| Prop | Value |
|---|---|
| `heading` | Tour dates and new music, first |
| `text` | One or two emails a month. Leave any time. By joining you confirm you are 16 or over. |
| `button` | Join |

The owner edits the wording in the page. No country field.

## 6. Theme

New files in the shared image-first theme (photo sites unchanged); `band.css` is scoped to the band layouts. Section files are `sections/<type>.html` with `schemas/<type>.json`; later parts only add keys.

| Name | Kind | Owner | Notes |
|---|---|---|---|
| `single-release` | layout `single-release.html` | photo-theme-band | cover, `release_type`, `release_date`, `listen_buttons`, player or link, tracklist with lyrics and credits, buy button, pre-save until `release_date`, sign-up |
| `archive-release` | layout `archive-release.html` (`/music`) | photo-theme-band | `release_grid` |
| `single-video` | layout `single-video.html` | photo-theme-band | embed through `videoID`, date, "from the album" link |
| band home | page sections, not a layout | photo-theme-band | the theme's own `home.html` stays the photographer home |

Section types and their props (minimum each layout renders):

| Type | Props |
|---|---|
| `release_hero` | `heading`, `release` (slug, empty = newest), `showListen` (bool), `showPresave` (bool) |
| `release_grid` | `heading`, `limit` (1..48), `type` (`all`, `album`, `ep`, `single`) |
| `listen_buttons` | `release` (slug, empty = current entry), `services` (array of service keys, empty = every filled `listen_*`) |
| `show_list` | `heading`, `scope` (`upcoming`, `past`), `limit` (1..50), `moreLabel`, `moreUrl`, `emptyText` |
| `video_grid` | `heading`, `limit` (1..24) |
| `press_bio` | `heading`, `short`, `long` (rich text) |
| `press_photos` | `heading`, `photos` (array of `{image, credit, download}`) |
| `press_contacts` | `heading`, `contacts` (array of `{role, name, email}`) |
| `link_list` | `links` (array of `{label, url}`) |
| `social_row` | `heading`; the profiles come from the site's `orgSameAs` |

Styled, not defined: event-calendar items and the chips (section 7 of `plugins/event-calendar/CONTRACT-0.9.md`), `members_signup`, the members pages. `show_list` renders event-calendar `upcoming` and `past` items; a sold-out row keeps its row and has no Tickets button.

## 7. kit.json fixed values

| Name | Value | Owner |
|---|---|---|
| `kit` | `band` | band-kit |
| `sdk` | `^0.33` | band-kit |
| `requires` | `kit.forms` | band-kit |
| plugins (7) | `event-calendar` `^0.9`, `members` `^0.1`, `payment-links` `^0.1`, `social-feeds` `^0.1`, `downloads` `^0.1`, `share-buttons` `^0.1`, `popups` `^0.1`; grant all | band-kit |
| `switches.homepage` | `home` | band-kit |
| comments | `{"mode":"hidden"}` on `release` and `video` | band-kit |

## 8. Owner setup list (feeds the kit README)

1. Band name, logo, short bio.
2. Settings > SEO: kind of organisation `MusicGroup`, social profiles.
3. Settings > Embeds: turn on Apple Music and Bandcamp.
4. Members: mail sender and postal address.
5. event-calendar settings: event type "Music event", performer name and type, tour-date service profile name and key (sealed).
6. Forms > Booking enquiry: change the notification address.
7. Stripe Payment Links and a restricted key; YouTube channel id and key (social-feeds).
8. Store address in the header menu; press photos with credits; rider and stage plot PDFs.
9. Privacy page: name the player services.
