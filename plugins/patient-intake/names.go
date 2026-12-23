package main

const routePrefix = "/p/patient-intake"

// Public page paths and the query keys the page filter may read.
const (
	pathIntake = "/intake"
	pathDone   = "/intake/done"

	qToken = "t"
	qStep  = "step"
	qForm  = "f"
)

const cronUpkeep = "upkeep"

// Form status words (pti_forms.status).
const (
	statusDraft    = "draft"
	statusLive     = "live"
	statusArchived = "archived"
)

// Field types of a form definition.
const (
	typeText      = "text"
	typeTextarea  = "textarea"
	typeChoice    = "choice"
	typeMulti     = "multi"
	typeYesNo     = "yesno"
	typeScale     = "scale"
	typeDate      = "date"
	typeNumber    = "number"
	typePhone     = "phone"
	typeEmail     = "email"
	typeAddress   = "address"
	typeConsent   = "consent"
	typeSignature = "signature"
)

// The person key lives sealed in pti_meta under metaPersonKey.
const (
	metaPersonKey    = "person-key"
	personKeyContext = "meta:person-key"
)
