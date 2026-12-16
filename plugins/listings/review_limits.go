package main

import "hatamoto.dev/sdk"

// Hard-coded daily caps of the review routes (not settings). They are counted
// per day on lst_review_limits, before any insert or mail.
const (
	reviewsPerEmailDay   = 3   // reviews for one email address
	reviewsPerEntryDay   = 20  // reviews for one entry
	reviewsPerNetworkDay = 20  // reviews from one network
	reviewsGlobalDay     = 300 // reviews on the whole site, only when the host gives no visitor key
	reportsPerEmailDay   = 10  // reports from one email address
	reportsPerVisitorDay = 10  // reports from one visitor
)

// reviewLimitHit counts one use of a key today and reports whether it is still
// under max. Only the keyed hash is stored.
func reviewLimitHit(kind, keyHash string, max int) (bool, error) {
	n, err := dbExecN(`INSERT INTO lst_review_limits (key_hash, kind, day, count) VALUES ($1, $2, current_date, 1)
 ON CONFLICT (kind, key_hash, day) DO UPDATE SET count = lst_review_limits.count + 1 WHERE lst_review_limits.count < $3`, keyHash, kind, max)
	return n > 0, err
}

type reviewLimit struct {
	kind, domain, value string
	max                 int
}

// countLimits counts one use of every limit and stops at the first spent one.
// under is false when a limit is spent; err is a host failure.
func countLimits(key []byte, limits []reviewLimit) (under bool, err error) {
	for _, l := range limits {
		ok, err := reviewLimitHit(l.kind, keyedHash(key, l.domain, l.value), l.max)
		if err != nil || !ok {
			return false, err
		}
	}
	return true, nil
}

// reviewLimits counts one new review: per email, per entry, per visitor and
// network, and one whole-site bucket when the host gives neither key.
func reviewLimits(key []byte, r sdk.HTTPRequest, email, entry string, s settings) (under bool, err error) {
	limits := []reviewLimit{
		{"email", "review-email", email, reviewsPerEmailDay},
		{"entry", "review-entry", entry, reviewsPerEntryDay},
	}
	if r.AddrKey == "" && r.NetKey == "" {
		limits = append(limits, reviewLimit{"glob", "review-glob", "", reviewsGlobalDay})
	}
	if r.AddrKey != "" {
		limits = append(limits, reviewLimit{"addr", "review-addr", r.AddrKey, s.ReviewsPerVisitorDay})
	}
	if r.NetKey != "" {
		limits = append(limits, reviewLimit{"net", "review-net", r.NetKey, reviewsPerNetworkDay})
	}
	return countLimits(key, limits)
}

// reportLimits counts one report: per email and, when the host gives a visitor
// or network key, per visitor.
func reportLimits(key []byte, r sdk.HTTPRequest, email string) (under bool, err error) {
	limits := []reviewLimit{{"report", "report-email", email, reportsPerEmailDay}}
	if v := r.AddrKey + r.NetKey; v != "" {
		limits = append(limits, reviewLimit{"report", "report-addr", v, reportsPerVisitorDay})
	}
	return countLimits(key, limits)
}
