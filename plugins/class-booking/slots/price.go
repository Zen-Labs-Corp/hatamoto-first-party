package slots

import "time"

// Price is the price of one booking in cents: hours x hour price, rounded half
// up to a cent, capped by the half-day price when length <= 4 h and by the day
// price. A nil cap means none; the cheaper applies.
func Price(length time.Duration, hour int64, halfDay, day *int64) int64 {
	mins := int64(length / time.Minute)
	p := (hour*mins + 30) / 60
	if halfDay != nil && length <= 4*time.Hour && *halfDay < p {
		p = *halfDay
	}
	if day != nil && *day < p {
		p = *day
	}
	return p
}
