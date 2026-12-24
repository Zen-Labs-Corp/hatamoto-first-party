package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const fixturePath = "testdata/contract-manifest.json"

func readFile(t *testing.T, p string) string {
	t.Helper()
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func settingKeys(t *testing.T, m sdk.Manifest) []string {
	t.Helper()
	if len(m.SettingsSchema) == 0 {
		return nil
	}
	var s struct {
		Properties map[string]json.RawMessage `json:"properties"`
	}
	if err := json.Unmarshal(m.SettingsSchema, &s); err != nil {
		t.Fatal(err)
	}
	var keys []string
	for k := range s.Properties {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// routeAccess is "public", or the roles joined, per "METHOD /path".
func routeAccess(m sdk.Manifest) map[string]string {
	out := map[string]string{}
	for _, r := range m.Routes {
		access := strings.Join(r.Roles, ",")
		if r.Public {
			access = "public"
		}
		out[r.Method+" "+r.Path] = access
	}
	return out
}

func TestContractManifestValid(t *testing.T) {
	m := loadManifest(t, fixturePath)
	if err := m.WithDefaults().Validate(); err != nil {
		t.Fatal(err)
	}
	if ok, err := m.Compatible(); !ok || err != nil {
		t.Fatalf("Compatible() = %v, %v", ok, err)
	}
	p := loadManifest(t, "plugin.json")
	if m.Name != p.Name || m.Version != p.Version || m.SDK != p.SDK || m.Description != p.Description {
		t.Fatalf("fixture name/version/sdk/description differ from plugin.json")
	}
}

// Every name plugin.json declares comes from the contract fixture, with the same access.
func TestManifestUsesContractNames(t *testing.T) {
	c := loadManifest(t, fixturePath)
	p := loadManifest(t, "plugin.json")

	subset := func(what string, have, want []string) {
		for _, h := range have {
			if !slices.Contains(want, h) {
				t.Errorf("%s %q is not in the contract fixture", what, h)
			}
		}
	}
	perms := func(m sdk.Manifest) []string {
		var out []string
		for _, x := range m.Permissions {
			out = append(out, string(x))
		}
		return out
	}
	cron := func(m sdk.Manifest) []string {
		var out []string
		for _, x := range m.Cron {
			out = append(out, x.Name+" "+x.Every)
		}
		return out
	}
	sources := func(m sdk.Manifest) []string {
		var out []string
		for _, x := range m.BuilderSources {
			out = append(out, x.Name)
		}
		return out
	}
	subset("permission", perms(p), perms(c))
	subset("allowed host", p.AllowedHosts, c.AllowedHosts)
	subset("request header", p.RequestHeaders, c.RequestHeaders)
	subset("cookie", p.Cookies, c.Cookies)
	subset("page path", p.PagePaths, c.PagePaths)
	subset("page path prefix", p.PagePathPrefixes, c.PagePathPrefixes)
	subset("page query key", p.PageQuery, c.PageQuery)
	subset("func", p.Funcs, c.Funcs)
	subset("cron", cron(p), cron(c))
	subset("builder source", sources(p), sources(c))
	subset("setting", settingKeys(t, p), settingKeys(t, c))

	want := routeAccess(c)
	for key, access := range routeAccess(p) {
		got, ok := want[key]
		if !ok {
			t.Errorf("route %s is not in the contract fixture", key)
		} else if got != access {
			t.Errorf("route %s access %q, contract %q", key, access, got)
		}
	}
	if p.UI != nil && !reflect.DeepEqual(p.UI, c.UI) {
		t.Errorf("ui %+v, contract %+v", p.UI, c.UI)
	}
}

// CONTRACT.md is the shared contract: it names everything the fixture holds.
func TestContractCopy(t *testing.T) {
	doc := readFile(t, "CONTRACT.md")
	m := loadManifest(t, fixturePath)

	var names []string
	for _, x := range m.Permissions {
		names = append(names, string(x))
	}
	names = append(names, m.AllowedHosts...)
	names = append(names, m.RequestHeaders...)
	names = append(names, m.Cookies...)
	names = append(names, m.PagePaths...)
	names = append(names, m.PagePathPrefixes...)
	names = append(names, m.PageQuery...)
	names = append(names, m.Funcs...)
	for _, x := range m.Cron {
		names = append(names, x.Name, x.Every)
	}
	for _, x := range m.BuilderSources {
		names = append(names, x.Name)
		for _, prm := range x.Params {
			names = append(names, prm.Name)
		}
	}
	names = append(names, settingKeys(t, m)...)
	for _, r := range m.Routes {
		names = append(names, r.Method+" "+r.Path)
	}
	for _, n := range names {
		if !strings.Contains(doc, "`"+n+"`") {
			t.Errorf("CONTRACT.md lacks `%s`", n)
		}
	}

	headings := []string{
		"## 1. Plugin", "## 2. Permissions", "## 3. `allowed_hosts`", "## 4. `request_headers`", "## 5. Cookies",
		"## 6. Page paths and kit pages", "## 7. `page_query`", "## 8. Public routes", "## 9. Admin `ui` and admin routes",
		"## 10. Sections and kit page anchors", "## 11. Builder source", "## 12. Func", "## 13. Cron", "## 14. Hooks",
		"## 15. Database", "## 16. Settings, emails and markup classes",
	}
	last := -1
	for _, h := range headings {
		i := strings.Index(doc, "\n"+h+"\n")
		if i < 0 || i < last {
			t.Errorf("heading %q missing or out of order", h)
		}
		last = i
	}

	plain := []string{"## 17. Shared extras", "## 21. Renamed", "## Appendix: product schema",
		"cart_buy", "cart_lines", "cart_checkout", "cart_pay", "cart_order", "cart_withdraw", "cart_notice",
		"order_confirmed", "order_shipped", "order_ready", "order_collected", "order_refunded", "order_cancelled",
		"withdrawal_received", "owner_new_order", "owner_paid_short", "owner_address_check", "owner_double_paid", "owner_withdrawal", "owner_low_stock",
		"carts", "cart_lines", "stock", "orders", "order_lines", "zones", "pickup_locations", "withdrawals", "stripe_events", "mail_queue",
		"specs", "quantity_step", "min_per_order", "regions", "region", "address_check", "owner_address_check", "cart-specs", "cart-region"}
	for _, w := range plain {
		if !strings.Contains(doc, w) {
			t.Errorf("CONTRACT.md lacks %s", w)
		}
	}
	for _, bad := range []string{".p" + "i/", "brief", "prompt.md", "lane", "Goland" + "Projects", "check-contract.sh"} {
		if strings.Contains(doc, bad) {
			t.Errorf("CONTRACT.md mentions %s", bad)
		}
	}
}

func TestContractAppendix(t *testing.T) {
	doc := readFile(t, "CONTRACT.md")
	_, after, ok := strings.Cut(doc, "## Appendix: product schema")
	if !ok {
		t.Fatal("no appendix")
	}
	_, after, ok = strings.Cut(after, "```json\n")
	if !ok {
		t.Fatal("no json fence in the appendix")
	}
	body, _, ok := strings.Cut(after, "\n```")
	if !ok {
		t.Fatal("unterminated json fence")
	}
	var entry struct {
		Slug     string         `json:"slug"`
		Schema   map[string]any `json:"schema"`
		Settings struct {
			URLPattern  string `json:"url_pattern"`
			ArchivePath string `json:"archive_path"`
		} `json:"settings"`
	}
	if err := json.Unmarshal([]byte(body), &entry); err != nil {
		t.Fatal(err)
	}
	if entry.Slug != "product" || entry.Settings.URLPattern != "/products/{slug}" || entry.Settings.ArchivePath != "/shop" {
		t.Fatalf("appendix entry %+v", entry)
	}
	if !reflect.DeepEqual(entry.Schema, readProductSchema(t)) {
		t.Fatal("appendix schema differs from kit-schemas/product.json")
	}
}

// Neutral words only: a line that names a product kind must say it is an example.
func TestContractNeutral(t *testing.T) {
	fixed := strings.NewReplacer("shop_name", "", "shop_country", "", "`/shop`", "", `"/shop"`, "", `"Shop"`, "", "Shop / Discounts", "", "hasMerchantReturnPolicy", "")
	words := regexp.MustCompile(`(?i)wine|museum|band|merch|retail|shop|drink|vintage|\babv\b|permit`)
	for _, f := range []string{"CONTRACT.md", "plugin.json", "kit-schemas/product.json"} {
		for i, line := range strings.Split(readFile(t, f), "\n") {
			if w := words.FindString(fixed.Replace(line)); w != "" && !strings.Contains(strings.ToLower(line), "example") {
				t.Errorf("%s:%d: %q needs an example mark: %s", f, i+1, w, line)
			}
		}
	}
}

// bannedElements is a copy of the list core's section markup check refuses
// (core backend/internal/render/widgetpack.go); <form> and <style> are the
// two elements sections may use.
var bannedElements = []string{
	"script", "iframe", "object", "embed", "link", "meta", "base",
	"svg", "math", "use", "animate", "set", "foreignobject",
	"noscript", "template", "textarea", "title",
	"xmp", "plaintext", "noembed", "noframes", "frame", "frameset",
	"applet", "portal", "dialog",
}

// Every html sample in CONTRACT.md must pass core's section markup check.
func TestContractSamplesMarkup(t *testing.T) {
	doc := readFile(t, "CONTRACT.md")
	tag := regexp.MustCompile(`</?([A-Za-z][A-Za-z0-9]*)`)
	attr := regexp.MustCompile(`(?i)\s(on[a-z]+|srcdoc|formaction|http-equiv|xlink:href)\s*=`)
	rest := doc
	samples := 0
	for {
		_, after, ok := strings.Cut(rest, "```html\n")
		if !ok {
			break
		}
		body, next, _ := strings.Cut(after, "\n```")
		rest = next
		samples++
		for _, m := range tag.FindAllStringSubmatch(body, -1) {
			if slices.Contains(bannedElements, strings.ToLower(m[1])) {
				t.Errorf("sample %d uses banned element <%s>", samples, m[1])
			}
		}
		if m := attr.FindString(body); m != "" {
			t.Errorf("sample %d uses banned attribute %q", samples, strings.TrimSpace(m))
		}
	}
	if samples == 0 {
		t.Fatal("no html samples")
	}
}

// contractOwners mirrors the owner table of CONTRACT.md section 23.
var contractOwners = []string{
	"contract", "cart-catalogue", "cart-checkout", "cart-admin", "cart-discovery", "kits", "themes",
	"cart-variants", "cart-collections", "cart-discounts", "cart-shipping-tax", "cart-orders-v2", "cart-emails",
	"cart-digital", "cart-giftcards", "cart-recovery", "cart-reports-import", "cart-accounts", "cart-events",
}

var newHeadings = []string{
	"## 22. SDK surface", "## 23. Releases and SDK", "## 24. Tables 005 onwards", "## 25. Public routes 0.2 to 0.4",
	"## 26. Page paths, prefix and `page_query` 0.2 to 0.4", "## 27. Admin tabs and routes 0.2 to 0.4",
	"## 28. Settings keys 0.2 to 0.4", "## 29. Emails 0.2 to 0.4", "## 30. Markup classes and sample markup 0.2 to 0.4",
	"## 31. Builder source params and item attrs 0.2 to 0.4", "## 32. Events (0.4)",
	"## 33. Kit names 0.2 to 0.4", "## Appendix: product schema",
}

// docSection is the text of "## <n>. ..." up to the next "\n## ".
func docSection(t *testing.T, doc string, n int) string {
	t.Helper()
	_, after, ok := strings.Cut(doc, fmt.Sprintf("\n## %d. ", n))
	if !ok {
		t.Fatalf("no section %d", n)
	}
	body, _, _ := strings.Cut(after, "\n## ")
	return body
}

type mdTable struct {
	head []string
	rows [][]string
}

// mdTables parses the pipe tables of body: header, separator, rows; cells trimmed.
func mdTables(body string) []mdTable {
	var out []mdTable
	var cur *mdTable
	for _, line := range strings.Split(body, "\n") {
		if !strings.HasPrefix(line, "|") {
			cur = nil
			continue
		}
		cells := strings.Split(strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(line), "|"), "|"), "|")
		for i := range cells {
			cells[i] = strings.TrimSpace(cells[i])
		}
		switch {
		case cur == nil:
			out = append(out, mdTable{head: cells})
			cur = &out[len(out)-1]
		case strings.HasPrefix(line, "|---"):
		default:
			cur.rows = append(cur.rows, cells)
		}
	}
	return out
}

func col(head []string, name string) int { return slices.Index(head, name) }

func TestContractNewHeadings(t *testing.T) {
	doc := readFile(t, "CONTRACT.md")
	last := -1
	for _, h := range newHeadings {
		i := strings.Index(doc, "\n"+h+"\n")
		if i < 0 || i <= last {
			t.Errorf("heading %q missing or out of order", h)
		}
		last = i
	}
	if !strings.Contains(doc, "\n## 20. Reserved\n") {
		t.Error("heading 20 missing")
	}
}

func TestContractOwnersAndReleases(t *testing.T) {
	doc := readFile(t, "CONTRACT.md")
	for n := 23; n <= 33; n++ {
		sec := docSection(t, doc, n)
		seen := map[string]bool{}
		for _, tb := range mdTables(sec) {
			if tb.head[0] == "Owner" {
				if n != 23 {
					t.Errorf("section %d: unexpected owner table", n)
					continue
				}
				var got []string
				for _, r := range tb.rows {
					got = append(got, strings.Trim(r[0], "`"))
				}
				want := slices.Clone(contractOwners)
				slices.Sort(got)
				slices.Sort(want)
				if !slices.Equal(got, want) {
					t.Errorf("section 23 owner table %v, want %v", got, want)
				}
				continue
			}
			po, rel := col(tb.head, "Phase/owner"), col(tb.head, "Release")
			if po < 0 {
				continue
			}
			for _, r := range tb.rows {
				if r[0] == "" || seen[r[0]] {
					t.Errorf("section %d: empty or repeated name %q", n, r[0])
				}
				seen[r[0]] = true
				for _, o := range strings.Split(r[po], ", ") {
					if !slices.Contains(contractOwners, o) {
						t.Errorf("section %d row %s: unknown owner %q", n, r[0], o)
					}
				}
				if rel >= 0 && !slices.Contains([]string{"0.2", "0.3", "0.4"}, r[rel]) {
					t.Errorf("section %d row %s: release %q", n, r[0], r[rel])
				}
			}
		}
	}
}

func TestContractPinnedNames(t *testing.T) {
	doc := readFile(t, "CONTRACT.md")
	type pin struct {
		sec            int
		release, owner string
		names          string
	}
	pins := []pin{
		{23, "0.2", "contract", "0.2.0"}, {23, "0.3", "contract", "0.3.0"}, {23, "0.3", "contract", "0.3.1"}, {23, "0.3", "contract", "0.3.2"}, {23, "0.4", "contract", "0.4.0"}, {23, "0.4", "contract", "0.4.1"},
		{24, "0.2", "cart-variants", "005_variants.sql product_options variants stock_moves"},
		{24, "0.2", "cart-collections", "006_collections.sql collections"},
		{24, "0.2", "cart-discounts", "007_discounts.sql discounts discount_uses orders.discount_id orders.discount_code orders.discount_total orders.checkout_email"},
		{24, "0.2", "cart-discounts", "carts.discount_code orders.coupon_state order_lines.discount"},
		{24, "0.4", "cart-accounts", "discounts.access_level discounts.access_tiers orders.subject"},
		{24, "0.2", "cart-shipping-tax", "008_tax_rates.sql tax_rates kind bands postcodes min_order"},
		{24, "0.2", "cart-orders-v2", "009_orders_v2.sql fulfilments order_events refunds orders.tags"},
		{24, "0.2", "cart-emails", "010_mail_texts.sql mail_texts mail_limits max_lookups_email max_lookups_site max_test_mails max_lookup_orders"},
		{24, "0.3", "cart-digital", "011_downloads.sql downloads orders.digital_consent_at cart_lines.pwyw orders.method"},
		{24, "0.3", "cart-giftcards", "012_gift_cards.sql gift_cards gift_card_moves gift_card_fails orders.giftcard_total orders.giftcard_id carts.giftcard_id cart_lines.gc_email cart_lines.gc_message cart_lines.gc_send_on"},
		{24, "0.3", "cart-recovery", "013_reminders.sql reminders stock_alerts orders.remind_consent_at"},
		{24, "0.3", "cart-reports-import", "014_reports.sql refunds.created_at import_items"},
		{24, "0.3", "cart-discovery", "015_feed_copy.sql feed_state feed_parts"},
		{24, "0.4", "cart-accounts", "017_accounts.sql stripe_customers"},
		{24, "0.4", "cart-events", "016_events.sql event_queue review_requests review_tokens orders.review_consent_at orders.news_consent_at"},
		{25, "0.3", "cart-digital", "POST_/pay"},
		{25, "0.4", "cart-events", "field_review field_news"},
		{25, "0.2", "cart-orders-v2", "POST_/stripe/webhook"},
		{28, "0.2", "cart-variants", "variants_cap"},
		{29, "0.2", "cart-emails", "order_confirmed order_shipped order_ready order_collected order_refunded order_cancelled withdrawal_received owner_new_order owner_paid_short owner_address_check owner_double_paid owner_withdrawal owner_low_stock orders_lookup"},
		{29, "0.3", "cart-digital", "download_ready"},
		{29, "0.3", "cart-giftcards", "gift_card_sent gift_card_receipt owner_gift_card_alarm"},
		{29, "0.3", "cart-recovery", "checkout_reminder stock_alert_confirm stock_alert_back"},
		{29, "0.4", "cart-events", "review_request"},
		{30, "0.2", "cart-collections", "cart_collection"},
		{30, "0.2", "cart-emails", "cart_lookup"},
		{30, "0.3", "cart-giftcards", "cart_gift_card"},
		{30, "0.4", "cart-accounts", "cart_account"},
		{30, "0.2", "cart-variants", "cart-opt cart-opt__group cart-opt__value is-unavailable cart-pairs"},
		{30, "0.2", "cart-collections", "cart-filter cart-sort cart-pager"},
		{30, "0.2", "cart-discounts", "cart-code cart-code__applied cart-email"},
		{30, "0.2", "cart-emails", "cart-lookup"},
		{30, "0.3", "cart-recovery", "cart-remind cart-alert"},
		{30, "0.4", "cart-events", "cart-review cart-news"},
		{30, "0.3", "cart-digital", "cart-dl"},
		{30, "0.3", "cart-giftcards", "cart-gc cart-gc__balance"},
		{30, "0.4", "cart-accounts", "cart-account"},
		{31, "0.2", "cart-variants", "compare_text"},
		{31, "0.4", "cart-events", "rating"},
		{32, "0.4", "cart-events", "cart.purchase cart.shipped cart.refunded cart.review_requested"},
		{33, "0.2", "kits", "orders collections Collections schemas"},
		{33, "0.3", "kits", "gift-card"},
	}
	tables := map[int][]mdTable{}
	for _, p := range pins {
		if tables[p.sec] == nil {
			tables[p.sec] = mdTables(docSection(t, doc, p.sec))
		}
		for _, name := range strings.Fields(p.names) {
			name = strings.Replace(strings.Replace(name, "POST_", "POST ", 1), "field_", "field ", 1)
			var row []string
			var head []string
			for _, exact := range []bool{true, false} {
				for _, tb := range tables[p.sec] {
					for _, r := range tb.rows {
						if exact && r[0] == "`"+name+"`" || !exact && strings.Contains(r[0], "`"+name+"`") {
							row, head = r, tb.head
							break
						}
					}
					if row != nil {
						break
					}
				}
				if row != nil {
					break
				}
			}
			if row == nil {
				t.Errorf("section %d: no row for %s", p.sec, name)
				continue
			}
			if rel := col(head, "Release"); rel < 0 || row[rel] != p.release {
				t.Errorf("section %d row %s: release is not %s", p.sec, name, p.release)
			}
			if po := col(head, "Phase/owner"); po < 0 || !strings.Contains(row[po], p.owner) {
				t.Errorf("section %d row %s: owner is not %s", p.sec, name, p.owner)
			}
		}
	}
	mentions := map[int][]string{
		23: {"media.private", "media.read", "checkout.stripe.com", "redirect_hosts", "access.read", "access.identity", "List-Unsubscribe"},
		24: {"pwyw_min", "pwyw_suggested", "files", "email_hash"},
		25: {"charge.refunded"},
	}
	for n, words := range mentions {
		sec := docSection(t, doc, n)
		for _, w := range words {
			if !strings.Contains(sec, "`"+w+"`") {
				t.Errorf("section %d lacks `%s`", n, w)
			}
		}
	}
}

func TestContractTablesListed(t *testing.T) {
	doc := readFile(t, "CONTRACT.md")
	files, _ := filepath.Glob("migrations/*.sql")
	text := docSection(t, doc, 15) + docSection(t, doc, 24)
	for _, f := range files {
		if base := filepath.Base(f); !strings.Contains(text, "`"+base+"`") {
			t.Errorf("sections 15 and 24 lack `%s`", base)
		}
	}
	fileRow := regexp.MustCompile("^`(\\d{3}_[a-z0-9_]+\\.sql)`$")
	token := regexp.MustCompile("`([^`]+)`")
	for _, tb := range mdTables(docSection(t, doc, 24)) {
		for _, r := range tb.rows {
			m := fileRow.FindStringSubmatch(r[0])
			if m == nil {
				continue
			}
			raw, err := os.ReadFile(filepath.Join("migrations", m[1]))
			if err != nil {
				continue
			}
			for _, tk := range token.FindAllStringSubmatch(r[1], -1) {
				name := tk[1][strings.LastIndex(tk[1], ".")+1:]
				if !strings.Contains(string(raw), name) {
					t.Errorf("%s lacks %s", m[1], tk[1])
				}
			}
		}
	}
}

func TestContractNewSamples(t *testing.T) {
	doc := readFile(t, "CONTRACT.md")
	sec := docSection(t, doc, 30)
	var html strings.Builder
	rest := sec
	for {
		_, after, ok := strings.Cut(rest, "```html\n")
		if !ok {
			break
		}
		body, next, _ := strings.Cut(after, "\n```")
		html.WriteString(body + "\n")
		rest = next
	}
	if html.Len() == 0 {
		t.Fatal("section 30 has no html sample")
	}
	used := map[string]bool{}
	for _, m := range regexp.MustCompile(`class="([^"]*)"`).FindAllStringSubmatch(html.String(), -1) {
		for _, c := range strings.Fields(m[1]) {
			used[c] = true
		}
	}
	for _, tb := range mdTables(sec) {
		if len(tb.rows) == 0 || !strings.HasPrefix(tb.rows[0][0], "`cart-") && !strings.HasPrefix(tb.rows[0][0], "`is-") {
			continue
		}
		for _, r := range tb.rows {
			if name := strings.Trim(r[0], "`"); !used[name] {
				t.Errorf("class %s is in no sample", name)
			}
		}
	}
	for _, f := range regexp.MustCompile(`<form[^>]*>`).FindAllString(html.String(), -1) {
		attr := func(n string) string {
			m := regexp.MustCompile(n + `="([^"]*)"`).FindStringSubmatch(f)
			if m == nil {
				return ""
			}
			return m[1]
		}
		action := attr("action")
		switch strings.ToLower(attr("method")) {
		case "post":
			path, ok := strings.CutPrefix(action, "/p/cart")
			if !ok || !strings.Contains(doc, "`POST "+path+"`") {
				t.Errorf("form %s: POST route is not named", f)
			}
		case "get":
			if !strings.Contains(doc, "`"+action+"`") {
				t.Errorf("form %s: page path is not named", f)
			}
		default:
			t.Errorf("form %s: method", f)
		}
	}
	for _, tb := range mdTables(sec) {
		if tb.head[0] != "Name" || !strings.HasPrefix(tb.rows[0][0], "`cart_") {
			continue
		}
		for _, r := range tb.rows {
			if !strings.Contains(sec, "`"+strings.Trim(r[0], "`")+"`:") {
				t.Errorf("section %s has no sample", r[0])
			}
		}
	}
}

func TestContractNoDashes(t *testing.T) {
	if doc := readFile(t, "CONTRACT.md"); strings.ContainsAny(doc, "\u2014\u2013") {
		t.Error("CONTRACT.md has an em or en dash")
	}
}

// Every table of sections 23 to 33 is well formed: rows as wide as the header,
// at least one row, and the Release and Phase/owner columns (the owner table
// of section 23 excepted). A typo in a header fails here instead of silently
// switching a check off.
func TestContractTablesWellFormed(t *testing.T) {
	doc := readFile(t, "CONTRACT.md")
	for n := 23; n <= 33; n++ {
		tables := mdTables(docSection(t, doc, n))
		if len(tables) == 0 {
			t.Errorf("section %d has no table", n)
		}
		for _, tb := range tables {
			if len(tb.rows) == 0 {
				t.Errorf("section %d: table %v has no row", n, tb.head)
			}
			for _, r := range tb.rows {
				if len(r) != len(tb.head) {
					t.Errorf("section %d: row %q has %d cells, header %d", n, r[0], len(r), len(tb.head))
				}
			}
			if n == 23 && tb.head[0] == "Owner" {
				continue
			}
			if col(tb.head, "Release") < 0 || col(tb.head, "Phase/owner") < 0 {
				t.Errorf("section %d: table %v lacks Release or Phase/owner", n, tb.head)
			}
		}
	}
	owners := 0
	for _, tb := range mdTables(docSection(t, doc, 23)) {
		if tb.head[0] == "Owner" {
			owners++
		}
	}
	if owners != 1 {
		t.Errorf("section 23 has %d owner tables, want 1", owners)
	}
}

// Routes of sections 8, 9, 25 and 27 and the fixture are the same set, with
// the same access: public, owner (no roles) or owner+editor.
func TestContractRoutesMatchFixture(t *testing.T) {
	doc := readFile(t, "CONTRACT.md")
	want := map[string]string{}
	for _, n := range []int{8, 9, 25, 27} {
		for _, tb := range mdTables(docSection(t, doc, n)) {
			for _, r := range tb.rows {
				name := strings.Trim(r[0], "`")
				if !regexp.MustCompile(`^(GET|POST) /`).MatchString(name) {
					continue
				}
				var access string
				switch v := r[1]; {
				case strings.HasPrefix(v, "public"):
					access = "public"
				case v == "owner":
					access = ""
				case v == "owner+editor":
					access = "owner,editor"
				default:
					t.Errorf("section %d row %s: access %q", n, name, v)
				}
				if old, ok := want[name]; ok && old != access {
					t.Errorf("route %s has access %q and %q in the contract", name, old, access)
				}
				want[name] = access
			}
		}
	}
	got := routeAccess(loadManifest(t, fixturePath))
	for name, access := range want {
		if g, ok := got[name]; !ok {
			t.Errorf("route %s is in the contract, not in the fixture", name)
		} else if g != access {
			t.Errorf("route %s access %q in the fixture, %q in the contract", name, g, access)
		}
	}
	for name := range got {
		if _, ok := want[name]; !ok {
			t.Errorf("route %s is in the fixture, not in the contract", name)
		}
	}
}

// Section 28 keys and defaults match the fixture schema; every fixture key is
// in section 16.1 or section 28.
func TestContractSettingsMatchFixture(t *testing.T) {
	doc := readFile(t, "CONTRACT.md")
	var schema struct {
		Properties map[string]struct {
			Default any `json:"default"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(loadManifest(t, fixturePath).SettingsSchema, &schema); err != nil {
		t.Fatal(err)
	}
	in28 := map[string]bool{}
	for _, tb := range mdTables(docSection(t, doc, 28)) {
		for _, r := range tb.rows {
			key := strings.Trim(r[0], "`")
			if key == "variants_cap" {
				continue
			}
			in28[key] = true
			p, ok := schema.Properties[key]
			if !ok {
				t.Errorf("setting %s is in section 28, not in the fixture", key)
				continue
			}
			if got, want := fmt.Sprint(p.Default), strings.Trim(r[1], "`"); got != want {
				t.Errorf("setting %s default %q in the fixture, %q in section 28", key, got, want)
			}
		}
	}
	old := docSection(t, doc, 16)
	for key := range schema.Properties {
		if !in28[key] && !strings.Contains(old, "`"+key+"`") {
			t.Errorf("fixture setting %s is in neither section 16 nor section 28", key)
		}
	}
	if len(schema.Properties) != 39 {
		t.Errorf("%d settings in the fixture, section 28 says 39", len(schema.Properties))
	}
}

// The security rules the review asked for stay in the contract.
func TestContractSafetyRules(t *testing.T) {
	doc := readFile(t, "CONTRACT.md")
	rows := map[string]string{}
	for _, n := range []int{24, 25, 27} {
		for _, tb := range mdTables(docSection(t, doc, n)) {
			for _, r := range tb.rows {
				rows[strings.ReplaceAll(r[0], "`", "")] = strings.Join(r[1:], " | ")
			}
		}
	}
	need := map[string][]string{
		"POST /gift-card":         {"gift card guard", "gcnone", "never skips a lookup", "never blocked and never blocks another buyer"},
		"POST /gift-card/apply":   {"gift card guard", "gcnone"},
		"POST /alert":             {"max_alert_pending", "email_hash", "max_alert_mails_hour", "max_recovery_mails_hour"},
		"POST /alert/confirm":     {"a GET never confirms"},
		"GET /dl/{id}":            {"token_hash", "counted_at", "media.sign", "cart-dl:", "no-store"},
		"GET /admin/media":        {"public_url"},
		"gift card code":          {"Crockford base32", "80 bits"},
		"stock_alerts columns":    {"confirm_sent_at", "never NULL"},
		"max_gift_fails_cart":     {"cart cookie"},
		"max_gift_fails_all":      {"alarm", "never blocks a lookup", "owner_gift_card_alarm"},
		"gift_cards columns":      {"never stored", "NULL until"},
		"gift_card_fails columns": {"cart:<cart cookie id>", "`all`", "never blocks"},
		"max_recovery_mails_hour": {"order_confirmed", "always go first"},
		"downloads columns":       {"token_hash", "media_id"},
		"data kept":               {"discount_uses.email_hash"},
	}
	for name, words := range need {
		row, ok := rows[name]
		if !ok {
			t.Errorf("no row %q in sections 24, 25 or 27", name)
			continue
		}
		for _, w := range words {
			if !strings.Contains(row, w) {
				t.Errorf("row %q lacks %q", name, w)
			}
		}
	}
	sec26 := docSection(t, doc, 26)
	for _, w := range []string{"`/unsubscribe`", "`/alert`", "a GET never unsubscribes", "a GET never confirms"} {
		if !strings.Contains(sec26, w) {
			t.Errorf("section 26 lacks %s", w)
		}
	}
	for _, name := range []string{"GET /unsubscribe", "GET /alert/confirm"} {
		if strings.Contains(docSection(t, doc, 25), "`"+name+"`") {
			t.Errorf("section 25 names %s again", name)
		}
	}
}
