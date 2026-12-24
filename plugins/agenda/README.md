# agenda

Agenda grid by day, room and track, personal agendas, calendar files, and a call for proposals with review and decisions for events with many sessions.

Version 0.1.0 indexes your session and speaker pages, shows an admin overview of the sessions by day and room, and lists clashes. Later 0.1 versions add the public agenda, calendar files, a call for proposals, review and decisions.

The content types are named by settings (`session_type` and `speaker_type`). All times are local to the `time_zone` setting.

## Use

1. Install the plugin and grant the permissions it asks for (see Permissions).
2. In the plugin settings, set the slug of your session content type and of your speaker content type.
3. List your rooms, in the order you want them shown. A room that a session names but the list lacks is shown after the listed ones and flagged "not in Settings > Rooms".
4. Set the time zone, for example `Europe/London`. An unknown or empty name means UTC, and the page warns you.
5. Open Plugins > agenda > Agenda.

The page reads the day, start, end, room and speakers from each session page. It changes nothing; you edit sessions in Content. Owners and editors see the same page.

### Clash rules

- Two sessions in the same room clash when they overlap by at least a minute.
- A speaker clashes when they are in two sessions at the same time, in different rooms or not.
- Back-to-back sessions (one ends when the next starts) do not clash.
- A break spans all rooms and never clashes.

## Permissions

- `entities.read`: reads your session and speaker pages, to build the index.
- `db`: keeps the index and the tables listed under Data kept in the plugin's own database schema.
- `settings`: reads the settings (type slugs, rooms, time zone, and later the call dates and mail texts).
- `mail.send`: used from later 0.1 versions, to send receipts, decisions and reminders for proposals. Version 0.1.0 sends no mail.
- `builder.data`: used from later 0.1 versions, to give theme bands a list of sessions.
- `builder.island`: a warning permission that the owner ticks. Used from later 0.1 versions for the track filter, the stars and the proposal form.

Nothing else: no `http.fetch`, no `forms.read`, no `entities.write.own`, no `kv` and no `site.scripts`.

## Data kept

All of it lives in the plugin's own database schema:

- `idx_sessions`: one row per session page (title, day, times, room, track, format, speakers). Derived and rebuilt hourly. No personal data.
- `idx_speakers`: one row per speaker page. Derived and rebuilt hourly.
- `speakers_map`: one row per speaker email (lower-cased), with name, role, company, bio and links, and the date of the last talk.
- `proposals`: talks sent in through the call for proposals.
- `scores`: reviewers' scores of a proposal.
- `comments`: reviewers' comments on a proposal.
- `decisions`: the decision on a proposal.
- `tokens`: the hash of each private link sent to a speaker, never the link itself.
- `outbox`: mails waiting to be sent.

Version 0.1.0 fills only the two index tables; the others are created now and used by later 0.1 versions.

### Retention

The tidy job of later 0.1 versions enforces these rules:

- Declined and withdrawn proposals are deleted `retention_months` after the last agenda day, or after the call closes when the agenda is empty.
- `speakers_map` rows are erased `speaker_retention_months` after the speaker's last talk.
- Tokens are deleted when they expire.

Uninstalling the plugin with "delete its data too" drops everything.

## Limits

- At most 2,000 sessions and 2,000 speakers are indexed. The overview says when more exist.
- At most 32 rooms.

## Build

From the repository root: `scripts/build-plugin.sh plugins/agenda`.

## License

Apache-2.0. See LICENSE.
