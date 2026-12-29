# courses kit

A small online school on your own site: courses, lessons that only enrolled students can open, sign-in by email, Stripe checkout, progress tracking and certificates. It installs three plugins and the `kazahana` theme, adds a Courses and a Lessons content type, 11 pages and two menus. Plugin details:
[members](../../plugins/members/README.md),
[share-buttons](../../plugins/share-buttons/README.md),
[popups](../../plugins/popups/README.md).

It needs `members` 0.1.10 or newer (the first release with courses) and `kazahana` 1.6.0 or newer (the first release with the course and lesson layouts). The kit needs the core feature `content.access` and `sdk ^0.33`; an older Hatamoto refuses it.

## What it creates

- Content types Courses (`course`) and Lessons (`lesson`). They are the types the `members` plugin reads, copied from its course contract. Do not edit them in the kit. The course list is the archive at `/courses`; the kit has no page at that path on purpose, because a page there would hide the list.
- 11 pages:
  - Home, the homepage, with a headline and a button to `/courses`.
  - Sign in, Welcome, Account and Enrol: one per path the `members` plugin serves (`/signin`, `/welcome`, `/account`, `/enrol`). Each holds the section the plugin fills, with a short intro above it.
  - About and FAQ, with starter text and six questions you edit.
  - Terms of sale, Refund policy, Privacy and Contact, which say what to write. Replace them before you publish.
  - Every page except Home opens with its title as the page heading.
- Header menu: Courses, About, FAQ, Your account. Footer menu: Terms of sale, Refund policy, Privacy, Contact.
- Comments on lessons (public).
- The plugins `members`, `share-buttons` and `popups`, and the `kazahana` theme, from the registry.

Not included: sample courses or lessons, prices, instructors or legal texts. Sample content for a demo site comes with the courses site type, not with the kit.

## What the owner ticks on the review screen

- `members`: `client.key`, which limits sign-in requests per visitor address and keeps keyed hashes only. Without it there is no per-visitor-address limit; the per-email limits still apply.
- Use Home as the homepage.
- Make `kazahana` the active theme (a fresh site does this by itself).
- Comments on lessons. The review screen shows two comment warnings, and the apply refuses comments on a site that has no public address yet.

## Permissions

`grant: "all"` covers all three plugins. Every permission the review screen marks "Handle with care" stays a separate tick.

`popups` declares `site.scripts`. That is your own tick: nothing in the kit grants it. With the tick, `popups` can show a bar on your public pages, for example a line about a new course. The kit adds no campaign. Without it no bar shows and nothing else breaks.

`members` adds no script to your public pages.

## After applying

Nothing is charged until your Stripe keys are in (step 1) and a paid offer is synced (step 3). Sign-in links go out through the site's own mail, so set the mail sender first (step 4).

1. Open Members > Settings. Paste a Stripe restricted key (test mode first) with write access to Products, Prices, Checkout Sessions, Refunds and the Customer portal, and the webhook signing secret.
2. In Stripe, add the webhook endpoint `https://<your site>/p/members/hooks/stripe` with the events listed in the `members` README (Stripe setup), including `charge.refunded` and `checkout.session.expired`.
3. Make an offer for each paid course in Members > Courses > Offers (price and currency) and sync it. Until then buyers see "Enrolment opens soon". Turn on Stripe Tax if you collect tax.
4. Pick the mail sender under Settings > Email.
5. Write the Terms of sale, Refund policy and Privacy pages and have a lawyer check them. The terms need the withdrawal wording for consumers.
6. Set the EU waiver option in Members > Settings (the unticked box before a paid checkout).
7. Add an instructor as a `person` entry for each teacher, then create your first course.
8. Add a cover image to each course, and captions and transcripts to every video.
9. If you host video, pick a video host that can restrict playback to your domain.
10. Add a contact form under Forms and place it on Contact.
11. Tick `site.scripts` for `popups` if you want a bar (see Permissions).

How the course side works:

- Courses switch on by themselves once you publish a course. The setting is Members > Settings > Courses: Auto (the default), On or Off.
- Lock each lesson that is not a free preview: in the lesson, under "Who can read this", pick "Students of <course>". Members > Courses warns about lessons that are still open. Locking by hand is needed until `members` can do it on save.
- A lesson slug is `<course-slug>-<lesson-slug>`, for example `intro-to-baking-first-loaf`.
- Certificates are checked at `/p/members/verify`.
- The kit has no plans page. To sell a membership next to the courses, add plans and a `/subscribe` page later in Members.
- Mailing lists are the ones `members` keeps (Members > Emails). Course emails do not add a student to a list.
- Lesson comments are public. People who comment sign in separately from students.

## Applying on a site that already runs members

Update `members` to 0.1.10 or newer and `kazahana` to 1.6.0 or newer first. Existing members, plans, posts and lists stay as they are. A page with the same slug (`signin`, `welcome`, `account`, `enrol`) and a menu location that already holds a menu are kept, because a kit only adds. Add "Courses" (`/courses`) to your header menu by hand.

## Data kept

All of it by `members`, in the plugin's own database. The `members` README lists each field, its reason and its retention; it wins if a number differs from anything here. Card data stays at Stripe: the site never receives, stores or logs it.

## Updating an existing site

Update the plugins and the theme first, then apply the kit again. Pages and menus that already exist are kept as they are: new pages are created, and new menu items go in by hand.

## Apply

```
hatamoto kit apply courses --accept-comment-warnings      # fresh site
hatamoto kit apply courses --accept-comment-warnings --activate-theme --homepage    # existing site
hmctl site create <slug> --domain learn.example.com --kit courses
```

Comments go on only with `--accept-comment-warnings` and a site address. Without the flag the kit applies and says `comments left off`. Add `--dry-run` to print the steps and change nothing.
