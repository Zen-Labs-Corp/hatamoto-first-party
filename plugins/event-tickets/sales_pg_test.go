package main

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// holdWindow sets the sale window of the fixture's type as SQL expressions (null for open).
func (f *slotFix) holdWindow(t *testing.T, starts, ends string) {
	t.Helper()
	f.d.sql(t, fmt.Sprintf(`UPDATE ticket_types SET sale_starts_at = %s, sale_ends_at = %s;`, starts, ends))
}

// Real Postgres: holdCart refuses a type outside its sale window in the same
// statement as the capacity check, reporting it in Full and taking nothing.
func TestPGHoldCartHonoursTheSaleWindow(t *testing.T) {
	d := needPG(t)
	f := slotFixture(t, d, 8, adultType)
	for _, c := range []struct {
		name, starts, ends string
		open               bool
	}{
		{"ended", "null", "now() - interval '1 minute'", false},
		{"not yet", "now() + interval '1 hour'", "null", false},
		{"inside", "now() - interval '1 hour'", "now() + interval '1 hour'", true},
		{"no window", "null", "null", true},
		{"open start only", "now() - interval '1 day'", "null", true},
		{"open end only", "null", "now() + interval '1 day'", true},
	} {
		f.holdWindow(t, c.starts, c.ends)
		res, err := holdCart(f.cart(0, strings.ReplaceAll(c.name, " ", ""), "stripe", item{"adult", 1}))
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if c.open != (res.OrderID != nil) {
			t.Errorf("%s: order %v, want open=%v", c.name, res.OrderID, c.open)
		}
		if !c.open && (len(res.Full) != 1 || res.Full[0] != f.ids["adult"]) {
			t.Errorf("%s: full = %v, want the type", c.name, res.Full)
		}
	}
	if got := d.sql(t, `SELECT sum(taken) FROM ticket_types;`); got != "4" {
		t.Errorf("taken = %s, want 4 (only the open cases hold)", got)
	}
}

// Real Postgres: a time booking honours the sale window of its types too.
func TestPGHoldSlotHonoursTheSaleWindow(t *testing.T) {
	d := needPG(t)
	f := slotFixture(t, d, 8, adultType)
	f.holdWindow(t, "null", "now() - interval '1 minute'")
	res, err := holdSlot(f.cart(f.slotID, "late", "stripe", item{"adult", 1}))
	if err != nil || res.OrderID != nil {
		t.Fatalf("ended type: %+v %v", res, err)
	}
	f.holdWindow(t, "now() - interval '1 hour'", "now() + interval '1 hour'")
	res, err = holdSlot(f.cart(f.slotID, "inside", "stripe", item{"adult", 1}))
	if err != nil || res.OrderID == nil {
		t.Fatalf("type inside its window: %+v %v", res, err)
	}
}

// Real Postgres: reserve and reserveMore (free RSVP) honour the window.
func TestPGReserveHonoursTheSaleWindow(t *testing.T) {
	d := needPG(t)
	f := slotFixture(t, d, 8, adultType)
	f.holdWindow(t, "now() + interval '1 hour'", "null")
	if _, ok, err := reserve("e-slot", f.ids["adult"], orderIn{Name: "A", Email: "a@example.org"}, []string{"c1"}); err != nil || ok {
		t.Fatalf("before the window: ok=%v %v", ok, err)
	}
	f.holdWindow(t, "null", "null")
	id, ok, err := reserve("e-slot", f.ids["adult"], orderIn{Name: "A", Email: "a@example.org"}, []string{"c2"})
	if err != nil || !ok {
		t.Fatalf("no window: ok=%v %v", ok, err)
	}
	f.holdWindow(t, "null", "now() - interval '1 second'")
	if ok, err := reserveMore(id, "e-slot", f.ids["adult"], []string{"c3"}); err != nil || ok {
		t.Fatalf("after the window: ok=%v %v", ok, err)
	}
}

// Real Postgres: the migration keeps 0.7.4 rows, types start without a window
// and the window CHECK refuses an end before the start.
func TestPGMigration009On074Schema(t *testing.T) {
	d := needPG(t)
	d.applyMigrations(t, "008")
	d.sql(t, `INSERT INTO events (entity_id, name) VALUES ('e1', 'Show');
INSERT INTO ticket_types (event_id, name, capacity, price_cents) VALUES ('e1', 'GA', 10, 1000);
INSERT INTO orders (event_id, name, email) VALUES ('e1', 'A', 'a@example.org');`)
	d.applyMigrations(t, "")
	for stmt, want := range map[string]string{
		`SELECT count(*) FROM ticket_types WHERE sale_starts_at IS NULL AND sale_ends_at IS NULL;`:          "1",
		`SELECT count(*) FROM orders WHERE company IS NULL AND company_address IS NULL AND tax_id IS NULL;`: "1",
	} {
		if got := d.sql(t, stmt); got != want {
			t.Errorf("%s = %s, want %s", stmt, got, want)
		}
	}
	if _, err := d.run("SET search_path = " + d.schema + ";\nUPDATE ticket_types SET sale_starts_at = now(), sale_ends_at = now() - interval '1 day';"); err == nil {
		t.Error("an end before the start is accepted")
	}
	if _, err := d.run("SET search_path = " + d.schema + ";\nUPDATE orders SET tax_id = repeat('x', 41);"); err == nil {
		t.Error("a tax ID over 40 characters is accepted")
	}
}

// The sale window joins the bare-table statements and the entry list as the same fragment.
func TestSaleWindowIsInTheRemainingOnSaleReaders(t *testing.T) {
	if !strings.Contains(entriesSQL, "p.on_sale AND "+saleOpenSQL("p")) {
		t.Error("entriesSQL lacks the window")
	}
}

// Real Postgres: holdCart stores the company details of the buyer, and an empty one as NULL.
func TestPGHoldCartStoresCompanyDetails(t *testing.T) {
	d := needPG(t)
	f := slotFixture(t, d, 8, adultType)
	in := f.cart(0, "firm", "stripe", item{"adult", 1})
	in.Buyer.Company, in.Buyer.CompanyAddress, in.Buyer.TaxID = "Example Co", "1 Example Street\n11122 Exampleville", "SE556000000001"
	if res, err := holdCart(in); err != nil || res.OrderID == nil {
		t.Fatalf("%+v %v", res, err)
	}
	if res, err := holdCart(f.cart(0, "plain", "stripe", item{"adult", 1})); err != nil || res.OrderID == nil {
		t.Fatalf("%+v %v", res, err)
	}
	if got := d.sql(t, `SELECT company || '|' || replace(company_address, E'\n', '/') || '|' || tax_id FROM orders WHERE name = 'firm';`); got != "Example Co|1 Example Street/11122 Exampleville|SE556000000001" {
		t.Errorf("stored %q", got)
	}
	if got := d.sql(t, `SELECT count(*) FROM orders WHERE name = 'plain' AND company IS NULL AND company_address IS NULL AND tax_id IS NULL;`); got != "1" {
		t.Errorf("an order without details has them NULL: %s", got)
	}
}

// Real Postgres: the retention job clears the company details with name and email.
func TestPGAnonymiseClearsCompanyDetails(t *testing.T) {
	d := needPG(t)
	d.applyMigrations(t, "")
	d.sql(t, `INSERT INTO events (entity_id, name, starts_at, ends_at) VALUES ('e1', 'Show', now() - interval '5 years', now() - interval '5 years' + interval '2 hours');
INSERT INTO orders (event_id, name, email, company, company_address, tax_id)
VALUES ('e1', 'Ana', 'ana@example.org', 'Example Co', '1 Example Street', 'SE556000000001');`)
	d.install(t, `{}`)
	anonymise(24, func() bool { return false })
	if got := d.sql(t, `SELECT count(*) FROM orders WHERE anonymised_at IS NOT NULL AND name = '' AND email = '' AND company IS NULL AND company_address IS NULL AND tax_id IS NULL;`); got != "1" {
		t.Errorf("anonymised orders with no details left: %s", got)
	}
}

// Real Postgres: the type writes store the sale window, keep it on a change
// that carries it, and clear it with nulls; the window CHECK refuses an end
// that is not after the start.
func TestPGSaveTypeStoresTheSaleWindow(t *testing.T) {
	d := needPG(t)
	d.applyMigrations(t, "")
	d.install(t, "{}")
	d.sql(t, `INSERT INTO events (entity_id, name) VALUES ('e1', 'Walk');`)
	from := time.Date(2027, 2, 1, 8, 0, 0, 0, time.UTC)
	to := from.Add(48 * time.Hour)
	if err := saveType(ticketType{EventID: "e1", Name: "Early", Capacity: 5, OnSale: true, SaleStartsAt: &from, SaleEndsAt: &to}); err != nil {
		t.Fatal(err)
	}
	read := `SELECT to_char(sale_starts_at AT TIME ZONE 'UTC', 'YYYY-MM-DD HH24:MI') || ' ' || coalesce(to_char(sale_ends_at AT TIME ZONE 'UTC', 'YYYY-MM-DD HH24:MI'), 'none') FROM ticket_types;`
	if got := d.sql(t, read); got != "2027-02-01 08:00 2027-02-03 08:00" {
		t.Errorf("insert: %s", got)
	}
	id := d.id(t, `SELECT id FROM ticket_types;`)
	if err := saveType(ticketType{ID: id, EventID: "e1", Name: "Early", Capacity: 5, OnSale: true, SaleStartsAt: &from}); err != nil {
		t.Fatal(err)
	}
	if got := d.sql(t, read); got != "2027-02-01 08:00 none" {
		t.Errorf("update with the end cleared: %s", got)
	}
	if err := saveType(ticketType{ID: id, EventID: "e1", Name: "Early", Capacity: 5, OnSale: true, Unbind: true, SaleEndsAt: &from, SaleStartsAt: &to}); err == nil {
		t.Error("an end before the start must be refused")
	}
}
