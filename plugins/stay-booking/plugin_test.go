package main

import (
	"encoding/json"
	"testing"
)

func TestSettingsDefaults(t *testing.T) {
	var got settings
	if err := json.Unmarshal([]byte(`{}`), &got); err != nil {
		t.Fatal(err)
	}
	want := settings{
		Currency: "EUR", CheckinFrom: "15:00", CheckoutBy: "11:00",
		PricesIncludeTax: true, CityTaxMaxNights: 7, CityTaxCollect: "hotel",
		ChildFreeUnderAge: 4, HoldMinutes: 30, RetentionBookingDays: 1095,
		MaxHotelPayPerEmail: 3, GuideDaysBefore: 7,
	}
	if got != want {
		t.Fatalf("defaults = %+v, want %+v", got, want)
	}
}
