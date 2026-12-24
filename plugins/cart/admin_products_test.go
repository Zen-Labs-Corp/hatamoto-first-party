package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

const productEntry = `{"id":"p-jumper","schema_slug":"product","name":"Fisherman jumper","status":"published","attributes":{"price":"40.00","weight_g":640,"option_label":"Size",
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
	if got.Product["price"] != float64(4000) || got.Product["weight_g"] != float64(640) || got.Product["name"] != "Fisherman jumper" || got.Cap != 250 || got.Default != "deny" {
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

// productsHost lists n generated products, 100 a page.
func productsHost(t *testing.T, n int) *fakeHost {
	h := newFakeHost(t)
	h.list = pagedList(productFixtures(n), 100)
	h.answer = func(call) (string, error) { return "null", nil }
	return h
}

// The list is read page by page without the old 20 page cap, and the variant
// table is read once per page.
func TestAdminProductsList2500(t *testing.T) {
	h := productsHost(t, 2500)
	resp, _ := serve(adminRequest("GET", "/admin/products", "owner"))
	if resp.Status != 200 {
		t.Fatalf("status %d %.200s", resp.Status, resp.Body)
	}
	var got struct {
		Products []productListItem `json:"products"`
	}
	if err := json.Unmarshal([]byte(resp.Body), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Products) != 2500 || h.listCalls != 25 {
		t.Errorf("%d products, %d list calls", len(got.Products), h.listCalls)
	}
	many := 0
	for _, c := range h.variantCalls {
		if c.sql == sqlVariantsMany {
			many++
		}
	}
	if many != 25 {
		t.Errorf("variant statements = %d, want 25", many)
	}
}

// Past the time budget the answer is a 503 with a message, never a partial list.
func TestAdminProductsListOverBudget503(t *testing.T) {
	productsHost(t, 2500)
	clock := now
	t.Cleanup(func() { now = clock })
	at := clock()
	now = func() time.Time { at = at.Add(9 * time.Second); return at }
	resp, _ := serve(adminRequest("GET", "/admin/products", "owner"))
	if resp.Status != 503 || !strings.Contains(resp.Body, "took too long") || strings.Contains(resp.Body, `"products"`) {
		t.Errorf("status %d body %.200s", resp.Status, resp.Body)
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
	last := h.calls[len(h.calls)-2] // the stale mark follows the save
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

// A variant the owner archived by hand stays archived when the options change;
// only rows archived because a value left come back with it.
func TestPGOptionsSaveKeepsHandArchived(t *testing.T) {
	e := openPG(t)
	e.entities = func(map[string]any) (string, error) { return productEntry, nil }
	if resp, _ := productGet("owner", "p-jumper"); resp.Status != 200 {
		t.Fatalf("get = %d %s", resp.Status, resp.Body)
	}
	save := func(body string) {
		if resp, err := optionsPost("owner", "p-jumper", body); err != nil || resp.Status != 200 {
			t.Fatalf("save = %v %+v", err, resp)
		}
	}
	two := `[{"name":"Size","values":["S","M"]}]`
	// Hand-archive S (M stays live).
	if resp, err := variantsPost("owner", "p-jumper", `{"rows":[{"key":"s","archive":true}]}`); err != nil || resp.Status != 200 {
		t.Fatalf("archive = %v %+v", err, resp)
	}
	three := `[{"name":"Size","values":["S","M","L"]}]`
	save(`{"options":` + three + `,"was":` + two + `}`)
	if c := count(t, e, `SELECT count(*) FROM variants WHERE product_id = 'p-jumper' AND option1 = 'S' AND archived_at IS NOT NULL`); c != 1 {
		t.Errorf("hand-archived S came back: archived rows = %d", c)
	}
	// Removing M archives it; adding it back revives it, S stays archived.
	save(`{"options":[{"name":"Size","values":["S","L"]}],"was":` + three + `}`)
	save(`{"options":` + three + `,"was":[{"name":"Size","values":["S","L"]}]}`)
	if c := count(t, e, `SELECT count(*) FROM variants WHERE product_id = 'p-jumper' AND option1 = 'M' AND archived_at IS NULL`); c != 1 {
		t.Errorf("removed then re-added M live = %d, want 1", c)
	}
	if c := count(t, e, `SELECT count(*) FROM variants WHERE product_id = 'p-jumper' AND option1 = 'S' AND archived_at IS NOT NULL`); c != 1 {
		t.Errorf("S live again after unrelated saves")
	}
}

// The Stock tab's history read (moves=1) never imports the entry variants.
func TestPGMovesReadDoesNotImport(t *testing.T) {
	e := openPG(t)
	e.entities = func(map[string]any) (string, error) { return productEntry, nil }
	r := adminRequest("GET", "/admin/products/{id}", "editor")
	r.PathValues = map[string]string{"id": "p-jumper"}
	r.Query = map[string][]string{"moves": {"1"}}
	if resp, err := serve(r); err != nil || resp.Status != 200 {
		t.Fatalf("moves read = %v %+v", err, resp)
	}
	if c := count(t, e, `SELECT count(*) FROM variants WHERE product_id = 'p-jumper'`); c != 0 {
		t.Errorf("moves read imported %d rows", c)
	}
	if resp, _ := productGet("owner", "p-jumper"); resp.Status != 200 {
		t.Fatalf("get = %d", resp.Status)
	}
	if c := count(t, e, `SELECT count(*) FROM variants WHERE product_id = 'p-jumper'`); c == 0 {
		t.Error("the plain read must still import")
	}
}

// Restoring an archived row is refused while its option value is gone from the
// options or a live row has the same combination.
func TestPGRestoreRefusedWithoutItsValue(t *testing.T) {
	e := openPG(t)
	e.entities = func(map[string]any) (string, error) { return productEntry, nil }
	if resp, _ := productGet("owner", "p-jumper"); resp.Status != 200 {
		t.Fatalf("get = %d", resp.Status)
	}
	post := func(body string) int {
		resp, err := variantsPost("owner", "p-jumper", body)
		if err != nil {
			t.Fatal(err)
		}
		return resp.Status
	}
	if code := post(`{"rows":[{"key":"s","archive":true}]}`); code != 200 {
		t.Fatalf("archive = %d", code)
	}
	// Restoring s while its value is still an option works.
	if code := post(`{"rows":[{"key":"s","archive":false}]}`); code != 200 {
		t.Fatalf("restore with value = %d", code)
	}
	if code := post(`{"rows":[{"key":"s","archive":true}]}`); code != 200 {
		t.Fatalf("archive again = %d", code)
	}
	// Drop the value S from the options: its row can no longer come back.
	resp, err := optionsPost("owner", "p-jumper", `{"options":[{"name":"Size","values":["M","L"]}],"was":[{"name":"Size","values":["S","M"]}]}`)
	if err != nil || resp.Status != 200 {
		t.Fatalf("options = %v %+v", err, resp)
	}
	resp, err = variantsPost("owner", "p-jumper", `{"rows":[{"key":"s","archive":false}]}`)
	if err != nil || resp.Status != 409 || !strings.Contains(resp.Body, "Add the value back") {
		t.Fatalf("restore without value = %v %+v", err, resp)
	}
	if c := count(t, e, `SELECT count(*) FROM variants WHERE product_id = 'p-jumper' AND key = 's' AND archived_at IS NOT NULL`); c != 1 {
		t.Error("the refused row was restored")
	}
	// A live row with the same combination blocks the restore too.
	if code := post(`{"rows":[{"key":"m","archive":true}]}`); code != 200 {
		t.Fatalf("archive m = %d", code)
	}
	seed(t, e, `INSERT INTO variants (product_id, key, option1) VALUES ('p-jumper', 'm-again', 'M')`)
	if code := post(`{"rows":[{"key":"m","archive":false}]}`); code != 409 {
		t.Errorf("restore over a live twin = %d, want 409", code)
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

func variantsPost(role, id, body string) (sdk.HTTPResponse, error) {
	r := adminRequest("POST", "/admin/products/{id}/variants", role)
	r.PathValues = map[string]string{"id": id}
	r.Body = body
	return serve(r)
}

func TestAdminVariantsPostRefusals(t *testing.T) {
	h := productHost(t, productRowsOwner)
	rows := make([]string, 26)
	for i := range rows {
		rows[i] = `{"key":"k` + strings.Repeat("x", i) + `","price":1}`
	}
	for name, c := range map[string]struct{ body, want string }{
		"26 rows":      {`{"rows":[` + strings.Join(rows, ",") + `]}`, "bad request"},
		"no rows":      {`{"rows":[]}`, "bad request"},
		"duplicate":    {`{"rows":[{"key":"s"},{"key":"s"}]}`, "bad request"},
		"bad key":      {`{"rows":[{"key":"No Key"}]}`, "Unknown variant"},
		"negative":     {`{"rows":[{"key":"s","price":-1}]}`, "whole amount"},
		"fraction":     {`{"rows":[{"key":"s","price":1.5}]}`, "bad request"},
		"huge cost":    {`{"rows":[{"key":"s","cost":2000000000}]}`, "whole amount"},
		"barcode":      {`{"rows":[{"key":"s","barcode":"123"}]}`, "barcode"},
		"sku":          {`{"rows":[{"key":"s","sku":"` + strings.Repeat("a", 65) + `"}]}`, "SKU"},
		"oversell":     {`{"rows":[{"key":"s","oversell":"maybe"}]}`, "stop or keep"},
		"tax class":    {`{"rows":[{"key":"s","tax_class":"super"}]}`, "tax class"},
		"note html":    {`{"rows":[{"key":"s","oversell_text":"<b>x</b>"}]}`, "plain text"},
		"image id":     {`{"rows":[{"key":"s","image_id":"a b"}]}`, "image id"},
		"weight":       {`{"rows":[{"key":"s","weight_g":-1}]}`, "weight"},
		"unknown json": {`{"rows":[{"key":"s","stock":4}]}`, "bad request"},
	} {
		resp, _ := variantsPost("owner", "p-jumper", c.body)
		if resp.Status != 400 || !strings.Contains(resp.Body, c.want) {
			t.Errorf("%s = %d %s", name, resp.Status, resp.Body)
		}
	}
	if resp, _ := variantsPost("editor", "p-jumper", `{"rows":[{"key":"s","price":1}]}`); resp.Status != 403 {
		t.Errorf("editor = %d", resp.Status)
	}
	if len(h.calls) != 0 {
		t.Errorf("a refusal made db calls: %v", h.calls)
	}
}

func TestAdminVariantsPostSendsSetFlags(t *testing.T) {
	h := productHost(t, productRowsOwner)
	h.answer = func(c call) (string, error) {
		return `{"known":true,"keeps":true,"restorable":true,"saved":["s","m"]}`, nil
	}
	resp, _ := variantsPost("owner", "p-jumper", `{"rows":[{"key":"s","price":null,"compare_at":900,"cost":300,"archive":false},{"key":"m","sku":" M-1 "}]}`)
	if resp.Status != 200 || !strings.Contains(resp.Body, `"saved":["s","m"]`) {
		t.Fatalf("ok = %d %s", resp.Status, resp.Body)
	}
	var sent []map[string]any
	if err := json.Unmarshal([]byte(h.calls[0].args[1].(string)), &sent); err != nil {
		t.Fatal(err)
	}
	s, m := sent[0], sent[1]
	if s["set_price"] != true || s["price"] != nil || s["set_compare_at"] != true || s["compare_at"] != float64(900) ||
		s["set_cost"] != true || s["archive"] != false || s["set_weight"] != false {
		t.Errorf("row s = %v", s)
	}
	if m["set_price"] != false || m["sku"] != "M-1" || m["archive"] != nil {
		t.Errorf("row m = %v", m)
	}
	h.answer = func(c call) (string, error) { return `{"known":false,"keeps":true,"restorable":true,"saved":[]}`, nil }
	if resp, _ := variantsPost("owner", "p-jumper", `{"rows":[{"key":"zz","price":1}]}`); resp.Status != 400 {
		t.Errorf("unknown key = %d", resp.Status)
	}
	h.answer = func(c call) (string, error) { return `{"known":true,"keeps":false,"restorable":true,"saved":[]}`, nil }
	if resp, _ := variantsPost("owner", "p-jumper", `{"rows":[{"key":"s","archive":true}]}`); resp.Status != 409 {
		t.Errorf("archive all = %d", resp.Status)
	}
	assertGuardWords(t, saveVariantsSQL)
	up := strings.ToUpper(saveVariantsSQL)
	if strings.Contains(saveVariantsSQL, ";") || strings.Contains(up, "UPDATE STOCK") || strings.Contains(up, "DELETE FROM STOCK") {
		t.Error("saveVariantsSQL must be one statement and only ever insert a missing stock row")
	}
}

func TestPGVariantsPostEdits(t *testing.T) {
	e := openPG(t)
	e.entities = func(map[string]any) (string, error) { return productEntry, nil }
	if resp, _ := productGet("owner", "p-jumper"); resp.Status != 200 {
		t.Fatalf("get = %d %s", resp.Status, resp.Body)
	}
	post := func(body string) (int, string) {
		resp, err := variantsPost("owner", "p-jumper", body)
		if err != nil {
			t.Fatal(err)
		}
		return resp.Status, resp.Body
	}
	// The import copied only the price the entry set: m inherits.
	if c := count(t, e, `SELECT count(*) FROM variants WHERE product_id = 'p-jumper' AND key = 'm' AND price IS NULL`); c != 1 {
		t.Fatalf("m inherits = %d", c)
	}
	if code, body := post(`{"rows":[{"key":"m","price":4500,"compare_at":5000,"cost":1000,"sku":"J-M","barcode":"12345678","oversell":"continue","oversell_text":"Ships in two weeks","tax_class":"reduced","weight_g":600},{"key":"s","price":null}]}`); code != 200 {
		t.Fatalf("edit = %d %s", code, body)
	}
	if c := count(t, e, `SELECT count(*) FROM variants WHERE product_id = 'p-jumper' AND key = 'm' AND price = 4500 AND compare_at = 5000 AND cost = 1000
	  AND sku = 'J-M' AND barcode = '12345678' AND oversell = 'continue' AND tax_class = 'reduced' AND weight_g = 600 AND oversell_text = 'Ships in two weeks'`); c != 1 {
		t.Error("row m not saved")
	}
	if c := count(t, e, `SELECT count(*) FROM variants WHERE product_id = 'p-jumper' AND key = 's' AND price IS NULL`); c != 1 {
		t.Error("a null price must clear to inherit")
	}
	// Clear compare-at and weight; the other fields stay.
	if code, _ := post(`{"rows":[{"key":"m","compare_at":null,"weight_g":null}]}`); code != 200 {
		t.Fatal("clear failed")
	}
	if c := count(t, e, `SELECT count(*) FROM variants WHERE product_id = 'p-jumper' AND key = 'm' AND compare_at IS NULL AND weight_g IS NULL AND price = 4500 AND sku = 'J-M'`); c != 1 {
		t.Error("clear touched other fields")
	}
	// An unknown key writes nothing, even for the known row beside it.
	if code, _ := post(`{"rows":[{"key":"m","price":1},{"key":"nope","price":1}]}`); code != 400 {
		t.Errorf("unknown key = %d", code)
	}
	if c := count(t, e, `SELECT count(*) FROM variants WHERE product_id = 'p-jumper' AND key = 'm' AND price = 4500`); c != 1 {
		t.Error("a refused save wrote a row")
	}
	// Archive one, then the last one is refused, then restore.
	if code, _ := post(`{"rows":[{"key":"m","archive":true}]}`); code != 200 {
		t.Fatal("archive failed")
	}
	if c := count(t, e, `SELECT count(*) FROM variants WHERE product_id = 'p-jumper' AND key = 'm' AND archived_at IS NOT NULL`); c != 1 {
		t.Error("m not archived")
	}
	if code, _ := post(`{"rows":[{"key":"s","archive":true}]}`); code != 409 {
		t.Errorf("archive the last = %d, want 409", code)
	}
	if code, _ := post(`{"rows":[{"key":"m","archive":false}]}`); code != 200 {
		t.Fatal("restore failed")
	}
	if c := count(t, e, `SELECT count(*) FROM variants WHERE product_id = 'p-jumper' AND archived_at IS NULL`); c != 2 {
		t.Errorf("live = %d", c)
	}
}

// A product whose entry has more variants than an option takes is not imported:
// the read says so and an options save is refused, so the entry's variants stay.
func TestPGOptionsSaveRefusedWhenEntryTooBig(t *testing.T) {
	e := openPG(t)
	var vs []string
	for i := 0; i <= maxOptionValues; i++ {
		vs = append(vs, `{"key":"v`+strconv.Itoa(i)+`","label":"V`+strconv.Itoa(i)+`"}`)
	}
	big := `{"id":"p-jumper","schema_slug":"product","name":"Print","status":"published","attributes":{"price":14,"variants":[` + strings.Join(vs, ",") + `]}}`
	e.entities = func(map[string]any) (string, error) { return big, nil }
	resp, _ := productGet("owner", "p-jumper")
	if resp.Status != 200 || !strings.Contains(string(resp.Body), `"entry_too_many":true`) {
		t.Fatalf("get = %d %s", resp.Status, resp.Body)
	}
	resp, err := optionsPost("owner", "p-jumper", `{"options":[{"name":"Size","values":["S"]}],"was":[]}`)
	if err != nil || resp.Status != 409 || !strings.Contains(string(resp.Body), "Reduce them in the entry") {
		t.Fatalf("save = %v %d %s, want 409", err, resp.Status, resp.Body)
	}
	if c := count(t, e, `SELECT count(*) FROM variants WHERE product_id = 'p-jumper'`); c != 0 {
		t.Errorf("rows written: %d", c)
	}
}

const (
	pfA = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	pfB = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	pfC = "cccccccc-cccc-4ccc-8ccc-cccccccccccc"
	pfD = "dddddddd-dddd-4ddd-8ddd-dddddddddddd"
	pfE = "eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee"
	pfF = "ffffffff-ffff-4fff-8fff-ffffffffffff"
)

// saveArg is the rows JSON of the last variants save the host saw.
func saveArg(t *testing.T, h *fakeHost) string {
	t.Helper()
	for i := len(h.calls) - 1; i >= 0; i-- {
		if h.calls[i].sql == saveVariantsSQL {
			return h.calls[i].args[1].(string)
		}
	}
	t.Fatal("no variants save was run")
	return ""
}

// filesShop is a product host whose save answers ok, plus a media library with
// a private file, a public one, a gated one and a private one more.
func filesShop(t *testing.T) (*fakeHost, *fakeMedia) {
	t.Helper()
	h := productHost(t, productRowsOwner)
	h.answer = func(c call) (string, error) {
		return `{"known":true,"keeps":true,"restorable":true,"saved":["s"]}`, nil
	}
	m := &fakeMedia{items: map[string]fakeItem{
		pfA: {Filename: "guide.pdf"},
		pfB: {Filename: "poster.png", PublicURL: "/media/poster.png"},
		pfC: {Filename: "members.pdf", Access: map[string]any{"level": "members"}},
		pfD: {Filename: "extra.pdf"},
		pfE: {Filename: "e.pdf"},
		pfF: {Filename: "f.pdf"},
	}}
	callHost = m.wrap(callHost)
	return h, m
}

func TestAdminVariantsPostPrivateFileSaves(t *testing.T) {
	h, _ := filesShop(t)
	resp, _ := variantsPost("owner", "p-jumper", `{"rows":[{"key":"s","kind":"digital","pwyw_min":300,"pwyw_suggested":500,"files":["`+pfA+`","`+pfD+`"]}]}`)
	if resp.Status != 200 {
		t.Fatalf("save = %d %s", resp.Status, resp.Body)
	}
	var sent []map[string]any
	if err := json.Unmarshal([]byte(saveArg(t, h)), &sent); err != nil {
		t.Fatal(err)
	}
	row := sent[0]
	files, _ := row["files"].([]any)
	if row["kind"] != "digital" || row["set_pwyw_min"] != true || row["pwyw_min"] != float64(300) ||
		row["set_pwyw_suggested"] != true || row["pwyw_suggested"] != float64(500) || len(files) != 2 || files[0] != pfA {
		t.Errorf("row = %v", row)
	}
	if !strings.Contains(saveVariantsSQL, "INSERT INTO stock") || !strings.Contains(saveVariantsSQL, "r.kind IN ('digital', 'gift_card')") {
		t.Error("a digital or gift card variant must get its untracked stock row")
	}
	// A row that leaves the new fields out keeps them.
	resp, _ = variantsPost("owner", "p-jumper", `{"rows":[{"key":"s","price":100}]}`)
	_ = json.Unmarshal([]byte(saveArg(t, h)), &sent)
	if resp.Status != 200 || sent[0]["kind"] != nil || sent[0]["files"] != nil || sent[0]["set_pwyw_min"] != false {
		t.Errorf("untouched row = %d %v", resp.Status, sent[0])
	}
}

func TestAdminVariantsPostGiftCardKind(t *testing.T) {
	h, _ := filesShop(t)
	resp, _ := variantsPost("owner", "p-jumper", `{"rows":[{"key":"s","kind":"gift_card","pwyw_min":500,"pwyw_suggested":2500}]}`)
	if resp.Status != 200 {
		t.Fatalf("save = %d %s", resp.Status, resp.Body)
	}
	var sent []map[string]any
	if err := json.Unmarshal([]byte(saveArg(t, h)), &sent); err != nil {
		t.Fatal(err)
	}
	if sent[0]["kind"] != "gift_card" || sent[0]["pwyw_min"] != float64(500) {
		t.Errorf("row = %v", sent[0])
	}
}

func TestAdminVariantsPostFileRefusals(t *testing.T) {
	h, m := filesShop(t)
	for name, c := range map[string]struct{ body, want string }{
		"public":     {`{"rows":[{"key":"s","files":["` + pfB + `"]}]}`, "poster.png is not in a private folder"},
		"gated":      {`{"rows":[{"key":"s","files":["` + pfC + `"]}]}`, "members.pdf is not in a private folder"},
		"unknown":    {`{"rows":[{"key":"s","files":["99999999-9999-4999-8999-999999999999"]}]}`, "was not found"},
		"duplicate":  {`{"rows":[{"key":"s","files":["` + pfA + `","` + pfA + `"]}]}`, "each once"},
		"not a uuid": {`{"rows":[{"key":"s","files":["guide.pdf"]}]}`, "each once"},
		"sixth": {`{"rows":[{"key":"s","files":["` + pfA + `","` + pfB + `","` + pfC + `","` + pfD + `","` + pfE + `","` + pfF + `"]}]}`,
			"at most 5 files"},
		"gift files":  {`{"rows":[{"key":"s","kind":"gift_card","files":["` + pfA + `"]}]}`, "A gift card has no files"},
		"bad kind":    {`{"rows":[{"key":"s","kind":"service"}]}`, "physical, digital or gift card"},
		"pwyw range":  {`{"rows":[{"key":"s","pwyw_min":-1}]}`, "whole amount"},
		"suggest low": {`{"rows":[{"key":"s","pwyw_min":500,"pwyw_suggested":100}]}`, "suggested"},
	} {
		resp, _ := variantsPost("owner", "p-jumper", c.body)
		if resp.Status != 400 || !strings.Contains(resp.Body, c.want) {
			t.Errorf("%s = %d %s", name, resp.Status, resp.Body)
		}
	}
	if len(h.calls) != 0 {
		t.Errorf("a refusal reached the database: %v", h.calls)
	}
	_ = m
}

func TestAdminVariantsPostEditorNoMediaCall(t *testing.T) {
	h, m := filesShop(t)
	calls := 0
	inner := callHost
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnMediaGet {
			calls++
		}
		return inner(fn, args, out)
	}
	resp, _ := variantsPost("editor", "p-jumper", `{"rows":[{"key":"s","files":["`+pfA+`"]}]}`)
	if resp.Status != 403 || calls != 0 || len(h.calls) != 0 {
		t.Errorf("editor = %d, media calls %d, db calls %d", resp.Status, calls, len(h.calls))
	}
	_ = m
}

func TestAdminVariantsPostMediaHostError(t *testing.T) {
	h, m := filesShop(t)
	m.signErr = nil
	inner := callHost
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnMediaGet {
			return hostErrorf(sdk.ErrUnavailable, "down")
		}
		return inner(fn, args, out)
	}
	resp, _ := variantsPost("owner", "p-jumper", `{"rows":[{"key":"s","files":["`+pfA+`"]}]}`)
	if resp.Status != 503 || len(h.calls) != 0 {
		t.Errorf("host error = %d, db calls %d", resp.Status, len(h.calls))
	}
}

func TestAdminProductGetShowsKindPwywFiles(t *testing.T) {
	rows := strings.Replace(productRowsOwner, `"tracked":true}`, `"tracked":true,"kind":"digital","pwyw_min":300,"pwyw_suggested":500,"files":["`+pfA+`"]}`, 1)
	productHost(t, rows)
	for _, role := range []string{"owner", "editor"} {
		resp, err := productGet(role, "p-jumper")
		if err != nil || resp.Status != 200 {
			t.Fatalf("%s get = %d %v", role, resp.Status, err)
		}
		for _, want := range []string{`"kind":"digital"`, `"pwyw_min":300`, `"pwyw_suggested":500`, `"files":["` + pfA + `"]`} {
			if !strings.Contains(resp.Body, want) {
				t.Errorf("%s body lacks %s: %s", role, want, resp.Body)
			}
		}
	}
}

func TestPGVariantsPostDigital(t *testing.T) {
	e := openPG(t)
	e.entities = func(map[string]any) (string, error) { return productEntry, nil }
	e.media = &fakeMedia{items: map[string]fakeItem{pfA: {Filename: "guide.pdf"}}}
	if resp, _ := productGet("owner", "p-jumper"); resp.Status != 200 {
		t.Fatalf("get = %d %s", resp.Status, resp.Body)
	}
	resp, err := variantsPost("owner", "p-jumper", `{"rows":[{"key":"m","kind":"digital","pwyw_min":300,"pwyw_suggested":500,"files":["`+pfA+`"]}]}`)
	if err != nil || resp.Status != 200 {
		t.Fatalf("save = %d %s %v", resp.Status, resp.Body, err)
	}
	if c := count(t, e, `SELECT count(*) FROM variants WHERE product_id = 'p-jumper' AND key = 'm' AND kind = 'digital'
	  AND pwyw_min = 300 AND pwyw_suggested = 500 AND files = '["`+pfA+`"]'::jsonb`); c != 1 {
		t.Error("digital fields not saved")
	}
	if c := count(t, e, `SELECT count(*) FROM stock WHERE product_id = 'p-jumper' AND variant_key = 'm' AND tracked = false`); c != 1 {
		t.Error("no untracked stock row for the digital variant")
	}
	// A second save keeps the stock row and clears pay what you want.
	if resp, _ := variantsPost("owner", "p-jumper", `{"rows":[{"key":"m","pwyw_min":null,"files":[]}]}`); resp.Status != 200 {
		t.Fatalf("clear = %d %s", resp.Status, resp.Body)
	}
	if c := count(t, e, `SELECT count(*) FROM variants WHERE product_id = 'p-jumper' AND key = 'm' AND kind = 'digital' AND pwyw_min IS NULL AND pwyw_suggested = 500 AND files = '[]'::jsonb`); c != 1 {
		t.Error("clear touched the wrong fields")
	}
}
