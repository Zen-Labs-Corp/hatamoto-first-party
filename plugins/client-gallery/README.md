# client-gallery

Private galleries on your own domain: sets from private media folders, a door with password or email, picks with a limit, downloads and closing dates.

Not released yet: this folder fixes the shared names; the first release adds galleries.

## Use

1. Install the plugin from Admin > Settings > Plugins.
2. Grant the permissions it asks for.
3. In Settings > Content types > Gallery: URL pattern `/g/{slug}`, exclude from sitemap, comments hidden.
4. Open its **Settings** tab.

## Permissions

- `db`: galleries, sets, visitors, sessions, picks, notes, sends, downloads log, mail log, door failures.
- `settings`: gallery defaults.
- `mail.send`: invite, picks sent, reminders, closing notice, find links.
- `media.read`: list folders and files for the set picker.
- `media.private` (handle with care): list private folders and mint expiring links to their files.
- `entities.write.own` (handle with care): one `gallery` entry per gallery so `/g/<code>` resolves; the entry holds no names.
- `client.key` (handle with care): pseudonymous visitor keys to limit wrong passwords and PINs; no address stored.
- `site.scripts` (handle with care, optional): the optional gallery script; everything works without it.

## Build

From the repository root: `scripts/build-plugin.sh plugins/client-gallery`.

## License

Apache-2.0.
