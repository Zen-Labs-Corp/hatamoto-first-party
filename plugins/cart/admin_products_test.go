package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const productEntry = `{"id":"p-jumper","schema_slug":"product","name":"Fisherman jumper","status":"published","attributes":{"price":"40.00","option_label":"Size",
  "variants":[{"key":"s","label":"S","price":"42.00"},{"key":"m","label":"M"}]}}`

const productRowsOwner = `{"options":[{"name":"Size","values":["S","M"]}],"variants":[
 {"key":"s","option1":"S","option2":"","option3":"","price":4200,"compare_at":null,"cost":1500,"sku":"J-S","barcode":"","weight_g":null,"image_id":"","tax_class":"","oversell":"deny","oversell_text":"","position":1,"archived":false,"on_hand":4,"reserved":1,"tracked":true},
 {"key":"m","option1":"M","option2":"","option3":"","price":null,"compare_at":null,"cost":1500,"sku":"","barcode":"","weight_g":null,"image_id":"","tax_class":"","oversell":"continue","oversell_text":"","position":2,"archived":true,"on_hand":null,"reserved":0,"tracked":false}]}`

// productHost answers the entry, the product read (cost only when $2 is true,
// like the statement) and the moves; calls records the statements run.
func productHost(t *testing.T, rows string) *fakeHost {
	h := newFakeHost(t)
	h.entities = func(map[string]any) (string, error) { return productEntry, nil }
	h.answer = func(c call) (string, error) {
		switch c.sql {
		case sqlAdminProduct:
			if owner, _ := c.args[1].(bool); !owner {
				var m map[string]any
				_ = json.Unmarshal([]byte(rows), &m)
				for _, v := range m["variants"].([]any) {
					delete(v.(map[string]any), "cost")
				}
				b, _ := json.Marshal(m)
				return string(b), nil
			}
			return rows, nil
		case sqlMoves:
			return `{"s":[{"delta":5,"reason":"count","ref":"","actor":"u1","at":"2027-01-01T11:00:00Z"}]}`, nil
		}
		return "null", nil
	}
	return h
}

func productGet(role, id string) (sdk.HTTPResponse, error) {
	r := adminRequest("GET", "/admin/products/{id}", role)
	r.PathValues = map[string]string{"id": id}
	return serve(r)
}

func TestAdminProductOwnerSeesCostEditorDoesNot(t *testing.T) {
	productHost(t, productRowsOwner)
	resp, err := productGet("owner", "p-jumper")
	if err != nil || resp.Status != 200 {
		t.Fatalf("owner = %d %v %s", resp.Status, err, resp.Body)
	}
	var got struct {
		Product  map[string]any   `json:"product"`
		Variants []map[string]any `json:"variants"`
		Moves    map[string][]any `json:"moves"`
		Cap      int              `json:"cap"`
		Default  string           `json:"oversell_default"`
	}
	if err := json.Unmarshal([]byte(resp.Body), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Variants) != 2 || got.Variants[0]["cost"] != float64(1500) || got.Variants[0]["label"] != "S" {
		t.Errorf("owner variants = %v", got.Variants)
	}
	if got.Variants[1]["archived"] != true || got.Variants[1]["on_hand"] != nil {
		t.Errorf("archived row = %v", got.Variants[1])
	}
	if got.Product["price"] != float64(4000) || got.Product["name"] != "Fisherman jumper" || got.Cap != 250 || got.Default != "deny" {
		t.Errorf("product = %v cap %d default %q", got.Product, got.Cap, got.Default)
	}
	if len(got.Moves["s"]) != 1 {
		t.Errorf("moves = %v", got.Moves)
	}

	resp, _ = productGet("editor", "p-jumper")
	if resp.Status != 200 || strings.Contains(resp.Body, `"cost"`) || strings.Contains(resp.Body, "1500") {
		t.Errorf("editor body leaks cost: %d %s", resp.Status, resp.Body)
	}
}

func TestAdminProductImportsOnlyWithoutRows(t *testing.T) {
	h := productHost(t, `{"options":[],"variants":[]}`)
	reads := 0
	inner := h.answer
	h.answer = func(c call) (string, error) {
		switch c.sql {
		case sqlAdminProduct:
			reads++
			if reads == 1 {
				return `{"options":[],"variants":[]}`, nil
			}
			return productRowsOwner, nil
		case importSQL:
			return `{"imported":2,"moves":0,"options":1}`, nil
		}
		return inner(c)
	}
	if resp, _ := productGet("editor", "p-jumper"); resp.Status != 200 {
		t.Fatalf("first = %d %s", resp.Status, resp.Body)
	}
	imports := func() (n int) {
		for _, c := range h.calls {
			if c.sql == importSQL {
				n++
			}
		}
		return
	}
	if imports() != 1 || reads != 2 {
		t.Errorf("first open: imports %d reads %d", imports(), reads)
	}
	// Rows exist now: the second open reads once and never imports.
	if resp, _ := productGet("owner", "p-jumper"); resp.Status != 200 || imports() != 1 || reads != 3 {
		t.Errorf("second open = %d, imports %d reads %d", resp.Status, imports(), reads)
	}
}

func TestAdminProductBadIDAndHostErrors(t *testing.T) {
	h := productHost(t, productRowsOwner)
	for _, id := range []string{"", "a b", "p/1", strings.Repeat("a", 65)} {
		if resp, _ := productGet("owner", id); resp.Status != 400 {
			t.Errorf("id %q = %d, want 400", id, resp.Status)
		}
	}
	h.entities = func(map[string]any) (string, error) {
		return "", &sdk.HostError{Code: sdk.ErrNotFound, Message: "none"}
	}
	if resp, _ := productGet("owner", "p-x"); resp.Status != 404 {
		t.Errorf("missing entry = %d, want 404", resp.Status)
	}
	h.entities = nil // host unavailable
	if resp, _ := productGet("owner", "p-x"); resp.Status != 503 {
		t.Errorf("host error = %d, want 503", resp.Status)
	}
	h.entities = func(map[string]any) (string, error) { return productEntry, nil }
	h.answer = func(c call) (string, error) { return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"} }
	if resp, _ := productGet("owner", "p-jumper"); resp.Status != 503 {
		t.Errorf("db error = %d, want 503", resp.Status)
	}
}

func TestAdminProductsList(t *testing.T) {
	h := stockHost(t, "{}")
	h.answer = func(c call) (string, error) {
		if c.sql == sqlOptionNames {
			return `{"p-tea":["Size"]}`, nil
		}
		return "null", nil
	}
	h.variants = func(c call) (string, error) {
		if c.sql == sqlVariantsMany {
			return `{"p-tea":{"options":[{"name":"Size","values":["S"]}],"variants":[{"key":"s","option1":"S"}]}}`, nil
		}
		return "null", nil
	}
	for _, role := range []string{"editor", "owner"} {
		resp, _ := serve(adminRequest("GET", "/admin/products", role))
		if resp.Status != 200 {
			t.Fatalf("%s = %d %s", role, resp.Status, resp.Body)
		}
		var got struct {
			Products []productListItem `json:"products"`
		}
		if err := json.Unmarshal([]byte(resp.Body), &got); err != nil {
			t.Fatal(err)
		}
		if len(got.Products) != 4 || got.Products[0].ID != "p-tea" || !got.Products[0].Table ||
			got.Products[0].Variants != 1 || len(got.Products[0].Options) != 1 || got.Products[1].Table {
			t.Errorf("%s products = %+v", role, got.Products)
		}
	}
	h.list = nil
	if resp, _ := serve(adminRequest("GET", "/admin/products", "owner")); resp.Status != 503 {
		t.Errorf("list failure = %d", resp.Status)
	}
}

func TestAdminProductStatementsAreGuarded(t *testing.T) {
	assertGuardWords(t, sqlAdminProduct)
	assertGuardWords(t, sqlOptionNames)
}

func opts(spec ...string) []option {
	var out []option
	for _, s := range spec {
		name, vals, _ := strings.Cut(s, "=")
		out = append(out, option{Name: name, Values: strings.Split(vals, ",")})
	}
	return out
}

func TestValidateOptionsNamesTheLimit(t *testing.T) {
	many := make([]string, 21)
	for i := range many {
		many[i] = "v" + strings.Repeat("x", i)
	}
	for name, c := range map[string]struct {
		o    []option
		want string
	}{
		"ok":            {opts("Colour=Ink,Moss", "Size=S,M,L"), ""},
		"none":          {nil, ""},
		"four options":  {opts("A=1", "B=1", "C=1", "D=1"), "At most 3 options"},
		"21 values":     {[]option{{Name: "A", Values: many}}, "At most 20 values per option"},
		"dup value":     {opts("A=x,X"), "used twice"},
		"dup name":      {opts("Size=S", "size=M"), "used twice"},
		"empty value":   {opts("A=x, "), "1 to 40"},
		"long name":     {opts(strings.Repeat("n", 41) + "=x"), "1 to 40"},
		"no values":     {[]option{{Name: "A"}}, "at least one value"},
		"251 variants":  {[]option{{Name: "A", Values: many[:20]}, {Name: "B", Values: many[:13]}}, "At most 250 variants"},
		"250 variants":  {[]option{{Name: "A", Values: many[:20]}, {Name: "B", Values: many[:12]}, {Name: "C", Values: many[:1]}}, ""},
		"1000 variants": {[]option{{Name: "A", Values: many[:20]}, {Name: "B", Values: many[:10]}, {Name: "C", Values: many[:5]}}, "At most 250 variants"},
	} {
		if got := validateOptions(c.o); !strings.Contains(got, c.want) || (c.want == "" && got != "") {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

func TestBuildGridKeepsAndCreatesKeys(t *testing.T) {
	have := []existingRow{
		{Key: "ink-s", Option1: "Ink", Option2: "S"},
		{Key: "ink-m", Option1: "Ink", Option2: "M", Archived: true},
		{Key: "old", Option1: "Ink", Option2: "L"},
	}
	rows := buildGrid(opts("Colour=Ink,Moss", "Size=S,M"), have, "continue")
	var keys []string
	for _, r := range rows {
		keys = append(keys, r.Key)
		if r.Oversell != "continue" || !variantKeyRe.MatchString(r.Key) {
			t.Errorf("row %+v", r)
		}
	}
	if got := strings.Join(keys, " "); got != "ink-s ink-m moss-s moss-m" {
		t.Errorf("keys = %s", got)
	}
	if rows[3].Position != 4 || rows[2].Option1 != "Moss" || rows[2].Option2 != "S" || rows[2].Option3 != "" {
		t.Errorf("rows = %+v", rows)
	}
	// A live row wins over an archived one with the same values.
	rows = buildGrid(opts("Size=S"), []existingRow{{Key: "a", Option1: "S", Archived: true}, {Key: "b", Option1: "S"}}, "deny")
	if len(rows) != 1 || rows[0].Key != "b" {
		t.Errorf("live row not preferred: %+v", rows)
	}
	// No options: the one row without a key.
	if rows = buildGrid(nil, have, "deny"); len(rows) != 1 || rows[0].Key != "" || rows[0].Position != 1 {
		t.Errorf("no options = %+v", rows)
	}
}

func TestVariantSlugCollisionsAndFallback(t *testing.T) {
	taken := map[string]bool{"red": true, "red-2": true}
	for _, c := range []struct {
		vals []string
		want string
	}{
		{[]string{"Red"}, "red-3"},
		{[]string{"Ink", "Extra Small!"}, "ink-extra-small"},
		{[]string{"赤"}, "v4"},
		{[]string{strings.Repeat("a", 60)}, strings.Repeat("a", 40)},
		{[]string{strings.Repeat("a", 60)}, strings.Repeat("a", 38) + "-2"},
	} {
		if got := variantSlug(c.vals, 4, taken); got != c.want || !variantKeyRe.MatchString(got) {
			t.Errorf("slug(%v) = %q, want %q", c.vals, got, c.want)
		}
	}
}

func optionsPost(role, id, body string) (sdk.HTTPResponse, error) {
	r := adminRequest("POST", "/admin/products/{id}", role)
	r.PathValues = map[string]string{"id": id}
	r.Body = body
	return serve(r)
}

func TestAdminProductPostRefusals(t *testing.T) {
	h := productHost(t, productRowsOwner)
	for name, c := range map[string]struct{ body, want string }{
		"four options": {`{"options":[{"name":"A","values":["1"]},{"name":"B","values":["1"]},{"name":"C","values":["1"]},{"name":"D","values":["1"]}],"was":[]}`, "At most 3 options"},
		"duplicate":    {`{"options":[{"name":"A","values":["1","1"]}],"was":[]}`, "used twice"},
		"unknown key":  {`{"options":[],"was":[],"x":1}`, "bad request"},
	} {
		resp, _ := optionsPost("owner", "p-jumper", c.body)
		if resp.Status != 400 || !strings.Contains(resp.Body, c.want) {
			t.Errorf("%s = %d %s", name, resp.Status, resp.Body)
		}
	}
	if resp, _ := optionsPost("editor", "p-jumper", `{"options":[],"was":[]}`); resp.Status != 403 {
		t.Errorf("editor = %d", resp.Status)
	}
	if len(h.calls) != 0 {
		t.Errorf("a refusal made db calls: %v", h.calls)
	}
}

func TestAdminProductPostStaleAndOK(t *testing.T) {
	h := productHost(t, productRowsOwner)
	done := "false"
	inner := h.answer
	h.answer = func(c call) (string, error) {
		switch c.sql {
		case sqlGridRows:
			return `[{"key":"s","option1":"S","option2":"","option3":"","archived":false}]`, nil
		case saveOptionsSQL:
			return `{"done":` + done + `,"added":1,"archived":0,"options":1}`, nil
		}
		return inner(c)
	}
	body := `{"options":[{"name":"Size","values":["S","M"]}],"was":[{"name":"Size","values":["S"]}]}`
	if resp, _ := optionsPost("owner", "p-jumper", body); resp.Status != 409 || !strings.Contains(resp.Body, "changed") {
		t.Errorf("stale = %d %s", resp.Status, resp.Body)
	}
	done = "true"
	resp, _ := optionsPost("owner", "p-jumper", body)
	if resp.Status != 200 || !strings.Contains(resp.Body, `"variants":2`) {
		t.Errorf("ok = %d %s", resp.Status, resp.Body)
	}
	last := h.calls[len(h.calls)-1]
	if last.sql != saveOptionsSQL || len(last.args) != 6 || last.args[2] != 1 {
		t.Errorf("save call = %+v", last)
	}
	if !strings.Contains(last.args[3].(string), `"key":"s"`) || !strings.Contains(last.args[3].(string), `"key":"m"`) {
		t.Errorf("grid arg = %v", last.args[3])
	}
}

// The variant table is never deleted from: a removed value archives its rows.
func TestNoStatementDeletesVariants(t *testing.T) {
	files, _ := filepath.Glob("*.go")
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(strings.ToUpper(string(b)), "DELETE FROM VARIANTS") {
			t.Errorf("%s deletes variants", f)
		}
	}
	assertGuardWords(t, saveOptionsSQL)
	assertGuardWords(t, sqlGridRows)
	if strings.Contains(saveOptionsSQL, ";") {
		t.Error("saveOptionsSQL is not a single statement")
	}
}

func TestPGOptionsArchiveAndRestore(t *testing.T) {
	e := openPG(t)
	e.entities = func(map[string]any) (string, error) { return productEntry, nil }
	save := func(body string) (int, string) {
		resp, err := optionsPost("owner", "p-jumper", body)
		if err != nil {
			t.Fatal(err)
		}
		return resp.Status, resp.Body
	}
	// First open imports the entry's two variants as option Size.
	if resp, _ := productGet("owner", "p-jumper"); resp.Status != 200 {
		t.Fatalf("get = %d %s", resp.Status, resp.Body)
	}
	if c := count(t, e, `SELECT count(*) FROM variants WHERE product_id = 'p-jumper' AND archived_at IS NULL`); c != 2 {
		t.Fatalf("imported = %d", c)
	}
	seedStock(t, e, "p-jumper", "m", 7)
	seed(t, e, `INSERT INTO carts (id, created_at, updated_at) VALUES (repeat('b', 32), now(), now())`)

	// Add a second option and a value: S, M x Ink, Moss.
	code, body := save(`{"options":[{"name":"Size","values":["S","M"]},{"name":"Colour","values":["Ink","Moss"]}],"was":[{"name":"Size","values":["S","M"]}]}`)
	if code != 200 {
		t.Fatalf("save = %d %s", code, body)
	}
	if c := count(t, e, `SELECT count(*) FROM variants WHERE product_id = 'p-jumper' AND archived_at IS NULL`); c != 4 {
		t.Errorf("live after 2 options = %d, want 4", c)
	}
	// The old rows have no Colour, so they were archived and four new ones made.
	if c := count(t, e, `SELECT count(*) FROM variants WHERE product_id = 'p-jumper'`); c != 6 {
		t.Errorf("rows = %d, want 6 (2 archived)", c)
	}
	// Stale was: refused, nothing changes.
	if code, _ = save(`{"options":[],"was":[{"name":"Size","values":["S","M"]}]}`); code != 409 {
		t.Errorf("stale = %d", code)
	}
	// Remove the value Moss: exactly its rows are archived.
	two := `[{"name":"Size","values":["S","M"]},{"name":"Colour","values":["Ink","Moss"]}]`
	if code, body = save(`{"options":[{"name":"Size","values":["S","M"]},{"name":"Colour","values":["Ink"]}],"was":` + two + `}`); code != 200 {
		t.Fatalf("remove = %d %s", code, body)
	}
	if c := count(t, e, `SELECT count(*) FROM variants WHERE product_id = 'p-jumper' AND archived_at IS NOT NULL AND option2 = 'Moss'`); c != 2 {
		t.Errorf("archived Moss rows = %d, want 2", c)
	}
	// Bring it back: the same keys are un-archived, no new rows.
	one := `[{"name":"Size","values":["S","M"]},{"name":"Colour","values":["Ink"]}]`
	before := count(t, e, `SELECT count(*) FROM variants WHERE product_id = 'p-jumper'`)
	if code, body = save(`{"options":[{"name":"Size","values":["S","M"]},{"name":"Colour","values":["Ink","Moss"]}],"was":` + one + `}`); code != 200 {
		t.Fatalf("restore = %d %s", code, body)
	}
	if after := count(t, e, `SELECT count(*) FROM variants WHERE product_id = 'p-jumper'`); after != before {
		t.Errorf("rows %d -> %d, restore must reuse the keys", before, after)
	}
	if c := count(t, e, `SELECT count(*) FROM variants WHERE product_id = 'p-jumper' AND archived_at IS NULL`); c != 4 {
		t.Errorf("live after restore = %d", c)
	}
	// Back to no options: one live row with key ''.
	if code, body = save(`{"options":[],"was":` + two + `}`); code != 200 {
		t.Fatalf("clear = %d %s", code, body)
	}
	if c := count(t, e, `SELECT count(*) FROM variants WHERE product_id = 'p-jumper' AND archived_at IS NULL AND key = ''`); c != 1 {
		t.Errorf("'' row = %d", c)
	}
	if c := count(t, e, `SELECT count(*) FROM variants WHERE product_id = 'p-jumper' AND archived_at IS NULL`); c != 1 {
		t.Errorf("live after clear = %d, want 1", c)
	}
	if c := count(t, e, `SELECT count(*) FROM stock WHERE product_id = 'p-jumper' AND on_hand = 7`); c != 1 {
		t.Error("stock rows must stay")
	}
	// The detail read (owner and editor) runs on the real statement.
	for _, role := range []string{"owner", "editor"} {
		resp, _ := productGet(role, "p-jumper")
		if resp.Status != 200 || (role == "editor" && strings.Contains(resp.Body, `"cost"`)) {
			t.Errorf("%s detail = %d %.200s", role, resp.Status, resp.Body)
		}
	}
}
