# client-gallery

Private galleries on your own domain: sets from private media folders, a door with password or email, picks with a limit, downloads and closing dates.

This version shows galleries (the door, sets as tabs, a light grid, single files and the find page), lets clients pick (they mark favourites, add a note to a file and send the list to you) and delivers: clients download one file, their favourites or the whole gallery, at web or full size, as single files or ZIPs. Full size asks for the gallery PIN. A ZIP over 4 GiB comes in parts. ZIP downloads are limited per visitor and day (`downloads_per_day`); single files are not limited but logged.

## Use

1. Install the plugin from Admin > Settings > Plugins.
2. Grant the permissions it asks for.
3. In Settings > Content types > Gallery, set the URL pattern to `/g/{slug}`, exclude the type from the sitemap and set comments to hidden, all BEFORE you make the first gallery. Every gallery is published when it is made, so an open comment form would show on the client's private page. The plugin refuses to make a gallery until the URL pattern is set.
4. Add a page with the slug `galleries` that holds the Client galleries find section (a kit does this). Visitors who lost their link type their email there.
5. Open the plugin page and press **New gallery**.
6. Press **Save** again after you add or remove files in a set's folder: the plugin keeps the list of files from the last save.

Clients pick like this: with the gallery open, they press the heart on a file to mark it as a favourite and can write a short note on the file page. The counter shows how many they chose, out of the limit when there is one. **Send your picks** on the favourites view sends the list once, with an optional message. After that the list is locked.

You get the picks in a mail to `owner_email` (set it under Settings; the mail names the admin path, not a link). On the plugin page, press **Picks** on a gallery to see who sent how many picks and when, with the message and notes. From there:

- **Copy filter for your editing tool** copies the file names joined by `OR`, to paste into the text filter of a catalogue tool. It was checked with Lightroom Classic.
- **Copy file names** copies one name per line.
- **CSV** saves the list with its notes.
- **Reopen picks** lets the client change the list and send again.

You cannot add or remove a client's picks; reopen the picks and the client changes them.

## Deliver

On the plugin page, press **Manage** on a gallery:

- **Send invite** mails the client the gallery address and your address (`owner_email`) from the mail body. The password goes in the mail only when you tick **Include the password** and type it; it is not stored by the page.
- **Extend 30 days** or **Or extend until** a date moves the closing date. **Close now** closes the gallery at once (two clicks).
- **Reopen** opens a closed gallery with a new date (default 30 days); reminders start again for the new date.
- **Activity** lists who entered, sent picks and downloaded, and which invite, reminder and closing mails went out, newest first.
- Reminders go out `reminder_days` before the closing date, once each, to the client (after the invite) and to visitors who entered with an email. Each visitor's reminder has its own unsubscribe link. A closing notice goes to an invited client when the gallery closes.
- **Delete visitor** and **Delete this gallery's data** (owner only, two clicks each) remove a visitor's picks, notes, sends, downloads, visits and mail log rows, or all of those for the gallery. The gallery, its sets and its files stay. An editor does not see these buttons.
- Private folders and their files stay in Media; delete them there.

Type folder names as they are shown in Media. Only private folders can be sets, and one folder belongs to one gallery.

## Settings

- `default_access`: what a visitor gives to open a new gallery (password, email, both or link only).
- `default_pin_full`: new galleries ask for a 4-digit PIN before full-size downloads. While it is on, a gallery with downloads on and no PIN is refused.
- `default_close_months`: new galleries close after this many months (0 = never).
- `default_pick_limit`: pick limit for new galleries (0 = no limit).
- `retention_months`: how long visitor data is kept after a gallery closes (default 12).
- `reminder_days`: how many days before closing a reminder goes out (default 7 and 1).
- `downloads_per_day`: ZIP downloads per visitor and day.
- `owner_email`: where the picks mails go. Empty: no owner mail; the picks are still on the plugin page.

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
| Gallery (`cg_galleries`): title, client name, client email, date, message, entry address, invite time | identify and run the gallery | until the gallery is deleted (deleting a gallery deletes all its rows and its entry) |
| Password and PIN (`cg_galleries`) | open the gallery, full-size downloads | argon2id slow hashes only; until changed or the gallery is deleted |
| Sets (`cg_sets`): folder name, order, file count | which files the gallery shows | until the gallery is deleted; files stay in Media |
| Set files (`cg_files`): file id, file name, order | show the sets in order without listing Media on every page | until the gallery is deleted or the set is saved again |
| Visitors (`cg_visitors`): email or "link visitor", first and last seen, unsubscribed | who opened the gallery | retention_months after close (default 12) |
| Sessions (`cg_sessions`): token hash, expiry, owner preview flag | stay signed in to the gallery | 30 days or gallery close; previews 15 minutes |
| Picks (`cg_picks`), notes (`cg_notes`), sends (`cg_sends`) | proofing: favourites, file notes, the message and the time of each send | same as visitors |
| Pick counter (`cg_visitors`): number of picks and the limit applied | keep the list inside the limit when two phones pick at once | same as visitors |
| Visitor rows for password and link doors | a password or link list lives with the browser session (up to 30 days); a new session starts an empty list: clearing cookies, a changed password, or opening a preview | same as visitors |
| Downloads log (`cg_downloads`): visitor, file or bundle, what (file, favourites, all, set), set, size (web or full), bytes, time | the daily ZIP limit and the owner's activity view; single files are logged too | same as visitors |
| Visits (`cg_visits`): visitor and day | the owner's activity view | same as visitors |
| Invite time (`cg_galleries`) | tell invited clients from others, start reminders after the invite | until the gallery is deleted |
| Mail log (`cg_mail_log`): kind, recipient hash (never the address), reminder round and closing date, time | one mail per address per hour, each reminder once per closing date, the activity view | 90 days (rows of a gallery past retention go with its visitor data) |
| Find limit (`cg_find_limits`): address hash (never the address), time of the last find mail | one find mail per address per hour, also under parallel posts | 1 hour |
| Door failures (`cg_door_fails`): per-gallery and per pseudonymous visitor key counter | slow down wrong passwords and PINs | 24 hours |
| Gallery entry (site content): name "Private gallery", random 10-character address, noindex | makes `/g/<code>` resolve | deleted with the gallery; holds no names |

Retention: visitor data (visitors, sessions, picks, notes, sends, downloads, visits and the mail log of the gallery) is deleted `retention_months` after the gallery closes. Galleries that never close keep it until deleted. The gallery itself, its sets and its files stay.

No IP addresses and no files are stored by the plugin. Uninstalling keeps the data unless you choose to delete it.

## Limits

- Folders are typed by name: the plugin cannot list folders yet.
- Up to 20 sets per gallery and 10000 files per folder.
- Wrong passwords and PINs are counted per visitor (5 in 15 minutes) and also for the whole gallery under the `gallery` lockout scope (10 in 15 minutes). The `gallery` scope counts every visitor, so visitors who share a network, or a burst of wrong tries, can lock the gallery for everyone for 15 minutes.
- The plugin asks for 1024 memory pages (64 MiB, the host maximum) so the 8 MiB argon2id block for passwords and PINs fits next to the Go heap, also after large gallery pages. Do not lower it. At four instances that is at most 512 MiB.
- A note holds up to 500 characters and the message with a send up to 2000, both plain text.
- The favourites view shows the first 120 files. A picked file that was moved out of the gallery's folder or deleted is left out of the favourites view; the others still show.
- The copied filter is made for the text filter of catalogue tools (checked with Lightroom Classic). Very long lists may be too long for a tool's filter box; use the CSV then.
- The owner mail names the admin path (the admin address is private), not a link.
- Picks mails carry file names, notes and the client's message and are kept in the site's email log, like find mails.
- The owner cannot change picks, only reopen them.
- A ZIP holds at most 10,000 files: a larger gallery offers a ZIP per set. Favourites over 10,000 cannot be zipped.
- A ZIP over 4 GiB comes in parts, each its own download.
- A busy site may make a visitor wait: a site streams two ZIPs at a time, and the page says to try again.
- A reminder's unsubscribe link stops working once a newer reminder went out for the same gallery.
- Visits count entries through the email door and downloads; a link or password entry without an email is not a visit.
- The invite and reminders need an absolute gallery address (the site address set in Settings).
- The owner preview cannot download.
- Gallery pages carry a robots noindex meta. Core cannot send the `X-Robots-Tag` header on them yet; signed file links already send it.
- Find mails need the site address to be set, so the links are absolute. They are kept in the site's email log with their links.
- Only image files are shown (not SVG or other types).
- A gallery with many sets of thousands of files takes longer to save.

## Build

From the repository root: `scripts/build-plugin.sh plugins/client-gallery`.

The Postgres tests need `CG_TEST_DATABASE_URL` set to a throwaway database whose role is NOSUPERUSER NOCREATEROLE with CREATE on the database; without it they are skipped.

## License

Apache-2.0.
