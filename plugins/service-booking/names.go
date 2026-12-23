package main

// Every contract string of the public flow lives here: paths, routes, query
// keys, steps, token kinds and mail kinds.

const (
	routePrefix = "/p/service-booking"

	pathSlots     = "/appointments"
	pathDetails   = "/appointments/details"
	pathConfirmed = "/appointments/confirmed"
	pathManage    = "/my-appointment"

	routeHold    = "/book/hold"
	routeDetails = "/book/details"
	routeConfirm = "/book/confirm"
	routeMove    = "/my-booking/move"
	routeCancel  = "/my-booking/cancel"
	routeICS     = "/ics/{token}"
)

// Query keys of the pages.
const (
	qService  = "service"
	qStaff    = "staff"
	qDate     = "date"
	qToken    = "t"
	qStep     = "step"
	qPostcode = "postcode"
	qMode     = "mode"
)

// Appointment modes of a service (and, for a booking, in_person or video) and
// the prerequisite rules.
const (
	modeInPerson      = "in_person"
	modeVideo         = "video"
	modeEither        = "either"
	requiresOffer     = "offer"
	requiresOnlyAfter = "only_after"
)

// Steps: the notice a redirect asks the page to show.
const (
	stepTaken   = "taken"
	stepExpired = "expired"
	stepUsed    = "used" // the form token already made a hold
	stepCall    = "call"
	stepPast    = "past" // the visit has started: no move, no cancel online
	stepBusy    = "busy"
	stepGone    = "gone"
	stepFix     = "fix"
	stepOutside = "outside" // the postcode is outside the published areas
	stepAddress = "address" // the address of a visit is missing or too long
	stepTest    = "test"
	stepFirst   = "first"   // a follow-up with no record of its prerequisite
	stepBirth   = "birth"   // the birth date is required and missing
	stepBadDate = "baddate" // the birth date is not a real date in range

	stepMoved     = "moved"     // the manage page confirms a move
	stepCancelled = "cancelled" // the manage page confirms a cancellation
	stepMove      = "move"      // the manage page shows the times to move to
	stepCancel    = "cancel"    // the manage page asks to confirm a cancellation
)

// Token kinds: the kind is inside the MAC, so a token of one kind never opens
// another.
const (
	kindHold    = "hold"
	kindBooking = "booking"
	kindICS     = "ics"
)

// Mail kinds of sbk_mail_queue.
const (
	mailConfirmation = "confirmation"
	mailReminder     = "reminder"
	mailChanged      = "changed"
	mailCancelled    = "cancelled"
	mailOwner        = "owner_notice"
	mailAfterVisit   = "after_visit"
)

const (
	maxServices   = 4  // services in one visit
	maxLiveHolds  = 30 // live holds on the whole site, at least
	holdsPerStaff = 6  // live holds the site allows per active bookable person
)

// Payment routes and mail kinds (contract sections 7 and 14).
const (
	routePay     = "/book/pay"
	routeWebhook = "/stripe/webhook"

	mailPaymentLink = "payment_link"
	mailNoShowFee   = "no_show_fee"
)

// Gift voucher paths, routes, steps, token kind and mail kinds (contract
// sections 4, 6, 15, 16 and 25).
const (
	pathGifts   = "/gift-vouchers"
	pathVoucher = "/voucher"

	routeVoucherBuy   = "/vouchers/buy"
	routeVoucherCheck = "/vouchers/check"

	kindVoucher = "voucher"

	mailVoucherReceipt = "voucher_receipt"
	mailVoucherGift    = "voucher_gift"

	stepPay              = "pay" // the check form lives on step=pay
	stepVoucherOK        = "voucher_ok"
	stepVoucherBad       = "voucher_bad"
	stepVoucherExpired   = "voucher_expired"
	stepVoucherBlocked   = "voucher_blocked"
	stepVoucherPaying    = "voucher_paying"
	stepVoucherNoDeposit = "voucher_nodeposit"
	stepVoucherChanged   = "voucher_changed"
	stepAmount           = "amount"
	stepRecipient        = "recipient"
	stepPayFail          = "payfail"
)
