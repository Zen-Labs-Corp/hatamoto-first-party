package main

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func adminClaim(t *testing.T, id int64, action string) (int, map[string]any) {
	t.Helper()
	return enqPost(t, "/admin/claims/{id}/{action}", map[string]string{"id": fmt.Sprint(id), "action": action}, owner, "")
}

func claimStatus(t *testing.T, e *pgEnvT, id int64) string {
	t.Helper()
	var s string
	if err := dbJSON(`SELECT to_jsonb(status) FROM lst_claims WHERE id = $1::bigint`, &s, id); err != nil {
		t.Fatal(err)
	}
	return s
}

func entryClaimed(t *testing.T, e *pgEnvT, entity string) bool {
	return count(t, e, `SELECT count(*) FROM lst_entries WHERE entity_id = $1 AND claimed`, entity) == 1
}

func TestPGAdminClaimTransitions(t *testing.T) {
	e := openPG(t)
	mm := recordMail(t)
	ids := pgSeedClaims(t, e, "a1", 2)
	if code, body := adminClaim(t, ids[0], "approve"); code != http.StatusOK || body["status"] != "approved" {
		t.Fatalf("approve = %d %v", code, body)
	}
	if claimStatus(t, e, ids[0]) != "approved" || !entryClaimed(t, e, "a1") {
		t.Fatal("approve did not claim the entry")
	}
	if len(mm.sent) != 1 || mm.sent[0].To != "a1-c0@example.com" || !strings.Contains(mm.sent[0].Text, "was approved.") {
		t.Fatalf("mail = %+v", mm.sent)
	}
	if code, _ := adminClaim(t, ids[0], "approve"); code != http.StatusConflict {
		t.Errorf("second approve = %d, want 409", code)
	}
	if code, _ := adminClaim(t, ids[1], "reject"); code != http.StatusOK || claimStatus(t, e, ids[1]) != "rejected" {
		t.Errorf("reject failed")
	}
	if code, _ := adminClaim(t, ids[1], "reject"); code != http.StatusConflict {
		t.Errorf("second reject = %d, want 409", code)
	}
	if code, _ := adminClaim(t, ids[0], "revoke"); code != http.StatusOK || claimStatus(t, e, ids[0]) != "revoked" {
		t.Errorf("revoke failed")
	}
	if entryClaimed(t, e, "a1") {
		t.Error("entry still claimed after the last revoke")
	}
	if code, _ := adminClaim(t, ids[0], "revoke"); code != http.StatusConflict {
		t.Errorf("second revoke = %d, want 409", code)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_claims WHERE status IN ('rejected','revoked') AND decided_by = 'owner'`); n != 2 {
		t.Errorf("decided_by owner rows = %d, want 2", n)
	}
}

func TestPGAdminClaimRejectDeletesCode(t *testing.T) {
	e := openPG(t)
	recordMail(t)
	ids := pgSeedClaims(t, e, "a2", 1)
	seed(t, e, `INSERT INTO lst_claim_codes (claim_id, code_hash, expires_at) VALUES ($1, 'h', now() + interval '1 hour')`, ids[0])
	seed(t, e, `UPDATE lst_claims SET status = 'waiting' WHERE id = $1`, ids[0])
	if code, _ := adminClaim(t, ids[0], "reject"); code != http.StatusOK {
		t.Fatalf("reject = %d", code)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_claim_codes`); n != 0 {
		t.Errorf("code rows = %d, want 0", n)
	}
}

func TestPGAdminClaimFullThenTransfer(t *testing.T) {
	e := openPG(t)
	recordMail(t)
	ids := pgSeedClaims(t, e, "a3", 4)
	for _, id := range ids[:3] {
		if code, _ := adminClaim(t, id, "approve"); code != http.StatusOK {
			t.Fatalf("approve %d = %d", id, code)
		}
	}
	code, body := adminClaim(t, ids[3], "approve")
	if code != http.StatusConflict || !strings.Contains(fmt.Sprint(body["error"]), "Revoke one first") {
		t.Fatalf("full approve = %d %v", code, body)
	}
	if code, _ := adminClaim(t, ids[3], "transfer"); code != http.StatusOK {
		t.Fatalf("transfer = %d", code)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_claims WHERE entity_id = 'a3' AND status = 'approved'`); n != 1 {
		t.Errorf("approved after transfer = %d, want 1", n)
	}
	if claimStatus(t, e, ids[3]) != "approved" || claimStatus(t, e, ids[0]) != "revoked" || !entryClaimed(t, e, "a3") {
		t.Error("transfer left the wrong claims")
	}
	// Transfer on an approved claim keeps only that one.
	if code, _ := adminClaim(t, ids[3], "transfer"); code != http.StatusOK || claimStatus(t, e, ids[3]) != "approved" {
		t.Errorf("repeat transfer = %d", code)
	}
}

func TestPGAdminListsAndDeleteContributor(t *testing.T) {
	e := openPG(t)
	recordMail(t)
	ids := pgSeedClaims(t, e, "a4", 2)
	seed(t, e, `UPDATE lst_claims SET status = 'waiting' WHERE id = $1`, ids[1])
	seed(t, e, `INSERT INTO lst_claim_notes (claim_id, note) VALUES ($1, 'owner since 2019')`, ids[1])
	if code, _ := adminClaim(t, ids[0], "approve"); code != http.StatusOK {
		t.Fatal("approve failed")
	}
	code, body := enqGet(t, "/admin/claims", owner, nil)
	counts, _ := body["counts"].(map[string]any)
	if code != http.StatusOK || body["total"] != float64(1) || counts["waiting"] != float64(1) || counts["approved"] != float64(1) {
		t.Fatalf("waiting list = %d %v", code, body)
	}
	rows, _ := body["rows"].([]any)
	row, _ := rows[0].(map[string]any)
	if row["note"] != "owner since 2019" || row["email"] != "a••••@example.com" {
		t.Errorf("row = %v", row)
	}
	_, body = enqGet(t, "/admin/claims", owner, map[string][]string{"status": {"approved"}})
	rows, _ = body["rows"].([]any)
	if row, _ = rows[0].(map[string]any); row["auto"] != false {
		t.Errorf("owner approval marked automatic: %v", row)
	}
	seed(t, e, `UPDATE lst_claims SET decided_by = '' WHERE id = $1`, ids[0])
	_, body = enqGet(t, "/admin/claims", owner, map[string][]string{"status": {"approved"}})
	rows, _ = body["rows"].([]any)
	if row, _ = rows[0].(map[string]any); row["auto"] != true {
		t.Errorf("automatic approval not marked: %v", row)
	}
	code, body = enqGet(t, "/admin/contributors", owner, nil)
	if code != http.StatusOK || body["total"] != float64(2) {
		t.Fatalf("contributors = %d %v", code, body)
	}
	if strings.Contains(jsonText(body), "a4-c") {
		t.Errorf("contributors leak an address: %v", body)
	}
	var cid int64
	if err := dbJSON(`SELECT to_jsonb(contributor_id) FROM lst_claims WHERE id = $1::bigint`, &cid, ids[0]); err != nil {
		t.Fatal(err)
	}
	seed(t, e, `INSERT INTO lst_sessions (sid_hash, contributor_id, expires_at) VALUES ('s1', $1, now() + interval '1 day')`, cid)
	if code, _ := enqPost(t, "/admin/contributors/{id}/{action}", map[string]string{"id": fmt.Sprint(cid), "action": "delete"}, owner, ""); code != http.StatusOK {
		t.Fatalf("delete = %d", code)
	}
	if n := count(t, e, `SELECT (SELECT count(*) FROM lst_contributors WHERE id = $1) + (SELECT count(*) FROM lst_claims WHERE contributor_id = $1) + (SELECT count(*) FROM lst_sessions WHERE contributor_id = $1)`, cid); n != 0 {
		t.Errorf("rows left after delete: %d", n)
	}
	if entryClaimed(t, e, "a4") {
		t.Error("entry still claimed after its only manager was deleted")
	}
	if n := count(t, e, `SELECT count(*) FROM lst_claim_notes`); n != 1 {
		t.Errorf("notes = %d, want the other claim's note kept", n)
	}
}
