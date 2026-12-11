package main

import (
	"encoding/json"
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
