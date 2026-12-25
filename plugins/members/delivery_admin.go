package main

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"hatamoto.dev/sdk"
)

// The Deliveries tab is served by the members routes (the manifest has no room
// for more): GET /admin/members?view=deliveries[&run=<id>] and
// POST /admin/members?view=deliveries with a JSON body holding an op. Owner and
// editor; nothing here reads an amount or a perks code.

// deliveryOp is the body of a POST. Its keys follow the contract column names.
type deliveryOp struct {
	Op     string `json:"op"`
	Tier   int64  `json:"tier"`
	Name   string `json:"name"`
	Date   string `json:"date"`
	Run    int64  `json:"run"`
	Member int64  `json:"member"`
}

// runCounts is how many items of a run are in each state.
type runCounts struct {
	ToSend    int `json:"to_send"`
	Sent      int `json:"sent"`
	ToCollect int `json:"to_collect"`
	Collected int `json:"collected"`
	Hold      int `json:"hold"`
	Problem   int `json:"problem"`
}

func countItems(items []runItem) runCounts {
	var c runCounts
	for _, it := range items {
		switch it.State {
		case itemToSend:
			c.ToSend++
		case itemSent:
			c.Sent++
		case itemToCollect:
			c.ToCollect++
		case itemCollected:
			c.Collected++
		case itemHold:
			c.Hold++
		case itemProblem:
			c.Problem++
		}
	}
	return c
}

// deliveryFail maps a store error to the answer; host text never reaches the client.
func deliveryFail(area string, err error) sdk.HTTPResponse {
	switch {
	case errors.Is(err, errRunMissing):
		return failReply(http.StatusNotFound, "No such run.")
	case errors.Is(err, errRunClosed):
		return failReply(http.StatusConflict, "This run is closed.")
	}
	logWarn("deliveries: " + area + " " + hostCode(err))
	return unavailable()
}

func serveAdminDeliveries(r sdk.HTTPRequest) sdk.HTTPResponse {
	return adminRoute(r, func(r sdk.HTTPRequest) sdk.HTTPResponse {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			return failReply(http.StatusMethodNotAllowed, "method not allowed")
		}
		if v := first(r.Query["run"]); v != "" {
			id, err := strconv.ParseInt(v, 10, 64)
			if err != nil || id < 1 {
				return badRequest("bad run")
			}
			return serveDeliveryRun(id)
		}
		tiers, err := deliveryTiers()
		if err != nil {
			return deliveryFail("tiers", err)
		}
		runs, err := listRuns()
		if err != nil {
			return deliveryFail("runs", err)
		}
		if tiers == nil {
			tiers = []deliveryTier{}
		}
		if runs == nil {
			runs = []runRow{}
		}
		return jsonReply(http.StatusOK, map[string]any{"ok": true, "tiers": tiers, "runs": runs})
	})
}

func serveDeliveryRun(id int64) sdk.HTTPResponse {
	run, err := runByID(id)
	if err != nil {
		return deliveryFail("run", err)
	}
	items, err := runItems(id)
	if err != nil {
		return deliveryFail("items", err)
	}
	if items == nil {
		items = []runItem{}
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "run": run, "counts": countItems(items), "items": items})
}

func serveAdminDeliveryAction(r sdk.HTTPRequest) sdk.HTTPResponse {
	return adminRoute(r, func(r sdk.HTTPRequest) sdk.HTTPResponse {
		var in deliveryOp
		if bad := adminBody(r, &in); bad != nil {
			return *bad
		}
		switch in.Op {
		case "create":
			return createDeliveryRun(in)
		case "sent", "ready", "collected", "sent_all", "ready_all":
			return serveDeliveryMark(in)
		case "refresh", "close", "reopen":
			if in.Run < 1 {
				return badRequest("bad run")
			}
			var err error
			switch in.Op {
			case "refresh":
				err = refreshRun(in.Run)
			case "close":
				err = closeRun(in.Run)
			default:
				err = reopenRun(in.Run)
			}
			if err != nil {
				return deliveryFail(in.Op, err)
			}
			return jsonReply(http.StatusOK, map[string]any{"ok": true})
		}
		return badRequest("bad op")
	})
}

func createDeliveryRun(in deliveryOp) sdk.HTTPResponse {
	if _, ok := cleanRunName(in.Name); !ok {
		return badRequest("The name needs 1 to 80 characters.")
	}
	if _, err := time.Parse(runDateLayout, in.Date); err != nil {
		return badRequest("The date needs the form YYYY-MM-DD.")
	}
	t, err := tierByID(in.Tier)
	if err != nil {
		return deliveryFail("tier", err)
	}
	if t == nil {
		return failReply(http.StatusNotFound, "No such tier.")
	}
	if !t.delivers() {
		return badRequest("This tier has no delivery or pickup.")
	}
	id, err := createRun(t.ID, in.Name, in.Date)
	if err != nil {
		return deliveryFail("create", err)
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "id": id})
}
