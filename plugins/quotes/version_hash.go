package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
)

// frozenLine is one line of a sent version as the hash sees it.
type frozenLine struct {
	Description    string `json:"description"`
	QtyH           int64  `json:"qty_h"`
	Unit           string `json:"unit"`
	UnitPriceMinor int64  `json:"unit_price_minor"`
	Optional       bool   `json:"optional"`
	Ticked         bool   `json:"ticked"`
}

// frozenVersion is everything a sent version says. The field order is the
// canonical order of the hash (CONTRACT section 8): never reorder or rename.
type frozenVersion struct {
	Ref               string       `json:"ref"`
	Version           int          `json:"version"`
	Currency          string       `json:"currency"`
	Lines             []frozenLine `json:"lines"`
	TaxRateBP         int          `json:"tax_rate_bp"`
	PricesIncludeTax  bool         `json:"prices_include_tax"`
	DepositRule       string       `json:"deposit_rule"`
	DepositPercent    int          `json:"deposit_percent"`
	DepositFixedMinor int64        `json:"deposit_fixed_minor"`
	ValidUntil        string       `json:"valid_until"`
	Terms             string       `json:"terms"`
	Notice            string       `json:"notice"`
	SubtotalMinor     int64        `json:"subtotal_minor"`
	TaxMinor          int64        `json:"tax_minor"`
	TotalMinor        int64        `json:"total_minor"`
	DepositMinor      int64        `json:"deposit_minor"`
}

// versionHash is the hex SHA-256 of the canonical JSON of v. No lines hash as
// an empty list.
func versionHash(v frozenVersion) string {
	if v.Lines == nil {
		v.Lines = []frozenLine{}
	}
	b, err := json.Marshal(v)
	if err != nil {
		panic("quotes: version hash: " + err.Error())
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
