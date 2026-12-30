# Changelog

## 0.1.3

Fixes from the conference QA follow-ups.

- Proposal form: abstract, notes and bio are text areas that keep line breaks (the page script turns the one-line fields into text areas; without JavaScript they stay one line and a line break shows as a space). Required fields say "(required)" in their label. The default consent line no longer mentions a photo.
- Text-direction control characters are removed from proposal fields.
- The cap of 30 new proposals per hour is counted in the insert statement, not in a read before it.
- Form tokens carry a random part: two pages opened in the same millisecond no longer share a token, so the second post is not refused as "expired". Tokens issued before the update still work.

## 0.1.2

Fixes from the first load and accessibility test.

- The agenda page and `agenda.ics` are faster: the schedule is kept in memory until sessions or speakers change.
- `agenda.ics` sends an ETag and keeps its last build while the schedule is unchanged. The "not modified" answer needs the `If-None-Match` header from the host and is left for later, so updating needs no extra confirmation.
- When the agenda cannot be loaded, the page says so instead of showing an empty agenda (the page status stays 200 for now).
- At most 30 new proposals per hour for the whole site; mails about decisions and edits go before receipts.
- The proposal form names the fields to fix, marks them for screen readers, moves focus to the first one and keeps what was typed (also after "sent too quickly").

## 0.1.1

Fixes from a first full run of the call for proposals.

- Proposals tab: "Save and next" saves the review again; it did nothing in the admin's frame.
- Accept, Waitlist and Decline ask for a second press before the speaker is mailed.
- Speaker and session pages published from a change set are on the agenda and session pages at once, not after the hourly check. The agenda reindexes when a change set is published (`import.completed`, source `changeset`), deletions included. Bulk imports wait for the hourly check.
- A proposal sent within three seconds of opening the page is no longer dropped silently: the page asks to wait a moment and send again.
- The call for proposals page shows its sent or error message once.

## 0.1.0

First version: the index, the admin overview, the call for proposals, review and decisions.

- Indexes the session and speaker pages of the content types named in settings, when they change and in an hourly check.
- The Agenda admin page (owners and editors) shows the sessions by day and room, with a button per day, breaks across all rooms and rooms missing from the settings flagged.
- Lists clashes: two sessions in one room at once, or a speaker in two places at once. Back-to-back sessions are fine.
- Says how many sessions have no day or time yet, and warns while the time zone is still UTC.
- Creates the tables for the call for proposals, review and decisions.
- The public agenda on `/agenda`: by day, room and track, a list on phones, no JavaScript needed.
- Calendar files for the whole agenda and for each session, at `/p/agenda/agenda.ics` and `/p/agenda/session/<slug>.ics`.
- Session and speaker page blocks, and the `sessions` source for theme bands.
- Search engine data: Event with performers, dates and room, linked to the main event.
- A call for proposals on `/call-for-proposals`: a form that works without JavaScript, open between two dates, with a limit of proposals per email.
- A receipt mail with a private edit link that works until the call closes, an edit page `/cfp-edit` and a withdraw button.
- The Proposals tab for owners and editors: views, filters, proposal detail and a CSV download, with anonymous review on by default.
- Scores per criterion, comments for the team and the owner's "Show speaker", recorded with who and when.
- A daily job that deletes withdrawn and declined proposals after the retention period and clears expired links.
- Decisions: the owner accepts, waitlists or declines a proposal; the speaker gets the matching mail exactly once, with editable texts.
- A single-use answer link on `/cfp-confirm`: an accepted speaker confirms or withdraws.
- Reminders at 7 and 2 days left, and an optional notice to `notify_email` when a speaker answers.
- The `create_session_pages` run: step 1 stages speaker pages, step 2 stages session drafts linked to them, packed by the Agenda tab.
- Star buttons on the agenda and on session pages; stars stay in the visitor's browser, with no account and no cookie; the calendar link sends the starred session ids to the site.
- The star count for the theme header, through an element with `data-agenda-count`.
- `/my-agenda`: only the starred sessions, with clashes marked.
- `/p/agenda/mine.ics?ids=...`: a calendar file of the starred sessions, up to 60 ids, not cached.
