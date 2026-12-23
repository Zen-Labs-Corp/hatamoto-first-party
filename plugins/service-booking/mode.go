package main

// serviceModes reports whether every service can be held in person and
// whether every service can be held by video. A visit at the customer's
// address is never by video.
func serviceModes(services []availService) (inPerson, video bool) {
	inPerson, video = true, true
	for _, s := range services {
		inPerson = inPerson && s.Mode != modeVideo
		video = video && (s.Mode == modeVideo || s.Mode == modeEither) && s.Location != locCustomer
	}
	return inPerson, video
}

// askedMode is the mode a query or form value names: in_person, video or ""
// for anything else.
func askedMode(v string) string {
	if v == modeInPerson || v == modeVideo {
		return v
	}
	return ""
}

// pageMode is the mode the slots page shows: the asked one when every service
// allows it, else the one the services allow. choice is true when the client
// may pick either. ok is false when no mode fits every service.
func pageMode(services []availService, asked string) (mode string, choice, ok bool) {
	in, vid := serviceModes(services)
	switch {
	case in && vid:
		if asked == modeVideo {
			return modeVideo, true, true
		}
		return modeInPerson, true, true
	case in:
		return modeInPerson, false, true
	case vid:
		return modeVideo, false, true
	}
	return "", false, false
}

// holdMode is the mode of a hold post (plan: a service that is only in person
// forces it, only video forces video, either takes the form's mode, missing =
// in person). ok is false for a value that is neither mode, for video asked
// when a service is only in person, and for services no one mode fits.
func holdMode(services []availService, formMode string) (string, bool) {
	if formMode != "" && askedMode(formMode) == "" {
		return "", false
	}
	in, vid := serviceModes(services)
	switch {
	case formMode == modeVideo && !vid:
		return "", false
	case formMode == modeVideo:
		return modeVideo, true
	case in:
		return modeInPerson, true
	case vid:
		return modeVideo, true
	}
	return "", false
}

// bookingMode is a booking's mode, in person when unset.
func bookingMode(m string) string {
	if m == modeVideo {
		return modeVideo
	}
	return modeInPerson
}
