package main

import "testing"

// TestPGEnquiryKindsAreData checks migration 007 against a real database: a
// well-formed new kind is stored, a malformed one is refused.
func TestPGEnquiryKindsAreData(t *testing.T) {
	e := openPG(t)
	if _, _, err := insertEnquiry("pg-k1", "listing-finance", route{Kind: "owner"}, "test_drive"); err != nil {
		t.Fatalf("insert kind test_drive: %v", err)
	}
	if n := count(t, e, "SELECT count(*) FROM lst_enquiries WHERE kind = 'test_drive'"); n != 1 {
		t.Errorf("rows with kind test_drive = %d, want 1", n)
	}
	if _, _, err := insertEnquiry("pg-k2", "listing-finance", route{Kind: "owner"}, "Bad Kind"); err == nil {
		t.Error("a malformed kind was accepted")
	}
}
