package main

// dirViewer is who looks at the directory.
type dirViewer struct {
	MemberID  int64
	Anonymous bool   // no signed-in member
	Current   bool   // an active member who holds a current plan
	CSRF      string // the session's token, for the listing form
}

// directoryViewer resolves the viewer from a session (nil for a visitor).
// "Current" is the same rule as the paid access level: holdsPaid, and the
// member's status is active. A free sign-up is never current. A plan that
// cannot be read counts as not current.
func directoryViewer(sess *session, s settings) dirViewer {
	if sess == nil {
		return dirViewer{Anonymous: true}
	}
	v := dirViewer{MemberID: sess.MemberID, CSRF: sess.CSRF}
	if sess.Status != "active" {
		return v
	}
	p, err := planOf(sess.MemberID)
	if err != nil {
		logWarn("directory: plan " + hostCode(err))
		return v
	}
	v.Current, _ = holdsPaid(p, now(), s.graceDays())
	return v
}

// canList says whether the viewer may publish a listing: a free sign-up cannot.
func canList(v dirViewer) bool { return v.Current }
