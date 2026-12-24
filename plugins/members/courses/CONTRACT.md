# Members courses contract

Canonical names for the course additions to the `members` plugin, for the site type, the theme and the kit that build against them. Names only: no course code exists yet. Later releases may append; never rename or renumber.

The phase column names the members release part that ships each item: `members-courses` (courses, enrolment, gating), `members-learn` (lessons, progress), `members-paid` (offers, Stripe), `members-finish` (certificates, overview, keep rules). "members today" is the exact name already in `plugins/members` (reused as is); `—` marks a new name. Every new name was checked absent from `plugins/members` on main (a search of the whole folder, plus the `page_query` manifest keys and the event and mail kinds).

Nothing in this folder is packaged: `scripts/build-plugin.sh` copies only `migrations ui assets partials sections schemas widgets` from the plugin root, so `courses/` never ships in the `.hmp`.

## 1. Plugin

| Name | Value | Phase | members today | Notes |
|---|---|---|---|---|
| name | `members` | all | `members` | no new plugin; courses extend members |
| `sdk` | `^0.33` | all | `^0.33` | course phases need nothing above it (`page_path_prefixes` needs 0.27, `entities.filter` 0.23) |
| version | `0.1.x` | all | `0.1.6` | each phase is its own patch release: members-courses takes the next patch after the maximum of the last tag and main (`0.1.7` today), each later phase the next one; never 0.2.0 (the publisher kit pins `members ^0.1`); see section 21 |
| description | "Members, paid tiers, courses and newsletters: email sign-in, Stripe subscriptions and course sales, gated posts and lessons, certificates, import, dashboard." | members-courses | — | 157 characters, no `"` `\` `\|` `&`; today's text lacks courses |
| UI title | `Members` | all | `Members` | unchanged |

## 2. Switch

| Name | Value | Phase | members today | Notes |
|---|---|---|---|---|
| `courses_enabled` | setting, enum `auto` \| `on` \| `off`, default `auto` | members-courses | — | `auto` is on once the site has a published entry of type `course` (kept in `course_map` by the `entity.published` hook, with a one-time `entities.list` check while the map is empty); `on` and `off` are the owner's override |
| while off | behaviour | members-courses | — | every course path returns after one settings read (cached per call; `auto` also reads `course_map`) and before any other host call (`render.page` on `/courses/`, `/enrol`, `/certificate`); the `courses` builder source answers no items; course routes answer 404; the Courses tab is hidden; `access_options` lists no course items; `accessCheck` behaves exactly as 0.1.6 |

A kit cannot set a plugin setting (`plugins[]` carries only `name`, `range`, `grant`), so the site type turns courses on through its upfront question "Courses on".

## 3. Permissions

| Name | Value | Phase | members today | Notes |
|---|---|---|---|---|
| `db`, `kv`, `settings`, `mail.send`, `entities.read`, `terms.read`, `http.fetch`, `builder.data`, `log` | permissions | — | all nine held | no change |
| `entities.filter` | permission | members-courses, later release | — | **not in the first members-courses release.** The manifest `permissions` list is one list for every install, so the permission cannot depend on the site type's question "Lesson lock": it is listed for all members sites from the release that adds it, and newly asking for it makes the update ask every owner to confirm and clears the grants (PLUGIN_API, 0.23). That release is a later `members-courses` follow-up with its own owner-confirmed release; reason in README: "sets each lesson's access from its preview tick when it is saved". "Lesson lock" only switches the hook's behaviour once the permission is there. Open owner decision: when to ship it (decision rule: the most reversible choice, so manual lock first) |
| `allowed_hosts` | none new | — | `api.stripe.com` and the mail provider hosts | Stripe Checkout and refunds use the host already allowed |
| `request_headers` | none new | — | `stripe-signature` | |
| `cookies` | none new | — | `s`, `ref`, `sent` | the browser name of the session cookie is `hmp_members_s` |

## 4. Reused as is

| Name | Value | Phase | members today | Notes |
|---|---|---|---|---|
| session cookie | `s` | — | `s` | 30 days sliding, never a course concern |
| sign-in | `POST /signin` | — | `POST /signin` | token 15 minutes, hash only |
| verify | `GET /verify`, `POST /verify` | — | `GET /verify` | |
| sign-out | `POST /signout` | — | `POST /signout` | |
| export | `GET /export/me` | — | `GET /export/me` | course data joins it (members-finish) |
| Stripe webhook | `POST /hooks/stripe` | — | `POST /hooks/stripe` | header `stripe-signature`, table `stripe_events` |
| checkout | `POST /checkout` | — | `POST /checkout` | the subscription branch; the course branch is new (section 16) |
| settings | `stripe_secret_key`, `stripe_webhook_secret` | — | `stripe_secret_key` | write-only; no new write-only setting |
| Stripe test | `POST /admin/stripe/test` | — | `POST /admin/stripe/test` | |
| comp | `POST /admin/members/{id}/comp` | — | `POST /admin/members/{id}/comp` | |
| member list | `GET /admin/members.csv` | — | `GET /admin/members.csv` | course columns join it (members-finish) |
| member delete | `POST /admin/members/{id}/delete` | — | `POST /admin/members/{id}/delete` | the student's own deletion path; no new delete route |
| cron | `prune` 1h, `send` 1m, `snapshot` 1h | — | `prune` | |
| builder source | `access_options` | — | `access_options` | |
| sections | `members_signin`, `members_welcome`, `members_account`, `members_gate` | — | `members_gate` | the last two grow course cases (section 14) |
| tables | `members`, `sessions`, `events`, `consents`, `stripe_events`, `tiers` | — | `stripe_events` | |

## 5. Page paths

| Name | Value | Phase | members today | Notes |
|---|---|---|---|---|
| `/subscribe`, `/signin`, `/welcome`, `/account` | page paths | — | `/signin` | 4 today |
| `/enrol` | page path | members-courses | — | the enrol page (free) and the order form (paid, members-paid) |
| `/certificate` | page path | members-finish | — | the printable certificate, `?c=<code>` |
| `page_path_prefixes` | `["/courses/"]` | members-courses | — | course and lesson pages, uncached and private. The archive `/courses` itself is not under the prefix and stays cached; catalogue prices come from the `courses` builder source. A site whose own URLs start with `/courses/` gets those pages uncached (README says so); the filter returns at once while `courses_enabled` is off |

`page_paths` count: 4 today + 2 new = 6 of 16.

## 6. `page_query`

| Name | Value | Phase | members today | Notes |
|---|---|---|---|---|
| `from`, `join`, `sent`, `e`, `t`, `session_id`, `claim` | query keys | — | `session_id` | 7 today |
| `course` | query key | members-courses | — | course key on `/enrol` |
| `offer` | query key | members-paid | — | offer id on `/enrol` |
| `c` | query key | members-finish | — | certificate code on `/certificate` |

`page_query` count: 7 today + 3 new = 10 of 16. The lesson to open after sign-in travels in the existing `from` (`/signin?from=<path>`, members' own return path), so no `next` key.

## 7. Access rule

| Name | Value | Phase | members today | Notes |
|---|---|---|---|---|
| lesson access | `access: {level: "tiers", tiers: ["enrolled"]}` | members-courses | — | on every non-preview lesson; a preview lesson carries no access (public). In the first phase the lock is manual: the editor picks "Enrolled students" in "Who can read this", and the seed writes the same `access`; automatic lock is OFF. Once `entities.filter` ships (section 3), the upfront question "Lesson lock" decides whether `entity.before_save` (schema `lesson` only) writes this from the `preview` field. Changesets and the seed skip `before_save`: the site-type seed writes the same `access` |
| tier slug | `enrolled` | members-courses | — | fixed; passes `tierSlugRe`; only meaningful on schema `lesson` |
| `accessCheck` case | when `c.Entity.SchemaSlug == "lesson"`, required level `tiers` and `tiers` contains `enrolled` | members-courses | `accessCheck` | session, then member; `entities.get {id}` gives `parent_id`; `course_map` gives the course; granted when an active row exists in `course_enrolments` (one indexed query on `(member_id, course_id)`). Otherwise `paidGrant` decides the other slugs in the list, so an owner tier listed beside `enrolled` still grants |
| other schemas | `enrolled` is an ordinary tier slug | — | — | an owner tier called `enrolled` keeps its meaning. `enrolled` on a lesson with no course parent means any active enrolment |
| `access_options` | "Students of this lesson's course" (`tiers: ["enrolled"]`) and one item per course (`tiers: ["course-<key>"]`) | members-courses | `access_options` | key fixed in `course_map` when the course is first seen and kept when its slug changes; must pass `tierSlugRe` (at most 40 characters). Members' own items stay first and unchanged; course items are cut first at the 48 cap |

**Lesson slugs are unique per site.** Core serves a `/courses/{parent}/{slug}` URL by looking the entry up by slug only, so a slug repeated under two courses serves only under the course of its oldest row (section 22, A2). Until that is fixed in core, every lesson slug is prefixed with its course slug: `<course-slug>-<lesson-slug>`, for example course `basics` and lesson `welcome` give slug `basics-welcome` at `/courses/basics/basics-welcome`. The URL pattern stays `/courses/{parent}/{slug}`. Where the rule is applied:

- the invariant is the check: a lesson slug must not equal another lesson's slug (`entities.list`, schema `lesson`). The prefix only makes that likely; it does not guarantee it (course `web` with lesson `design-intro` and course `web-design` with lesson `intro` both give `web-design-intro`), so the check decides and refuses to prefix into a duplicate;
- the prefix is idempotent and defined against `course_map`: the course slug at first sight, kept when the course is renamed. A slug that already starts with `<that slug>-` is left alone. A slug rewrite never happens on a published lesson;
- the site-type seed and the kit pages write the prefixed slug and run the same check;
- `entity.before_save` for schema `lesson`, once it ships and "Lesson lock" is "Automatic on save", applies the check and the prefix to a draft only. The draft carries no parent (`EntityDraft` has none), so it finds the course through `entities.get {id}` and `course_map`; on `create` there is no id yet, so the editor or the seed supplies the prefixed slug and the first `update` completes it, if the lesson is still a draft;
- access never depends on the slug: the check uses the entry id and `parent_id`.

The rule is to be relaxed, not kept, once core looks the entry up by parent as well; the `<course-slug>-` prefix is then optional and existing prefixed slugs keep working.

## 8. Public routes

All under `/p/members<path>`, `public: true`. Like members' own signed-in forms, `POST /enrol` (when a session exists), `/complete`, `/withdraw` and `/account/name` require the form field `csrf`, the session's token compared with `ctEq`; the content key `csrf` of the section carries it (section 14). A signed-out `/enrol` has no session and no token.

| Name | Value | Phase | members today | Notes |
|---|---|---|---|---|
| enrol | `POST /enrol` | members-courses | — | free enrol; the paid branch hands over to Checkout (members-paid) |
| complete | `POST /complete` | members-learn | — | Mark complete |
| withdraw | `POST /withdraw` | members-paid | — | withdrawal inside the 14 day period |
| name | `POST /account/name` | members-finish | — | the name printed on the certificate |

## 9. Admin

A Courses tab in the members `ui` (roles owner and editor, as members today), hidden while `courses_enabled` is off. Sub-views: Overview, Courses, Students, Orders. Owner and editor: Overview, Courses (read, open or close), Students (progress, enrol by hand, revoke). Owner only: offers and prices, refunds, settings.

| Name | Value | Phase | members today | Notes |
|---|---|---|---|---|
| `GET /admin/courses` | route | members-courses | — | |
| `POST /admin/courses/{id}` | route | members-courses | — | open or close |
| `GET /admin/courses/students` | route | members-courses | — | |
| `POST /admin/courses/enrol` | route | members-courses | — | enrol by hand |
| `POST /admin/courses/enrolments/{id}/revoke` | route | members-courses | — | |
| `GET /admin/courses/offers`, `POST /admin/courses/offers` | routes | members-paid | — | owner only |
| `POST /admin/courses/offers/{id}/sync` | route | members-paid | — | Stripe product and price |
| `GET /admin/courses/orders` | route | members-paid | — | |
| `POST /admin/courses/orders/{id}/refund` | route | members-paid | — | owner only |
| `GET /admin/courses/overview` | route | members-finish | — | |
| admin script | `ui/courses.js`, `ui/courses_test.js` | members-courses | — | beside `ui/tiers.js` |

## 10. Settings

| Name | Value | Phase | members today | Notes |
|---|---|---|---|---|
| `courses_enabled` | enum `auto`, default `auto` | members-courses | — | section 2 |
| `eu_waiver` | boolean, default true | members-paid | — | the waiver tick on the order form |
| `stripe_tax` | boolean, default false | members-paid | — | `automatic_tax` on Checkout |
| `order_retention_years` | integer 1-10, default 7 | members-finish | — | |
| `certificate_rule` | enum per upfront question "Cert rule" | members-finish | — | |
| `certificate_issuer` | text, default the site name | members-finish | — | |

Currency is per offer (`course_offers.currency`, as `tiers.currency`). Sessions and tokens keep members' constants. The withdrawal period is 14 days, fixed.

## 11. Migrations and tables

Append only; one file per phase so `-learn` and `-paid` never collide. Numbers follow the highest file on main today (`007_send_checks.sql`); they are re-checked when the part takes the `plugins/members` lock.

| Name | Value | Phase | members today | Notes |
|---|---|---|---|---|
| `008_courses.sql` | file | members-courses | — | `course_map` (entity id, key, slug, title, open); `course_enrolments` (member_id FK cascade, course_id, source `comp` \| `free` \| `order`, order id, starts_at, ends_at, revoked_at; index `(member_id, course_id)`); re-creates the CHECKs with the full union (below), which adds `enrol` to `events.kind` and `enrol` to `consents.how` (free enrolment records `how='enrol'`) |
| `009_course_learn.sql` | file | members-learn | — | `course_progress` (member_id, lesson entity id, course_id, completed_at; unique `(member_id, lesson)`); re-creates the CHECKs with the full union |
| `010_course_paid.sql` | file | members-paid | — | `course_offers` (kind `course` \| `bundle`, courses, amount, currency, Stripe product and price ids, open); `course_orders` (member_id nullable, Stripe session and payment intent ids, amount, currency, tax, status, waiver_at, withdrawn_at, refunded_at); re-creates the CHECKs with the full union |
| `011_course_finish.sql` | file | members-finish | — | `course_certificates` (code unique, member_id, course_id, name as issued, issued_at); re-creates the CHECKs with the full union |

`-learn` and `-paid` take 009 and 010 in this order whichever merges first. Plugin migrations may run out of order (goose `WithAllowOutofOrder`), and a CHECK change is a drop and re-create, so each of 008 to 011 re-creates `events_kind_check` and `consents_how_check` with the full union, whatever phase it belongs to: `events.kind` is today's ten (`signup`, `confirmed`, `signin`, `signout`, `prefs`, `saved`, `unsaved`, `export`, `comp`, `labels`) plus `enrol`, `complete`, `withdraw`, `refund`, `certificate`; `consents.how` is `form`, `admin`, `import`, `checkout`, `enrol`. The order then does not matter. Every new table starts with `course_`. `stripe_events` is reused for idempotency.

## 12. Cron

None new. `prune` (finish) gets keep rules: never delete a member with a live enrolment, an order inside `order_retention_years`, or a certificate; an order is unlinked (member_id null, email gone) when its member is deleted.

## 13. Hooks

| Name | Value | Phase | members today | Notes |
|---|---|---|---|---|
| `access.check` | grows the `enrolled` case | members-courses | `access.check` | section 7 |
| `access.gate` | grows the `enrolled` case | members-courses | `access.gate` (`accessGate`) | core builds the gate content (`entity_id`, `level`, `tiers`, `remainder_minutes`) and merges the `access.gate` answer (`plans`, `signed_in`, `viewer_plan`, `checkout_action`, `signup_action`); the plugin cannot add other keys. When `level` is `tiers` and `tiers` contains `enrolled`, the answer is one plan per course offer of the lesson's course, id `course-<key>` (the `course_map` key), `name` the course title, `free` true for a free course, `summary` the price text or "Free", `features` the lessons count, and `checkout_action` and `signup_action` both `/p/members/enrol`; no subscription plans are offered on an `enrolled` lesson. When `tiers` lacks `enrolled`, or the course or its offer is unknown, the input is returned unchanged (today's behaviour). Members' existing answer is not changed for other requirements |
| `render.page` | grows course cases | members-courses | `render.page` | appends blocks on `/courses/` paths and fills `/enrol`, `/certificate` |
| `builder.data` | grows the `courses` source | members-courses | `builder.data` | |
| `entity.before_save` | schema `lesson` only | later release (with `entities.filter`, section 3) | — | not in the first phase; only with "Lesson lock" automatic; writes `access` from `preview` and applies the slug prefix (section 7); never refuses a save, on error leaves the draft and logs |
| `entity.published`, `entity.updated`, `entity.deleted` | keep `course_map` in step for schema `course` | members-courses | `entity.published` | members already handles these for newsletters; course code returns at once for other schemas |
| `jsonld.enrich` | course pages | members-finish | — | |

## 14. Sections

Parameters are exactly the `content` keys the skeleton in the Markup appendix reads; `course_key` is always the course key (`course_map`) and `course_title` always its title.

| Name | Value | Phase | members today | Notes |
|---|---|---|---|---|
| `members_course_outline` | modules and lessons list | members-courses | — | `modules` |
| `members_course_enrol` | price card, or the enrolled card | members-courses | — | `course_key`, `price`, `lessons`; or `enrolled`, `title`, `start_url`, `start_label` |
| `members_course_player` | outline rail, prev/next, Mark complete | members-learn | — | `modules`, `progress`, `lesson`, `prev`, `next`, `csrf` |
| `members_course_catalogue` | course list | members-courses | — | `items` from the `courses` source |
| `members_course_enrol_form` | the `/enrol` page | members-courses | — | `course_key`, `offer`, `price`, `notice`, `waiver`, `csrf` |
| `members_certificate` | the certificate | members-finish | — | `name`, `course_title`, `issuer`, `issued_at`, `code` |
| `members_gate` | gains an `enrolled` branch | members-courses | `members_gate` | reads only what core supplies: `level`, `tiers` and the `plans` of the `access.gate` answer (section 13); shows each plan's name, lessons count and price text or "Free", an Enrol now link, sign in |
| `members_account` | gains a My courses block | members-learn | `members_account` | `state` member plus a `courses` list (`csrf` is already a key of the section); themes that override `members_account` do not show it (README) |

Kit pages carry `content` plus one `members_*` block. On course and lesson pages the plugin appends its blocks with `render.page`; a block of type `members_course_outline` or `members_course_enrol` already in the page marks where it goes, otherwise they go after the body. Course pages stay section-built.

## 15. Builder sources

| Name | Value | Phase | members today | Notes |
|---|---|---|---|---|
| `courses` | source, kind `items`, param `course` | members-courses | — | items: title, url, cover, level, length, price text, "Free", lessons count |
| `access_options` | source | — | `access_options` | grows the course items (section 7) |

## 16. Stripe

A course branch beside the subscription one.

| Name | Value | Phase | members today | Notes |
|---|---|---|---|---|
| Checkout mode | `payment` | members-paid | — | `allow_promotion_codes`; `automatic_tax` when `stripe_tax` |
| metadata `hm_course_order` | order id | members-paid | — | |
| metadata `hm_course_offer` | offer id | members-paid | — | members uses `hm_tier`, `hm_interval` |
| webhook events | `checkout.session.completed`, `checkout.session.expired` (mode `payment`, with `hm_course_order`), `charge.refunded` | members-paid | `POST /hooks/stripe` | idempotent by event id in `stripe_events`; a refund before the completion event never grants |
| `Idempotency-Key` | `hm-course-<kind>-<id>` | members-paid | `Idempotency-Key` | outgoing calls |
| return | `/welcome?session_id=` | members-paid | `session_id` | learns the payment branch: a new payer is signed in at once; an existing address gets a claim-style link, members' rule |

## 17. Mail kinds

| Name | Value | Phase | members today | Notes |
|---|---|---|---|---|
| `course_welcome_free` | mail kind | members-courses | — | |
| `course_receipt` | mail kind | members-paid | — | waiver record or withdrawal deadline |
| `course_withdrawal_ack` | mail kind | members-paid | — | |
| `course_refund` | mail kind | members-paid | — | |
| `course_completion` | mail kind | members-finish | — | certificate link |

Sign-in mails are members' own. Event kinds added to `events.kind`: `enrol`, `complete`, `certificate`, `withdraw`, `refund`.

## 18. CSS hooks

The theme styles only these; skeletons are in the Markup appendix. Members uses `.hm-mb` and `.hm-members-gate`; course hooks use `.hm-crs`.

`.hm-crs`, `.hm-crs-outline`, `.hm-crs-outline__module`, `.hm-crs-outline__item` (modifiers `--done`, `--current`, `--locked`, `--preview`), `.hm-crs-player`, `.hm-crs-player__nav`, `.hm-crs-complete`, `.hm-crs-gate` (inside `.hm-members-gate`), `.hm-crs-price`, `.hm-crs-price__amount`, `.hm-crs-enrol`, `.hm-crs-steps`, `.hm-crs-waiver`, `.hm-crs-account`, `.hm-crs-progress`, `.hm-crs-continue`, `.hm-crs-certificate` (with print rules), `.hm-crs-notice`, `.hm-crs-btn` (the button of the enrol card, the enrol form and the gate branch; `.hm-gate-btn` is styled only inside `.hm-members-gate`).

## 19. Schemas

Two content types, copied byte for byte by the kit and the site type from `schemas/course.json` and `schemas/lesson.json`; the appendices below equal those files.

| Name | Value | Phase | members today | Notes |
|---|---|---|---|---|
| `course` | `/courses/{slug}`, archive `/courses`, `schema_org_type` `Course`, `author_from` `instructor` | members-courses | — | `instructor` is the slug of a core `person` entry (core has no entry-reference field kind) |
| `lesson` | `/courses/{parent}/{slug}`, `editor` `post` | members-courses | — | core refuses `editor: post` without a string property `content`, so `lesson` declares it. Comments are left unset: the upfront question "Discussion" decides. The parent is a `course` entry (cross-type parent). The slug follows section 7 |

## 20. Renamed

None. Members names are not renamed; later releases append and never renumber.

## 21. Version

| Name | Value | Notes |
|---|---|---|
| members-courses version | `0.1.7` | next after the maximum of the last tag and the version on main; members-learn, members-paid and members-finish take the next patch each, in merge order, all `0.1.x` |
| last tag | `members/v0.1.5` | `git ls-remote --tags origin 'members/v*'` |
| main today | `0.1.6` | `git show origin/main:plugins/members/plugin.json \| jq -r .version`; not yet tagged |
| migrations | `008` to `011` | `git ls-tree --name-only origin/main plugins/members/migrations/` ends at `007_send_checks.sql` |

Re-check all four at lock time: if `0.1.6` is never released alone, members-courses may take it and the later phases shift down by one.

## 22. Checks

Run on a fresh local site: core built from source at tag `backend/v1.5.10` plus 240 commits (`703fa29cb`), members `0.1.6` from main loaded as a development copy (members on main unchanged; a patched scratch copy with a probe added to the manifest, `render.page` and `access.check`; core unpatched. an unpatched run of members on its own was not done). The two content types were applied from `schemas/*.json`.

| Check | Result | Behaviour |
|---|---|---|
| A2 cross-type child URL and order | BLOCKED (core gap) | A lesson with `parent_id` set to a `course` entry is created (201) and served at `/courses/<course>/<lesson>` (200); two lessons with the same slug under two courses are both created. But only the one under the course of the oldest row serves: `/courses/<second-course>/<shared-slug>` is 404. `resolveEntity` (`backend/internal/server/public_resolve.go`) loads the entry by slug only for a `{parent}` pattern through `GetPublishedBySlugAndSchemas` (`backend/internal/entity/public_repository.go`, `ORDER BY locale, created_at, id LIMIT 1`) and then rejects it when that one row's parent differs; the second row is never a candidate. Unique lesson slugs serve fine. Reorder passes: moving a lesson (`position`, the call behind the admin Reorder page) renumbers only the siblings of the same parent, 1-based. Consequence: the binding slug rule in section 7 |
| A3 plugin blocks on a gated post-editor entry | PASS | With `page_path_prefixes: ["/courses/"]` a block appended by `render.page` is in the HTML of a gated lesson for a visitor with no session, with another cookie (teaser only) and with a harness-granted cookie (teaser and body; not a members session) |
| A4 `access.check` finds the course | PASS | In `access.check` the entry is `schema_slug=lesson` and `entities.get {id}` returns `parent_id` of the course |

Core files of the A2 gap: `backend/internal/server/public_resolve.go` (`resolveEntity`) and `backend/internal/entity/public_repository.go` (`GetPublishedBySlugAndSchemas`). Observation: with the probe's gate answer refused (no plan), core fell open to the plain gate; it did not stop drawing the gate section. The `enrolled` gate branch, with its `access.gate` answer (section 13), is checked when built.

## Journey table

Every step of the four student journeys (A browse, B enrol, C learn and finish, D hit a locked lesson) and the owner screens. Tables are the `course_` tables of section 11 and the reused `members` ones.

| Journey | Step | Page | Route | Section | Table |
|---|---|---|---|---|---|
| A | See the course page | `/courses/{slug}` | `GET` page | `members_course_enrol`, `members_course_outline` | `course_map` |
| A | Open a free preview lesson | `/courses/{parent}/{slug}` | `GET` page | `members_course_player` | `course_map` |
| A | Read the outline | `/courses/{slug}` | `GET` page | `members_course_outline` | `course_map` |
| A | See the price card | `/courses/{slug}` | `GET` page | `members_course_enrol` | `course_offers` |
| A | Browse the catalogue | `/courses` | `GET` page | `members_course_catalogue` | `course_map`, `course_offers` |
| B | Open the enrol form and tick the waiver | `/enrol?course=` or `?offer=` | `GET` page | `members_course_enrol_form` | `course_offers` |
| B | Enrol in a free course | `/enrol` | `POST /p/members/enrol` | `members_course_enrol_form` | `course_enrolments`, `consents`, `events` |
| B | Pay through Stripe Checkout | Stripe, then `/welcome?session_id=` | `POST /p/members/checkout`, `POST /p/members/hooks/stripe` | `members_welcome` | `course_orders`, `course_enrolments`, `stripe_events` |
| B | Land signed in after paying | `/welcome?session_id=` | `GET` page | `members_welcome` | `sessions`, `course_orders` |
| B | Withdraw inside 14 days | `/account` | `POST /p/members/withdraw` | `members_account` | `course_orders`, `events` |
| C | See My courses and Continue | `/account` | `GET` page | `members_account` | `course_enrolments`, `course_progress` |
| C | Read a lesson with outline, previous and next | `/courses/{parent}/{slug}` | `GET` page | `members_course_player` | `course_progress` |
| C | Mark a lesson complete | `/courses/{parent}/{slug}` | `POST /p/members/complete` | `members_course_player` | `course_progress`, `events` |
| C | Set the name for the certificate | `/account` | `POST /p/members/account/name` | `members_account` | `members` |
| C | Open the certificate | `/certificate?c=` | `GET` page | `members_certificate` | `course_certificates` |
| D | Meet a locked lesson (teaser) | `/courses/{parent}/{slug}` | `GET` page | `members_gate` | `course_enrolments` |
| D | Read the `enrolled` gate and enrol or sign in | `/courses/{parent}/{slug}` | `GET` page, then `/enrol` or `/signin` | `members_gate` | `course_map`, `course_offers` |
| Owner | Courses list and New offer | Members, Courses tab | `GET /admin/courses`, `GET\|POST /admin/courses/offers` | | `course_map`, `course_offers` |
| Owner | Per-course Overview | Members, Courses tab | `GET /admin/courses/overview` | | `course_enrolments`, `course_progress` |
| Owner | Students: progress, enrol by hand, revoke | Members, Courses tab | `GET /admin/courses/students`, `POST /admin/courses/enrol`, `POST /admin/courses/enrolments/{id}/revoke` | | `course_enrolments`, `course_progress` |
| Owner | Orders and refund | Members, Courses tab | `GET /admin/courses/orders`, `POST /admin/courses/orders/{id}/refund` | | `course_orders` |
| Owner | Course settings | Members, Courses tab | `POST /admin/courses/{id}` | | `course_map` |

## Appendix: markup

Skeletons the theme styles before the plugin code exists. They use only the classes of section 18 and, inside the gate, members' `.hm-members-gate` and `.hm-gate-title`. Each section is `{{define "section-<type>"}}...{{end}}`, as members' own sections.

### members_course_outline

```html
{{define "section-members_course_outline"}}<nav class="hm-crs hm-crs-outline" aria-label="Course outline">
{{range .Content.modules}}<section class="hm-crs-outline__module">
<h3>{{.title}}</h3>
<ol>{{range .lessons}}<li class="hm-crs-outline__item{{if .done}} hm-crs-outline__item--done{{end}}{{if .current}} hm-crs-outline__item--current{{end}}{{if .locked}} hm-crs-outline__item--locked{{end}}{{if .preview}} hm-crs-outline__item--preview{{end}}"><a href="{{.url}}">{{.title}}</a></li>{{end}}</ol>
</section>{{end}}
</nav>{{end}}
```

### members_course_enrol

```html
{{define "section-members_course_enrol"}}<aside class="hm-crs hm-crs-enrol">
{{if .Content.enrolled}}<p class="hm-crs-progress">You are enrolled in {{.Content.title}}</p>
<a class="hm-crs-btn" href="{{.Content.start_url}}">{{.Content.start_label}}</a>
{{else}}<div class="hm-crs-price"><span class="hm-crs-price__amount">{{.Content.price}}</span></div>
<p class="hm-crs-progress">{{.Content.lessons}} lessons</p>
<a class="hm-crs-btn" href="/enrol?course={{.Content.course_key}}">Enrol now</a>
{{end}}</aside>{{end}}
```

The block has two shapes. A signed-in student who has just enrolled (`/courses/{slug}?from=enrol`) gets the enrolled card: `enrolled` is true, `title` is the course title, `start_url` and `start_label` are the link to start (or to go back to the course). That card has no `price`, `lessons` or `course_key`. Every other viewer gets the price card.

### members_course_player

```html
{{define "section-members_course_player"}}<div class="hm-crs hm-crs-player">
{{template "section-members_course_outline" .}}
<div class="hm-crs-player__body">
<p class="hm-crs-progress">{{.Content.progress}}</p>
<form class="hm-crs-complete" method="post" action="/p/members/complete">
<input type="hidden" name="csrf" value="{{.Content.csrf}}">
<input type="hidden" name="lesson" value="{{.Content.lesson}}">
<button type="submit">Mark complete</button>
</form>
<p class="hm-crs-player__nav">{{with .Content.prev}}<a href="{{.}}">Previous</a>{{end}} {{with .Content.next}}<a href="{{.}}">Next</a>{{end}}</p>
</div>
</div>{{end}}
```

### members_course_catalogue

```html
{{define "section-members_course_catalogue"}}<div class="hm-crs">
{{range .Content.items}}<article class="hm-crs-enrol">
<h3><a href="{{.url}}">{{.title}}</a></h3>
<div class="hm-crs-price"><span class="hm-crs-price__amount">{{.price}}</span></div>
<p class="hm-crs-progress">{{.lessons}} lessons</p>
</article>{{end}}
</div>{{end}}
```

### members_course_enrol_form

```html
{{define "section-members_course_enrol_form"}}<form class="hm-crs hm-crs-enrol" method="post" action="/p/members/enrol">
<ol class="hm-crs-steps"><li>Your email</li><li>Confirm</li><li>Start</li></ol>
{{with .Content.csrf}}<input type="hidden" name="csrf" value="{{.}}">{{end}}
<input type="hidden" name="course" value="{{.Content.course_key}}">
{{with .Content.offer}}<input type="hidden" name="offer" value="{{.}}">{{end}}
<label>Your email <input type="email" name="email" required></label>
<div class="hm-crs-price"><span class="hm-crs-price__amount">{{.Content.price}}</span></div>
{{if .Content.waiver}}<label class="hm-crs-waiver"><input type="checkbox" name="waiver" value="1"> I agree the course starts now and I lose the 14 day withdrawal right once I begin.</label>{{end}}
<p class="hm-crs-notice">{{.Content.notice}}</p>
<button type="submit" class="hm-crs-btn">Enrol</button>
</form>{{end}}
```

### members_certificate

```html
{{define "section-members_certificate"}}<article class="hm-crs hm-crs-certificate">
<h1>Certificate of completion</h1>
<p>{{.Content.name}}</p>
<p>{{.Content.course_title}}</p>
<p>{{.Content.issuer}}, {{.Content.issued_at}}</p>
<p class="hm-crs-notice">Code {{.Content.code}}</p>
</article>{{end}}
```

### members_account: My courses block

Added inside `members_account` when `state` is `member` and `courses` is not empty. Any form in the block (for example a withdraw button) carries `<input type="hidden" name="csrf" value="{{.Content.csrf}}">`, as the section's other forms do.

```html
{{if .Content.courses}}<section class="hm-crs hm-crs-account">
<h2>My courses</h2>
{{range .Content.courses}}<div>
<p>{{.title}}</p>
<p class="hm-crs-progress">{{.done}} of {{.total}} lessons</p>
<a class="hm-crs-continue" href="{{.continue_url}}">Continue</a>
</div>{{end}}
</section>{{end}}
```

### members_gate: the `enrolled` branch

Chosen when `.Content.level` is `tiers` and `.Content.tiers` contains `enrolled`. Core never sets `level` to `enrolled`, and the gate content has no course keys: the course comes from the `plans` of the `access.gate` answer (section 13), plan id `course-<key>`, so the link uses the id without its 7-character `course-` prefix. The test goes before the existing `{{if}}` chain of the section, which stays as it is:

```html
{{$enrolled := false}}{{if eq (print .Content.level) "tiers"}}{{range .Content.tiers}}{{if eq . "enrolled"}}{{$enrolled = true}}{{end}}{{end}}{{end}}
```

The branch:

```html
{{else if $enrolled}}<div class="hm-crs-gate">
{{range .Content.plans}}<p class="hm-gate-title">This lesson is part of {{.name}}.</p>
<p>{{range .features}}{{.}}. {{end}}{{.summary}}</p>
<p><a class="hm-crs-btn" href="/enrol?course={{slice .id 7}}">Enrol now</a></p>
{{end}}</div>
```

## Appendix: course schema

```json
{
  "slug": "course",
  "name": "Courses",
  "schema": {
    "type": "object",
    "title": "Course",
    "description": "A course students can enrol in.",
    "properties": {
      "subtitle": {"type": "string", "title": "Subtitle", "x-hm-field": "plaintext"},
      "level": {"type": "string", "title": "Level", "enum": ["Beginner", "Intermediate", "Advanced"]},
      "length_text": {"type": "string", "title": "Length", "x-hm-field": "plaintext"},
      "outcomes": {"type": "array", "title": "What students learn", "items": {"type": "string"}, "x-hm-field": "lines"},
      "audience": {"type": "string", "title": "Who it is for", "x-hm-field": "plaintext"},
      "instructor": {"type": "string", "title": "Instructor", "description": "Slug of a person entry.", "x-hm-field": "plaintext"},
      "cover": {"type": "string", "title": "Cover", "x-hm-field": "image"},
      "order": {"type": "integer", "title": "Order", "minimum": 0}
    },
    "x-hm-order": ["subtitle", "level", "length_text", "outcomes", "audience", "instructor", "cover", "order"]
  },
  "settings": {"url_pattern": "/courses/{slug}", "archive_path": "/courses", "schema_org_type": "Course", "author_from": "instructor", "comments": {"mode": "hidden"}}
}
```

## Appendix: lesson schema

Slug rule and the core gap that causes it: sections 7 and 22. Core refuses `editor: post` without the string property `content`, so it is declared. The settings do not carry the prefix rule: it is applied by the seed, the kit pages and `entity.before_save`, not by the schema; the URL pattern stays `/courses/{parent}/{slug}`. Until core looks a `{parent}` entry up by parent as well, a lesson slug repeated under two courses serves only under the oldest row's course.

```json
{
  "slug": "lesson",
  "name": "Lessons",
  "schema": {
    "type": "object",
    "title": "Lesson",
    "description": "One lesson of a course. Set the course as its parent.",
    "properties": {
      "content": {"type": "string", "title": "Content"},
      "module": {"type": "string", "title": "Module", "x-hm-field": "plaintext"},
      "duration_minutes": {"type": "integer", "title": "Duration (minutes)", "minimum": 1, "maximum": 600},
      "preview": {"type": "boolean", "title": "Free preview", "default": false},
      "summary": {"type": "string", "title": "Summary", "x-hm-field": "plaintext"}
    },
    "x-hm-order": ["content", "module", "duration_minutes", "preview", "summary"]
  },
  "settings": {"url_pattern": "/courses/{parent}/{slug}", "editor": "post"}
}
```
