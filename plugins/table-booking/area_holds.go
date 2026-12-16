package main

// placeHoldSQL ($1 enquiry id) inserts the enquiry's hold from its resolved
// scope; no row when it has none. The date is the enquiry's own.
const placeHoldSQL = `WITH h AS (INSERT INTO tb_area_holds (enquiry_id, day, area_id, all_areas)
  SELECT id, day, CASE WHEN hold_all THEN NULL ELSE hold_area_id END, hold_all FROM tb_enquiries
  WHERE id = $1::bigint AND (hold_all OR hold_area_id IS NOT NULL)
  ON CONFLICT ON CONSTRAINT tb_area_holds_enquiry_key DO NOTHING RETURNING 1)
SELECT jsonb_build_object('n', (SELECT count(*) FROM h))`

// releaseHoldSQL ($1 enquiry id) deletes the enquiry's hold.
const releaseHoldSQL = `WITH d AS (DELETE FROM tb_area_holds WHERE enquiry_id = $1::bigint RETURNING 1)
SELECT jsonb_build_object('n', (SELECT count(*) FROM d))`

// placeHold gives the enquiry its hold and reports whether a row was added.
func placeHold(id int64) (bool, error) { return holdCount(placeHoldSQL, id) }

// releaseHold removes the enquiry's hold and reports whether a row was removed.
func releaseHold(id int64) (bool, error) { return holdCount(releaseHoldSQL, id) }

func holdCount(sql string, id int64) (bool, error) {
	var res struct {
		N int64 `json:"n"`
	}
	if err := dbJSON(sql, &res, id); err != nil {
		return false, err
	}
	return res.N > 0, nil
}
