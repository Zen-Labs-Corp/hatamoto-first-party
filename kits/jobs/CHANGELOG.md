# Changelog

## 0.1.5

Form fields that hold a name, email address, phone number, organisation or address now carry an explicit autofill token, so browsers and password managers fill them. The kit now requires Hatamoto v1.5.12 or later (`forms.autocomplete`); an older core refuses it with a clear message. No page, content type or menu changes.

## 0.1.4

Needs `subscriber-sync` 0.2 or later (range `^0.2`). No page, form or menu changes.

## 0.1.3

Needs Hatamoto 1.5.10 or later and `listings` 0.16.4 or later.

- Candidate privacy and Privacy say that no email the site sends keeps its text in the log, the owner copy included, and that the log keeps a record with a masked address for up to 90 days by default. The README Data kept table says the same.

## 0.1.2

Needs `listings` 0.16.3 or later.

- Candidate privacy says the site owner also gets a copy of each application, that the CV link in the email lasts 7 days and the dashboard link 10 minutes, that the site keeps an email log (text up to 30 days, the record up to 90 days by default) and that the cookie is `hmp_listings_sid`, sent only over HTTPS on an HTTPS site.
- Privacy gives the email log periods. Cookies names `hmp_listings_sid`.
- The README Data kept table lists the owner copy and the email log, the two CV link lifetimes and the cookie name, and says a response is hidden at once and removed within about a day after its application is purged. The README says that apply links to a site not linked before wait for the owner and that bare domains, emails and phone numbers in a description are not detected, so Report a job is the backstop.

## 0.1.1

Fixes from the first fresh-install run. Needs `listings` 0.16.2 or later, `hinata` 0.6.2 or later and Hatamoto 1.5.9 or later.

- The search text on Jobs and Remote jobs also matches the job title and summary. Jobs shows featured jobs above the results, and Jobs, Remote jobs and Employers open with a headline.
- Employers explains who the board is for, how posting works and what it costs, and links Pricing. Pricing, Post a job, Companies, Job sent, Job alerts, Contact and Report a job have finished copy instead of the placeholder sentence.
- The Home category list is the live category list with a job count for each, so a category you add to the Job type shows up without editing the page. The post form's category options are still edited by hand, and `check-contract.sh` compares them with the Job type.
- Report a job asks which job it is (title or link) and keeps the hidden `path` field for sites with the page script on.
- The Job application form sends a hidden `kind` of `application`, so the candidate gets job wording in the mail and on the page, and the button says Send application.
- The post page shows a step line (1 of 2 and 2 of 2), a note that a post uses one credit, and credits named as job posts and job credits.
- README and CONTRACT cover the `forms.files.link` grant, the 7-day CV link and the optional `site.scripts` grant for the multi-line description box.

## 0.1.0

First release: listings, form-alerts, subscriber-sync and share-buttons, the hinata theme, the Job and
Company content types, the Job application, Report a job and Contact forms, 16 pages and a header and
a footer menu. Needs a Hatamoto with the `kit.forms` and `plugin.page-sections` features (`sdk ^0.33`)
and `listings` 0.16.0 or later. The `hinata` minimum is 0.5.0, the release that ships the job board
parts.

The jobs search filters are employment type (`multi`), a salary filter on the salary range
(`range_at_least`) and Posted within (`within_days`).
