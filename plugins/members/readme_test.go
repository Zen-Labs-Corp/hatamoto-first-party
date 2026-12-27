package main

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func readme(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile("README.md")
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// readmeSection is the text under "## name" up to the next "## ".
func readmeSection(t *testing.T, name string) string {
	t.Helper()
	_, after, ok := strings.Cut(readme(t), "\n## "+name+"\n")
	if !ok {
		t.Fatalf("README has no %q section", name)
	}
	section, _, _ := strings.Cut(after, "\n## ")
	return section
}

func TestReadmeSections(t *testing.T) {
	for _, h := range []string{"Use", "Directory", "Paid subscriptions", "Stripe setup", "Settings", "Permissions", "Data kept", "Newsletter", "Podcast feed", "Feed only", "Import members", "Dashboard", "Members CSV", "People CSV", "People on a membership", "Limits", "Security notes", "Build", "License"} {
		readmeSection(t, h)
	}
	use := readmeSection(t, "Use")
	for _, want := range []string{"`/subscribe`", "`/signin`", "`/welcome`", "`/account`", "members_signup"} {
		if !strings.Contains(use, want) {
			t.Errorf("README Use does not mention %s", want)
		}
	}
}

func TestReadmeExplainsPermissions(t *testing.T) {
	section := readmeSection(t, "Permissions")
	for _, p := range loadManifest(t).Permissions {
		if !strings.Contains(section, "- `"+string(p)+"`") {
			t.Errorf("README Permissions does not explain %s", p)
		}
	}
	for perm, use := range map[string]string{"terms.read": "tag segment", "http.fetch": "email provider", "kv": "sign-in"} {
		line := regexp.MustCompile("(?m)^- `" + regexp.QuoteMeta(perm) + "`.*$").FindString(section)
		if !strings.Contains(line, use) || strings.Contains(line, "declared now, used by later versions") {
			t.Errorf("README does not explain how the newsletter uses %s: %q", perm, line)
		}
	}
}

func TestReadmeExplainsAccess(t *testing.T) {
	if p := readmeSection(t, "Permissions"); !strings.Contains(p, "access_options") {
		t.Error("README Permissions does not explain the access_options source")
	}
	if u := readmeSection(t, "Use"); !strings.Contains(u, "Who can read this") {
		t.Error("README Use does not explain restricting a post")
	}
}

func TestReadmeCSVColumns(t *testing.T) {
	var got []string
	for _, m := range regexp.MustCompile("(?m)^- `([a-z_]+)`:").FindAllStringSubmatch(readmeSection(t, "Members CSV"), -1) {
		got = append(got, m[1])
	}
	if !slices.Equal(got, membersCSVHead) {
		t.Fatalf("README columns %v, header %v", got, membersCSVHead)
	}
}

func TestReadmeNeutral(t *testing.T) {
	text := readme(t)
	for _, bad := range []string{"local" + "host", "/ho" + "me/", ".p" + "i/", "Goland" + "Projects"} {
		if strings.Contains(text, bad) {
			t.Errorf("README contains %q", bad)
		}
	}
}

func TestReadmeDataKept(t *testing.T) {
	section := readmeSection(t, "Data kept")
	for _, want := range []string{"pending", "30 days", "15 min", "Unconfirmed (pending) members are deleted after 30 days.", "`ref`", "never a URL", "`stripe_events`", "Stripe events", "90 days", "No card data", "36 months", "13 months", "7 days", "never stored", "Delivery details", "signed webhook", "24 months after its date", "`podcast_tokens`", "`podcast_fetches`", "no full User-Agent"} {
		if !strings.Contains(section, want) {
			t.Errorf("README Data kept does not say %q", want)
		}
	}
}

// TestReadmePodcast: the README names what the feed keeps, the permission it
// needs and why.
func TestReadmePodcast(t *testing.T) {
	kept := readmeSection(t, "Data kept")
	for _, want := range []string{"`podcast_show`", "`podcast_items`", "`podcast_feed`", "No listener data"} {
		if !strings.Contains(kept, want) {
			t.Errorf("README Data kept does not say %q", want)
		}
	}
	var line string
	for _, l := range strings.Split(readmeSection(t, "Permissions"), "\n") {
		if strings.HasPrefix(l, "- `media.read`") {
			line = l
		}
	}
	for _, want := range []string{"size", "artwork"} {
		if !strings.Contains(line, want) {
			t.Errorf("media.read line lacks %q: %q", want, line)
		}
	}
	feed := readmeSection(t, "Podcast feed")
	for _, want := range []string{"/p/members/podcast.xml", "4,000 characters", "If-None-Match", "No directory links", "Your support has ended", "more than 6", "Make a new link"} {
		if !strings.Contains(feed, want) {
			t.Errorf("README Podcast feed does not say %q", want)
		}
	}
}

// TestReadmeFeedOnly: the README documents the setting, the author field and the upgrade note.
func TestReadmeFeedOnly(t *testing.T) {
	feed := readmeSection(t, "Feed only")
	for _, want := range []string{"`/subscribe`", "404", "no cookie", "`members_signup`", "podcast.xml"} {
		if !strings.Contains(feed, want) {
			t.Errorf("README Feed only does not say %q", want)
		}
	}
	for _, want := range []string{"`sign_in_enabled`", "`author_field`"} {
		if !strings.Contains(readmeSection(t, "Settings")+readmeSection(t, "Podcast feed"), want) {
			t.Errorf("README does not say %s", want)
		}
	}
	log, err := os.ReadFile("CHANGELOG.md")
	if err != nil {
		t.Fatal(err)
	}
	head, _, _ := strings.Cut(string(log), "## 0.4.3")
	for _, want := range []string{"## 0.4.4", "Migration 019", "`sign_in_enabled`", "`author_field`"} {
		if !strings.Contains(head, want) {
			t.Errorf("CHANGELOG 0.4.4 does not say %q", want)
		}
	}
}

// TestReadmeErasure: the README promises owner deletion, names the Stripe rule
// and says the suppression list is kept.
func TestReadmeErasure(t *testing.T) {
	section := readmeSection(t, "Data kept")
	for _, want := range []string{"The owner can delete a member", "cancelled in Stripe", "suppression list are kept"} {
		if !strings.Contains(section, want) {
			t.Errorf("Data kept lacks %q", want)
		}
	}
	if strings.Contains(section, "no route that deletes a member") {
		t.Error("Data kept still says members cannot be deleted")
	}
}

// TestReadmeNewsletter: the section names the webhook URLs, the DNS records,
// the tracking switch, the pace and what leaves the site.
func TestReadmeNewsletter(t *testing.T) {
	section := readmeSection(t, "Newsletter")
	for _, want := range []string{
		"/p/members/hooks/postmark/<secret>", "openssl rand -hex 32", "/p/members/hooks/mailgun", "/p/members/hooks/ses",
		"SPF", "DKIM", "DMARC", "`track_opens`", "1,560 messages an hour", "Postmark", "Amazon SES", "Mailgun", "Site mail",
		"RFC 8058", "Listen", "postal address", "13 months", "30 days", "keyed hash",
	} {
		if !strings.Contains(section, want) {
			t.Errorf("README Newsletter does not mention %q", want)
		}
	}
	data := readmeSection(t, "Data kept")
	for _, want := range []string{"Send logs", "13 months", "Webhook ids", "30 days", "Suppressions", "keyed hash"} {
		if !strings.Contains(data, want) {
			t.Errorf("README Data kept does not say %q", want)
		}
	}
}

// TestReadmeDryRunCSVColumns: the Import section lists the dry-run CSV header.
func TestReadmeDryRunCSVColumns(t *testing.T) {
	m := regexp.MustCompile("Columns: `([a-z_,]+)`").FindStringSubmatch(readmeSection(t, "Import members"))
	if m == nil {
		t.Fatal("README Import members lists no columns")
	}
	if got := strings.Split(m[1], ","); !slices.Equal(got, dryRunCSVHead) {
		t.Fatalf("README columns %v, header %v", got, dryRunCSVHead)
	}
}

func TestReadmeSessionEndpoint(t *testing.T) {
	use := readmeSection(t, "Use")
	for _, want := range []string{"`GET /p/members/session`", "private, no-store", `"signed_in":false`, "signout_url"} {
		if !strings.Contains(use, want) {
			t.Errorf("README Use does not mention %s", want)
		}
	}
}

func TestReadmeMembersOnlyFiles(t *testing.T) {
	b, err := os.ReadFile("README.md")
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	for _, w := range []string{"### Members-only files", "This file is for members"} {
		if !strings.Contains(s, w) {
			t.Errorf("README lacks %q", w)
		}
	}
	for _, line := range strings.Split(s, "\n") {
		if strings.HasPrefix(line, "**Requires Hatamoto v1.5.4") {
			if !strings.Contains(line, "files behind sign-in") {
				t.Error("the Requires line does not mention files behind sign-in")
			}
			if !strings.Contains(line, "v1.5.5 adds files behind sign-in") {
				t.Error("the Requires line does not name v1.5.5 for files behind sign-in")
			}
			return
		}
	}
	t.Error("README lacks the Requires Hatamoto v1.5.4 line")
}

// TestReadmePeople: the README names the sealed data, the log, the retention
// and the columns of the people CSV.
func TestReadmePeople(t *testing.T) {
	kept := readmeSection(t, "Data kept")
	for _, want := range []string{"`people`", "`person_answers`", "`consents_people`", "`seal_opens`", "sealed", "24 months", "Keep people for (seasons)"} {
		if !strings.Contains(kept, want) {
			t.Errorf("README Data kept does not say %q", want)
		}
	}
	for _, want := range []string{"people on their membership", "log of openings is kept"} {
		if !strings.Contains(kept, want) {
			t.Errorf("README Data kept (export and erasure) does not say %q", want)
		}
	}
	section := readmeSection(t, "People on a membership")
	for _, want := range []string{"`sensitive_roles`", "`conduct_version`", "`people_retention_seasons`", "`access.visitor`", "`data.seal`", "No person's name is shown on any public page"} {
		if !strings.Contains(section, want) {
			t.Errorf("README People does not say %q", want)
		}
	}
	csv := readmeSection(t, "People CSV")
	for _, want := range append(append([]string{}, peopleCSVHead...), "emergency_name", "emergency_phone", "medical_notes") {
		if !strings.Contains(csv, "`"+want+"`") {
			t.Errorf("README People CSV does not list %s", want)
		}
	}
}
