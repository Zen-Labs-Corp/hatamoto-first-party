package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func TestVoucherConstraintMatchers(t *testing.T) {
	inv := func(msg string) error { return &sdk.HostError{Code: sdk.ErrInvalidArgument, Message: msg} }
	code := inv(`database: duplicate key value violates unique constraint "sbk_vouchers_code_key"`)
	form := inv(`database: duplicate key value violates unique constraint "sbk_vouchers_form_token_key"`)
	other := inv(`database: duplicate key value violates unique constraint "sbk_bookings_ref_key"`)
	unavailable := &sdk.HostError{Code: sdk.ErrUnavailable, Message: "sbk_vouchers_code_key"}
	if !isVoucherCodeTaken(code) || isVoucherCodeTaken(form) || isVoucherCodeTaken(other) || isVoucherCodeTaken(unavailable) || isVoucherCodeTaken(nil) {
		t.Error("isVoucherCodeTaken does not match exactly the code constraint")
	}
	if !isVoucherFormUsed(form) || isVoucherFormUsed(code) || isVoucherFormUsed(unavailable) || isVoucherFormUsed(nil) {
		t.Error("isVoucherFormUsed does not match exactly the form token constraint")
	}
	// A voucher collision is not a lost booking race: afterConfirm reads that as "time taken".
	if isLostRace(code) || isLostRace(form) {
		t.Error("isLostRace must not match voucher constraints")
	}
}

func TestVoucherSQLGuardWords(t *testing.T) {
	for _, sql := range []string{spendSQL, voucherByCodeSQL, voucherBySecretSQL, voucherBalanceSQL} {
		assertGuardWords(t, sql)
		if strings.Contains(sql, ";") || strings.Contains(sql, "--") {
			t.Errorf("SQL holds ; or --: %.60q", sql)
		}
	}
	if strings.Contains(voucherColumns, "secret") {
		t.Error("the voucher lookups must not answer the secret")
	}
}

// TestVoucherLedgerAppendOnly: no SQL of the plugin changes or removes a row of
// the voucher ledger; corrections are new rows.
func TestVoucherLedgerAppendOnly(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("no sources: %v", err)
	}
	bad := regexp.MustCompile(`(?i)(update\s+sbk_voucher_ledger|delete\s+from\s+sbk_voucher_ledger|truncate\s+(table\s+)?sbk_voucher_ledger)`)
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if m := bad.FindString(string(raw)); m != "" {
			t.Errorf("%s: %q", f, m)
		}
	}
}

func TestRedeemVoucherRefusesBadInput(t *testing.T) {
	newFakeHost(t)
	for _, in := range []redeemIn{{VoucherID: 1, Cents: 0}, {VoucherID: 1, Cents: -5}} {
		if out, err := redeemVoucher(in); err != nil || out.Spent || out.Why != "amount" {
			t.Errorf("redeem %+v = %+v, %v", in, out, err)
		}
	}
	if out, err := redeemVoucher(redeemIn{Code: "not a code", Cents: 5}); err != nil || out.Spent || out.Why != "unknown" {
		t.Errorf("a code that cannot be one = %+v, %v", out, err)
	}
}
