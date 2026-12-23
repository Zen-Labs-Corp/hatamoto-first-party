package main

import "time"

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

// The link keys live sealed in pti_meta; the pairing mark is plain: the slug
// of the form a link with the current key last opened (CONTRACT sections 9, 10).
const (
	metaLinkKey        = "link-key"
	metaLinkKeyPrev    = "link-key-prev"
	metaLinkOpened     = "link-opened"
	linkKeyContext     = "meta:link-key"
	linkKeyPrevContext = "meta:link-key-prev"
	linkOverlap        = 24 * time.Hour
)

// Public route paths (under routePrefix) of the form pages.
const (
	routeStart = "/start"
	routeStep  = "/step"
	routeSign  = "/sign"

	routeUnchanged = "/unchanged"
)

// placeholderAnchor marks the placeholder block of the intake page (CONTRACT
// section 4); the page filter replaces it.
const placeholderAnchor = "patient-intake"

// Section types the plugin renders.
const (
	secStep      = "pti_step"
	secDone      = "pti_done"
	secNotice    = "pti_notice"
	secUnchanged = "pti_unchanged"
	secCTA       = "intake_cta"
)

// Post field names of the step form.
const (
	pGo   = "go"
	pName = "_name"
	pSign = "_sign"

	prefixAnswer   = "a."
	prefixFollowUp = "m."
)

// Values of the pGo post field.
const (
	goNext = "next"
	goBack = "back"
	goSave = "save"

	// Values of the pGo field of the "anything changed?" form.
	goSame    = "same"
	goChanged = "changed"
)

// draftDays is how long a draft and its link stay valid after the last save.
const draftDays = 7

// Consent keys and field keys the plugin gives a meaning.
const (
	consentNews     = "news"
	consentGuardian = "guardian"
	birthKeyField   = "birth_date"
)
