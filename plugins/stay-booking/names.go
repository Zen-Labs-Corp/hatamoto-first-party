package main

// Every string the booking flow consumes from the contract (CONTRACT.md) lives
// here, so a rename is one edit.
const (
	// Page paths (contract section 5). The check-in paths belong to a later
	// part and are passed through.
	pathBook        = "/book"
	pathDetails     = "/book/details"
	pathConfirmed   = "/book/confirmed"
	pathManage      = "/my-booking"
	pathStay        = "/my-stay"
	pathCheckIn     = "/check-in"
	pathCheckInDone = "/check-in/done"

	// page_query keys (contract section 6): exactly nine.
	qCheckin  = "checkin"
	qCheckout = "checkout"
	qAdults   = "adults"
	qChildren = "children"
	qRoom     = "room"
	qRate     = "rate" // rate plan code; offer links use it too
	qToken    = "t"
	qStep     = "step"
	qGuest    = "guest" // used by check-in only

	// step values the flow uses on /book, /book/details and /my-booking.
	stepTaken     = "taken"
	stepNoRate    = "no_rate" // the hold form came back without a usable rate
	stepRule      = "rule"    // a stay rule (weekday, length, gap) refused the dates
	stepExtraFull = "extra_full"
	stepPay       = "pay"
	stepInvalid   = "invalid"   // the details form was refused
	stepHotelCap  = "hotel_cap" // too many pay at hotel bookings for the address today
	stepCancelled = "cancelled"
	stepAsked     = "asked"
	stepTryAgain  = "tryagain"

	// Steps of the balance payment (manage page).
	stepBalancePay  = "balance_pay"  // a balance session is open: "Continue to payment"
	stepBalanceDone = "balance_done" // back from Stripe
	stepBalanceFail = "balance_fail" // the payment could not be opened

	// Form fields of the POST bodies (not page_query keys).
	fRate   = "rate"
	fExtra  = "extra"
	fIntent = "intent" // cancel or ask

	// Placeholder block the page hook replaces (CONTRACT.md section 19).
	placeholderAnchor = "stay-booking"
	placeholderType   = "stay_booking"

	// Public routes (contract section 7), served at routePrefix + path.
	routePrefix     = "/p/stay-booking"
	routeHold       = "/book/hold"
	routeDetails    = "/book/details"
	routePay        = "/book/pay"
	routeCancel     = "/my-booking/cancel"
	routePayBalance = "/my-booking/pay-balance"
	routeICS        = "/ics/{token}"
	routeWebhook    = "/stripe/webhook"

	// Cron, section and funcs (contract sections 10 and 12).
	cronMail          = "mail"
	cronMaintain      = "maintain"
	sectionSearch     = "booking_search"
	sectionStayAccess = "stay_access"
	sectionStayGuide  = "stay_guide"
	funcFromPrice     = "from_price"
	funcSearchDate    = "search_date" // flow addition, CONTRACT.md section 19

	// Token kinds; check-in adds its own (checkin_names.go).
	kindBooking = "booking"
	kindICS     = "ics"

	// Mail kinds (stay_mail_queue.kind).
	mailConfirm            = "confirm"
	mailBalanceDue         = "balance_due"
	mailBalanceReminder    = "balance_reminder"
	mailBalancePaid        = "balance_paid"
	mailOwnerBalanceUnpaid = "owner_balance_unpaid" // "owner" prefix: goes to the contact email
	mailOwnerNew           = "owner_new"
	mailOwnerAlert         = "owner_alert"
	mailLateRefund         = "late_refund"
	mailExtrasRefund       = "extras_refund"
	mailGuideReady         = "guide_ready" // pre-arrival email of a whole home: the stay page link
	mailCancel             = "cancel"
	mailOwnerCancel        = "owner_cancel"
	mailAsk                = "ask"
	mailOwnerFeedBroken    = "owner_feed_broken"    // ref_id = stay_ical_feeds.id, not a booking
	mailOwnerFeedRecovered = "owner_feed_recovered" // ref_id = stay_ical_feeds.id
	mailOwnerChannelClash  = "owner_channel_clash"  // ref_id = stay_ical_events.id, not a booking

	feedBrokenAfter = 3 // consecutive failed reads that make a feed broken (45 min at 15 min)

	// Settings the scaffold struct does not read.
	setStripeKey  = "stripe_secret_key"
	setStripeHook = "stripe_webhook_secret"

	// Flow-only settings (CONTRACT.md section 19).
	setContactEmail = "contact_email"
	setPhone        = "phone"
	setAddress      = "address"
	setTimezone     = "timezone"
)
