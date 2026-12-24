# Changelog

## 0.1.0

First version: the index and the admin overview.

- Indexes the session and speaker pages of the content types named in settings, when they change and in an hourly check.
- The Agenda admin page (owners and editors) shows the sessions by day and room, with a button per day, breaks across all rooms and rooms missing from the settings flagged.
- Lists clashes: two sessions in one room at once, or a speaker in two places at once. Back-to-back sessions are fine.
- Says how many sessions have no day or time yet, and warns while the time zone is still UTC.
- Creates the tables for the call for proposals, review and decisions. Later 0.1 versions add personal agendas, the call for proposals, review and decisions.
- The public agenda on `/agenda`: by day, room and track, a list on phones, no JavaScript needed.
- Calendar files for the whole agenda and for each session, at `/p/agenda/agenda.ics` and `/p/agenda/session/<slug>.ics`.
- Session and speaker page blocks, and the `sessions` source for theme bands.
- Search engine data: Event with performers, dates and room, linked to the main event.
