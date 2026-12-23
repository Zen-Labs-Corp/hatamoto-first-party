package main

// videoLinkSQL reads a person's sealed video link ($1 the staff id).
const videoLinkSQL = `SELECT jsonb_build_object('v', (SELECT video_link FROM sbk_staff WHERE id = $1::bigint))`

// videoLinkOf is the video link of a video booking's person, opened. It is ""
// for an in-person booking, a person without a link and every failure (a
// database error or a value that does not open): the link is then left out.
// It is not a field of flowBooking, so no loader that feeds the admin, an
// export or the calendar file can carry it; only the confirmed page, the
// manage page and the confirmation and reminder mails call it.
func videoLinkOf(b *flowBooking) string {
	if b == nil || b.Mode != modeVideo || b.StaffID < 1 {
		return ""
	}
	var out struct {
		V *string `json:"v"`
	}
	if err := dbJSON(videoLinkSQL, &out, b.StaffID); err != nil || out.V == nil || *out.V == "" {
		return ""
	}
	link, ok := openStaff(b.StaffID, *out.V)
	if !ok || !httpsURL(link) {
		return ""
	}
	return link
}
