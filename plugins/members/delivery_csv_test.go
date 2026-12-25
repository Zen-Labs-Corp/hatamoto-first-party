package main

import (
	"encoding/csv"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

func deliveryCSV(method string, user *sdk.HTTPUser, run string) sdk.HTTPResponse {
	q := map[string][]string{"view": {"deliveries"}}
	if run != "" {
		q["run"] = []string{run}
	}
	return do(sdk.HTTPRequest{Method: method, Path: "/admin/members.csv", Pattern: "/admin/members.csv", User: user, Query: q})
}

// A run past the cap is refused with its true size, never cut to the cap.
func TestDeliveriesCSVRefusesPastTheCap(t *testing.T) {
	g := useDeliveryHost(t)
	g.total = runItemsLimit + 300
	res := deliveryCSV("GET", asOwner, "7")
	if res.Status != 413 || !strings.Contains(res.Body, "2300") || strings.Contains(res.Body, "line1") {
		t.Fatalf("%d %s", res.Status, res.Body)
	}
	g.total = runItemsLimit
	if res := deliveryCSV("GET", asOwner, "7"); res.Status != 200 {
		t.Fatalf("at the cap: %d %s", res.Status, res.Body)
	}
}

func TestDeliveriesCSV(t *testing.T) {
	g := useDeliveryHost(t)
	paid := time.Date(2027, 6, 30, 5, 0, 0, 0, time.UTC)
	g.h.db[sqlRunItems] = func([]any) (string, int64, error) {
		return mustJSON([]runItem{
			{Member: 1, Name: "Ada", Email: "ada@example.com", Method: "delivery", State: itemToSend, NameTo: "Ada L", Line1: "1 High St", City: "Town", Postcode: "X1", Country: "GB", PaidThrough: &paid},
			{Member: 2, Name: "=HYPERLINK(\"x\")", Method: "pickup", State: itemToCollect},
			{Member: 3, Name: "Cy", Method: "delivery", State: itemProblem, Reason: reasonNoAddress, Line1: "+1 Main"},
		}), 0, nil
	}
	for _, u := range []*sdk.HTTPUser{asOwner, asEditor} {
		for _, method := range []string{"GET", "HEAD"} {
			res := deliveryCSV(method, u, "7")
			if res.Status != 200 || res.Headers["Content-Disposition"] != `attachment; filename="packing-2027-04-10.csv"` ||
				res.Headers["Cache-Control"] != "no-store" || !strings.HasPrefix(res.Headers["Content-Type"], "text/csv") {
				t.Fatalf("%s %s: %d %v", method, u.Role, res.Status, res.Headers)
			}
		}
	}
	rows, err := csv.NewReader(strings.NewReader(deliveryCSV("GET", asOwner, "7").Body)).ReadAll()
	if err != nil || len(rows) != 4 {
		t.Fatalf("rows %v %v", rows, err)
	}
	if !slices.Equal(rows[0], deliveryCSVHead) || strings.Join(rows[0], ",") != "name,method,state,reason,address_name,line1,line2,city,region,postcode,country,paid_through" {
		t.Fatalf("header %v", rows[0])
	}
	if !slices.Equal(rows[1], []string{"Ada", "delivery", "to_send", "", "Ada L", "1 High St", "", "Town", "", "X1", "GB", "2027-06-30"}) {
		t.Fatalf("row %v", rows[1])
	}
	if rows[2][0] != `'=HYPERLINK("x")` || rows[3][5] != "'+1 Main" || rows[3][3] != "no_address" {
		t.Fatalf("rows %v", rows[2:])
	}
	if strings.Contains(deliveryCSV("GET", asOwner, "7").Body, "example.com") {
		t.Fatal("email in the packing list")
	}
}

func TestDeliveriesCSVRefusals(t *testing.T) {
	useDeliveryHost(t)
	for run, want := range map[string]int{"": 400, "x": 400, "0": 400, "99": 404} {
		if res := deliveryCSV("GET", asOwner, run); res.Status != want {
			t.Errorf("run %q: %d, want %d", run, res.Status, want)
		}
	}
	for _, u := range []*sdk.HTTPUser{asViewer, nil} {
		if res := deliveryCSV("GET", u, "7"); res.Status != http.StatusForbidden {
			t.Errorf("csv for %+v: %d", u, res.Status)
		}
	}
}
