package main

// checkinToken is the link token of a booking's online check-in: the
// booking's random secret signed with the plugin key under the kind
// "checkin". A booking or calendar token of the same booking does not verify
// as one.
func checkinToken(secret string) (string, error) {
	key, err := hmacSecret()
	if err != nil {
		return "", err
	}
	return signCode(key, kindCheckin, secret), nil
}
