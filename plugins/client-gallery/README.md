# client-gallery

Private galleries on your own domain: sets from private media folders, a door with password or email, picks with a limit, downloads and closing dates.

This version shows galleries: the door, sets as tabs, a light grid, single files and the find page. Picks and downloads come in later updates.

## Use

1. Install the plugin from Admin > Settings > Plugins.
2. Grant the permissions it asks for.
3. In Settings > Content types > Gallery, set the URL pattern to `/g/{slug}`, exclude the type from the sitemap and set comments to hidden, all BEFORE you make the first gallery. Every gallery is published when it is made, so an open comment form would show on the client's private page. The plugin refuses to make a gallery until the URL pattern is set.
4. Add a page with the slug `galleries` that holds the Client galleries find section (a kit does this). Visitors who lost their link type their email there.
5. Open the plugin page and press **New gallery**.
6. Press **Save** again after you add or remove files in a set's folder: the plugin keeps the list of files from the last save.

Type folder names as they are shown in Media. Only private folders can be sets, and one folder belongs to one gallery.

## Settings

- `default_access`: what a visitor gives to open a new gallery (password, email, both or link only).
- `default_pin_full`: new galleries ask for a 4-digit PIN before full-size downloads. While it is on, a gallery with downloads on and no PIN is refused.
- `default_close_months`: new galleries close after this many months (0 = never).
- `default_pick_limit`: pick limit for new galleries (0 = no limit).
- `retention_months`: how long visitor data is kept after a gallery closes (default 12).
- `reminder_days`: how many days before closing a reminder goes out (default 7 and 1).
- `downloads_per_day`: ZIP downloads per visitor and day.
- `owner_email`: where the owner's mail goes.

## Permissions

- `db`: galleries, sets, visitors, sessions, picks, notes, sends, downloads log, mail log, door failures.
- `settings`: gallery defaults.
- `mail.send`: invite, picks sent, reminders, closing notice, find links.
- `media.read`: list folders and files for the set picker.
- `media.private` (handle with care): list private folders and mint expiring links to their files.
- `entities.write.own` (handle with care): one `gallery` entry per gallery so `/g/<code>` resolves; the entry holds no names.
- `client.key` (handle with care): pseudonymous visitor keys to limit wrong passwords and PINs; no address stored.
- `site.scripts` (handle with care, optional): the optional gallery script; everything works without it.

## Data kept

This is everything the plugin stores, with the retention below.

| Field | Why | Kept |
|---|---|---|
| Gallery (`cg_galleries`): title, client name, client email, date, message, entry address | identify and run the gallery | until the gallery is deleted (deleting a gallery deletes all its rows and its entry) |
| Password and PIN (`cg_galleries`) | open the gallery, full-size downloads | argon2id slow hashes only; until changed or the gallery is deleted |
| Sets (`cg_sets`): folder name, order, file count | which files the gallery shows | until the gallery is deleted; files stay in Media |
| Set files (`cg_files`): file id, file name, order | show the sets in order without listing Media on every page | until the gallery is deleted or the set is saved again |
| Visitors (`cg_visitors`): email or "link visitor", first and last seen, unsubscribed | who opened the gallery | retention_months after close (default 12) |
| Sessions (`cg_sessions`): token hash, expiry, owner preview flag | stay signed in to the gallery | 30 days or gallery close; previews 15 minutes |
| Picks (`cg_picks`), notes (`cg_notes`), sends (`cg_sends`) | proofing | same as visitors |
| Downloads log (`cg_downloads`): visitor, file or bundle, size, bytes, time | limits and the owner's activity view | same as visitors |
| Mail log (`cg_mail_log`): kind, recipient hash (never the address), time | one mail per address per hour, reminders once | 90 days |
| Find limit (`cg_find_limits`): address hash (never the address), time of the last find mail | one find mail per address per hour, also under parallel posts | 1 hour |
| Door failures (`cg_door_fails`): per-gallery and per pseudonymous visitor key counter | slow down wrong passwords and PINs | 24 hours |
| Gallery entry (site content): name "Private gallery", random 10-character address, noindex | makes `/g/<code>` resolve | deleted with the gallery; holds no names |

No IP addresses and no files are stored by the plugin. Uninstalling keeps the data unless you choose to delete it.

## Limits

- Folders are typed by name: the plugin cannot list folders yet.
- Up to 20 sets per gallery and 10000 files per folder.
- The plugin asks for 512 memory pages (32 MiB) so the 8 MiB argon2id block for passwords and PINs fits next to the Go heap. Do not lower it. At four instances that is at most 256 MiB.
- Picks, downloads, reminders and the closing notice are not active yet (the cron jobs only clean up expired sessions, door failures and the mail log).
- Gallery pages carry a robots noindex meta. Core cannot send the `X-Robots-Tag` header on them yet; signed file links already send it.
- Find mails need the site address to be set, so the links are absolute. They are kept in the site's email log with their links.
- Only image files are shown (not SVG or other types).
- A gallery with many sets of thousands of files takes longer to save.

## Build

From the repository root: `scripts/build-plugin.sh plugins/client-gallery`.

The Postgres tests need `CG_TEST_DATABASE_URL` set to a throwaway database whose role is NOSUPERUSER NOCREATEROLE with CREATE on the database; without it they are skipped.

## License

Apache-2.0.
