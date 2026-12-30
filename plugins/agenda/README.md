# agenda

Agenda grid by day, room and track, personal agendas, calendar files, and a call for proposals with review and decisions for events with many sessions.

Version 0.1.3 indexes your session and speaker pages, shows an admin overview of the sessions by day and room, and lists clashes. It also adds the public agenda on `/agenda` (by day, room and track, a list on phones, works without JavaScript; a notice shows when the agenda cannot be loaded), calendar files `/p/agenda/agenda.ics` and `/p/agenda/session/<slug>.ics`, the session and speaker page blocks, and search engine data. It also runs a call for proposals with a review of what comes in, and the owner's decisions: accept, waitlist or decline with editable mails, an answer page for accepted speakers, reminders, and speaker and session drafts for the confirmed talks. Visitors star sessions in their browser and open their own agenda with clashes marked, and download it as a calendar file.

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

## Public agenda

Add a page at `/agenda` that holds the `agenda_grid` section.

- Links like `?day=2026-06-04` and `?track=web` filter the grid; an unknown day shows the first one and an unknown track shows all.
- Breaks span all rooms and long sessions span several rows.
- Rooms missing from the settings come last.
- Under 720 px wide the grid becomes a list.

## My agenda

Add a page at `/my-agenda` that holds the `agenda_grid` section.

- Visitors star sessions with the star button on the agenda and on session pages. Stars are kept in the visitor's browser: no account, no cookie, and the page itself sends nothing. The calendar link is the one exception: it puts the starred session ids in the address, so the site (and any proxy or log in front of it) sees them.
- `/my-agenda` shows only the starred sessions, by day, and marks sessions that overlap in time with "Clashes with a starred talk at HH:MM". Back-to-back sessions are not a clash.
- Put an element with the attribute `data-agenda-count` in the theme header; the script fills it with the number of stars.
- `/p/agenda/mine.ics?ids=a,b` is a calendar file of the listed sessions: at most 60 ids, separated by commas, more than that is refused. It is not cached, and the plugin stores and logs nothing about it (session ids are public).
- Without JavaScript the star buttons stay hidden and `/my-agenda` says that stars need JavaScript and browser storage.

## Theme blocks

Page templates can show a session's details and a speaker's sessions with partials:

- `{{template "plugin/agenda/session_meta" (dict "entry" .EntityID)}}` on a session page.
- `{{template "plugin/agenda/speaker_sessions" (dict "entry" .EntityID)}}` on a speaker page.

The funcs behind them are `plugin_agenda_session_when`, `plugin_agenda_session_speakers`, `plugin_agenda_session_info`, `plugin_agenda_session_ics`, `plugin_agenda_speaker_sessions` and `plugin_agenda_speaker_session_url`; each answers plain text. Theme bands get the builder source `sessions` (params `day`, `track` and `limit`, at most 48 items). Each item has the session's title and link and the attrs `when`, `day`, `start`, `end`, `room`, `track`, `format` and `speakers`.

## Calendar files

`/p/agenda/agenda.ics` holds the whole agenda and `/p/agenda/session/<slug>.ics` one session. Times are in UTC and each event has a stable UID, `<id>@agenda.hatamoto`. The files may be cached for 5 minutes; sites with this plugin may serve them uncached, so calendar apps may download them again.

`agenda.ics` carries an ETag and keeps its last build in memory while the schedule is unchanged. It does not answer "not modified" yet: that needs the `If-None-Match` request header, and declaring it would make every update ask the owner to confirm and grant the permissions again. It waits for the host to pass that header without such a prompt.

## Load

`/agenda` is rendered by the plugin on every visit unless the site caches the page: it holds up to about 100 requests a second per host without a cache, and more only with the core page cache. The schedule is kept in memory between changes, so the cost of a visit is the page render.

## Search engines

Each session page gets an Event with its performers (name and link only), dates, and room. When the `main_event` setting names a page, the session has that page as `superEvent` and that page lists the sessions as `subEvent`.

## Call for proposals

Add two pages: `/call-for-proposals` holding the sections `cfp_status` and `cfp_form`, and `/cfp-edit` holding `cfp_form`.

- The call is open between `cfp_opens_at` and `cfp_closes_at` (local to the time zone). Leave both dates empty and the call stays closed.
- One speaker per proposal. `cfp_per_email` is how many proposals one email may have; a withdrawn proposal does not count.
- Each proposal gets a receipt mail with a private edit link. The link works until the call closes and never after. Moving the close later does not extend links already mailed; the next edit mail carries a new one. A speaker can change the proposal or withdraw it on that page.
- If a mail has no link, set Settings > Site address.
- Spam guard: a hidden field, a signed form token (valid from 3 seconds to 24 hours, single use), the host's limit of 10 requests a second per address, at most 5 receipt or edit mails per email per hour, and at most 30 new proposals per hour for the whole site (the form then asks to try again in an hour; the count is part of the insert statement, so only posts that start in the same instant can pass it by a few). The cap is site-wide, so someone who posts 30 junk proposals in an hour can keep real speakers out until they stop; a per-client cap has to wait for the host's `client.key` permission. When mails queue up, decision, answer, reminder and edit mails go before receipts.
- Abstract, notes and bio are text areas that keep their line breaks. A plugin section cannot hold changing text inside a text area, so the page carries one-line fields and the page script (the `site.scripts` permission) turns them into text areas; without the script or JavaScript they stay one line and each line break shows as a space (the stored text is not changed until the form is saved). Required fields say so in their label. Text-direction control characters are removed from every field. Links go in one field, up to 5, separated by spaces.
- The consent line is the setting `cfp_consent`. The default names the speaker's name, bio and talk (no photo: the form has no photo field). A site that saved its own line keeps it.
- When a post is refused, the form names the fields to fix, marks them for screen readers and shows the message above the form. With JavaScript, what was typed is kept in this browser tab only (session storage) until the proposal is sent, and focus moves to the first field to fix. The consent box is never refilled.

## Review

Open Plugins > agenda > Agenda > Proposals. Owners and editors see the views All, To review (fewer than 2 reviewers), Shortlist (2 or more, best mean first), Accepted and Waitlist, and filters for track, format and status.

- Under "Your review" score each criterion from 1 to 5 and press "Save and next". There is one score per criterion per reviewer; saving again replaces it. If you change the criteria in settings, old scores are left out of the means.
- Add a comment for the team. Speakers never see comments. They are kept and erased with the proposal.
- With anonymous review on (the default) names, emails, bios and links are hidden everywhere, the CSV included. Free text such as a title or notes may still name the speaker. An owner can press "Show speaker" on one proposal: that shows the speaker to every reviewer, records who did it and when, and cannot be undone.
- The CSV never has speaker columns while anonymous review is on, even for a shown speaker. It holds at most 1,000 rows.

## Decisions

The owner decides on each proposal in the Proposals tab (Accept, Waitlist, Decline); editors review but do not decide. Each decision queues one mail to the speaker, sent by the mail job.

- The mail texts are the settings `mail_accepted`, `mail_waitlisted`, `mail_declined` and `mail_reminder`. They are plain text (no HTML) with the placeholders `{name}`, `{title}`, `{link}` and `{answer_by}`. Empty means the built-in text.
- An accepted speaker gets a private link to `/cfp-confirm` with two buttons: "Yes, I will speak" or "I can no longer come". The link works once, only for that answer, and expires at the end of the answer day. `answer_days` (default 14) sets the time to answer.
- A speaker who has not answered is reminded when 7 days and when 2 days are left. Nobody is declined automatically; an unanswered proposal stays for the owner to decide.
- A speaker who cannot come is withdrawn and the slot is free again. `notify_email` (optional) gets a short notice for each answer; empty means no notice.
- The owner can change a decision. If the speaker already got a mail, the page asks to press again and the speaker gets a new mail. A decision cannot be changed after the speaker answered.
- Accepted mails carry a link, so Settings > Site address (or the call for proposals page) must be set. Without it the mail waits.
- Speaker tickets are not issued here: give each speaker a free ticket type or a coupon in event-tickets by hand.

### Speaker and session pages

On the Agenda tab the owner sees how many talks are accepted, confirmed and waiting, and two buttons.

1. Step 1 creates a speaker page for each confirmed speaker who has none. Publish the change in Changes.
2. Step 2 creates a session draft for each confirmed talk, linked to its speaker page. Open the drafts, set day, time and room, then publish them.

About 15 talks fit in one click; press the step again for the rest after publishing. The plugin never publishes a session by itself, and never copies an email address, a photo, a day, a time or a room into a page.

## Permissions

- `entities.read`: reads your session and speaker pages, to build the index, and the main event for search engine data.
- `db`: keeps the index and the tables listed under Data kept in the plugin's own database schema.
- `settings`: reads the settings (type slugs, rooms, time zone, the call dates, review criteria and the mail sender).
- `mail.send`: sends the receipt and edit mails for proposals (later: decisions and reminders), always as private mail.
- `builder.data`: gives theme bands a list of sessions.
- `site.scripts`: the small browser script that keeps stars in the visitor's browser, fills the star count and the personal agenda. Without the grant the stars stay hidden.

Nothing else: no `builder.island`, no `http.fetch`, no `forms.read`, no `entities.write.own`, and no `kv`.

## Data kept

All of it lives in the plugin's own database schema:

- `idx_sessions`: one row per session page (title, day, times, room, track, format, speakers). Derived; updated when a page is saved or a change set is published, and checked hourly. No personal data.
- `idx_speakers`: one row per speaker page. Derived; updated when a page is saved or a change set is published, and checked hourly.
- `speakers_map`: one row per speaker email (lower-cased), with name, role, company, bio and links, and the date of the last talk.
- `proposals`: talks sent in through the call for proposals, with a slot number that enforces the limit per email.
- `scores`: reviewers' scores of a proposal.
- `comments`: reviewers' comments on a proposal.
- `decisions`: the decision on a proposal, and who showed its speaker and when.
- `tokens`: the hash of each private link sent to a speaker, never the link itself. Answer links expire and are used once.
- `outbox`: mails waiting to be sent, and the record that a decision mail or reminder was sent. Those records stay until the proposal is deleted.
- `meta`: the key that signs form tokens and the form tokens already used. No personal data.

Personal data of a proposal:

| Data | Why | Kept until |
|---|---|---|
| Name, email | matching and mail only; never on a page | the speaker rows are erased by the retention rules below |
| Bio, links | review, and later the speaker page | same |
| Notes for reviewers | review; reviewers only | with the proposal |
| Time of consent | proof of agreement | with the proposal |
| Scores, comments | the team only; the reviewer is a staff user id | with the proposal |
| Who showed the speaker, and when | audit of who lifted anonymity; a staff user id | with the proposal |

### Retention

The tidy job enforces these rules:

- Declined and withdrawn proposals are deleted `retention_months` after the last agenda day, or after the call closes when the agenda is empty. Their scores, comments, links and queued mails go with them. With neither date known nothing is deleted.
- `speakers_map` rows with no proposal and no speaker page are deleted.
- Tokens, used form tokens and receipt, edit and answer notice mails sent more than 30 days ago are deleted. Decision mails and reminders are kept with their proposal, so a mail is never sent twice.

Erasing speakers `speaker_retention_months` after their last talk comes with a later version.

Uninstalling the plugin with "delete its data too" drops everything.

## Limits

- At most 2,000 sessions and 2,000 speakers are indexed. The overview says when more exist.
- At most 32 rooms.
- The grid and the calendar file hold at most 2,000 sessions; the main event lists at most 200 sub-events.

## Build

From the repository root: `scripts/build-plugin.sh plugins/agenda`.

## License

Apache-2.0. See LICENSE.
