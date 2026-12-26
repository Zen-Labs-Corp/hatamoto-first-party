package main

import "testing"

// oldListExtrasSQL is the statement before the used quantities were aggregated
// once per request; the new one must answer the same.
const oldListExtrasSQL = `SELECT COALESCE(jsonb_agg(jsonb_build_object(
  'id', e.id, 'code', e.code, 'name', e.name, 'unit', e.unit, 'price_cents', e.price_cents,
  'cap_per_night', e.cap_per_night,
  'left', CASE WHEN e.cap_per_night IS NULL THEN -1 ELSE GREATEST(0, (
      SELECT min(e.cap_per_night - COALESCE((SELECT sum(be.qty) FROM stay_booking_extras be
      JOIN stay_bookings b ON b.id = be.booking_id
      WHERE be.extra_id = e.id AND b.status IN ('held', 'confirmed', 'arrived')
        AND b.check_in <= d.night::date AND b.check_out > d.night::date), 0))
      FROM generate_series($1::date, $2::date - 1, interval '1 day') AS d(night))) END
) ORDER BY e.sort, e.id), '[]'::jsonb)
FROM (SELECT * FROM stay_extras WHERE active ORDER BY sort, id LIMIT 50) e`

func TestPGListExtrasMatchesOldStatement(t *testing.T) {
	e := openPG(t)
	seed(t, e, `INSERT INTO stay_extras (code, name, price_cents, unit, cap_per_night) VALUES
		('parking', 'Parking', 1800, 'night', 3), ('late', 'Late', 2500, 'stay', NULL)`)
	seed(t, e, `INSERT INTO stay_bookings (code, secret, pay_code, status, room_type_id, check_in, check_out, adults)
		VALUES ('AA-1111', repeat('a', 32), 'sbpaycode0001', 'confirmed', 'r', '2027-05-10', '2027-05-12', 2),
		       ('AA-2222', repeat('b', 32), 'sbpaycode0002', 'held', 'r', '2027-05-11', '2027-05-13', 2),
		       ('AA-3333', repeat('c', 32), 'sbpaycode0003', 'cancelled', 'r', '2027-05-10', '2027-05-14', 2)`)
	pid := count(t, e, `SELECT id FROM stay_extras WHERE code = 'parking'`)
	// Nights 10-11 carry 2, nights 11-12 carry 1; the cancelled booking carries 5.
	seed(t, e, `INSERT INTO stay_booking_extras (booking_id, extra_id, qty, unit_cents, total_cents)
		SELECT id, $1, CASE code WHEN 'AA-1111' THEN 2 WHEN 'AA-2222' THEN 1 ELSE 5 END, 1800, 3600 FROM stay_bookings`, pid)

	for _, tc := range []struct {
		in, out string
		want    int // parking left
	}{
		{"2027-05-10", "2027-05-13", 0}, // night 11 carries 3 of 3
		{"2027-05-10", "2027-05-11", 1}, // night 10 only: 2 of 3
		{"2027-05-12", "2027-05-13", 2}, // night 12: 1 of 3
		{"2027-05-13", "2027-05-15", 3}, // free
	} {
		var got, old []extra
		if err := dbJSON(listExtrasSQL, &got, tc.in, tc.out); err != nil {
			t.Fatal(err)
		}
		if err := dbJSON(oldListExtrasSQL, &old, tc.in, tc.out); err != nil {
			t.Fatal(err)
		}
		if len(got) != 2 || len(old) != 2 {
			t.Fatalf("%s..%s: %d new, %d old extras, want 2", tc.in, tc.out, len(got), len(old))
		}
		for i := range got {
			if got[i].Code != old[i].Code || got[i].Left != old[i].Left {
				t.Errorf("%s..%s: new %s left %d, old %s left %d", tc.in, tc.out, got[i].Code, got[i].Left, old[i].Code, old[i].Left)
			}
			switch got[i].Code {
			case "parking":
				if got[i].Left != tc.want {
					t.Errorf("%s..%s: parking left = %d, want %d", tc.in, tc.out, got[i].Left, tc.want)
				}
			case "late":
				if got[i].Left != -1 {
					t.Errorf("%s..%s: uncapped left = %d, want -1", tc.in, tc.out, got[i].Left)
				}
			}
		}
	}
}
