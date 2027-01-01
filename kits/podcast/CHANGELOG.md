# Changelog

## 0.1.4

Form fields that hold a name, email address, phone number, organisation or address now carry an explicit autofill token, so browsers and password managers fill them. The kit now requires Hatamoto v1.5.12 or later (`forms.autocomplete`); an older core refuses it with a clear message. No page, content type or menu changes.

## 0.1.3

Now accepts `members` 0.5 (the range is `>=0.4.2 <1.0.0`). The README names the new `client.key` tick. No page, form or menu changes.

## 0.1.2

Requires members 0.4.2 and kazahana 1.9.1: feed and JSON-LD fixes, a site address and tier fixes in members, and the episode player, transcript anchor and form contrast fixes in the theme.

## 0.1.1

Episodes open in the post editor: show notes (sent to podcast apps as the episode description), a
featured image for the episode art, and who can listen (everyone, members or paid supporters).
The Guests field says what to paste. Home, Listen, About, Advertise and Be a guest ship with real
text instead of placeholders, and the Home sign-up box asks for new episodes. With the post editor, the episode's own fields (audio, duration, guests, transcript, feed fields) are
under More actions > Details, and an episode needs audio set there before publishing. The README says
what an existing site must add by hand, including the 0.1.0 episode type. On a 0.1.0 site, existing
pages keep their old bracketed placeholders and episodes saved earlier have no show notes.

## 0.1.0

First release. Episodes at /episodes with audio, show notes, guests and a transcript; guest pages at
/guests; a Listen page with app links and the podcast feed (/p/members/podcast.xml); a Support page with
supporter plans and tips; Advertise and Be a guest forms. Comments are open on episodes.
Needs Hatamoto with SDK 0.32 or newer (content.access and kit.forms), members 0.3.0 or newer and
kazahana 1.3 or newer.

Release note: the kazahana podcast sections (episode_hero, episode_list, listen_links) are not in a released
kazahana yet (kazahana-podcast). Raise the kit's kazahana range to the release that ships them before
releasing the kit.
