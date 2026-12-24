package main

// Every string the cart consumes from the contract (CONTRACT.md) lives here,
// so a rename is one edit.
const (
	// The events the cart emits, and how many of them one call drains: after
	// a route statement, and in the maintain cron (the host takes 16 per call).
	evPurchase        = "cart.purchase"
	evShipped         = "cart.shipped"
	evRefunded        = "cart.refunded"
	evReviewRequested = "cart.review_requested"
	drainInline       = 8
	drainCron         = 16

	pluginName     = "cart"
	pathCart       = "/cart"
	pathCheckout   = "/checkout"
	pathOrder      = "/order"
	pathShop       = "/shop" // archive_path, sections 6 and 18
	prefixProducts = "/products/"
	schemaProduct  = "product"

	anchorCart   = "cart"
	secBuy       = "cart_buy"
	secLines     = "cart_lines"
	secNotice    = "cart_notice"
	secCheckout  = "cart_checkout"
	secPay       = "cart_pay"
	secOrder     = "cart_order"
	buyBlockID   = "cart-buy"
	cartBlockID  = "cart-lines"
	actionPrefix = "/p/cart"

	routeAdd    = "/add"
	routeUpdate = "/update"
	routeRemove = "/remove"
	routeNote   = "/note"

	routeCheckout = "/checkout"
	routePay      = "/pay"
	routeWebhook  = "/stripe/webhook"
	routeWithdraw = "/withdraw"
	routeFeed     = "/feed.xml"
	routeSummary  = "/summary"

	routeDiscount       = "/discount"
	routeGiftCard       = "/gift-card"
	routeGiftCardApply  = "/gift-card/apply"
	routeAlert          = "/alert"
	routeAlertConfirm   = "/alert/confirm"
	routeUnsubscribe    = "/remind/unsubscribe"
	pathUnsubscribe     = "/unsubscribe" // kit pages of the recovery mail links (section 26)
	pathAlert           = "/alert"
	routeAdminDiscounts = "/admin/discounts"

	routeDL           = "/dl/{id}"
	dlPathPrefix      = "/dl/"
	routeAdminMedia   = "/admin/media"
	routeAdminDLReset = "/admin/orders/{id}/downloads/reset"

	routeAdminReports    = "/admin/reports"
	routeAdminReportsCSV = "/admin/reports.csv"
	routeAdminStockCSV   = "/admin/stock.csv"
	routeAdminImport     = "/admin/products/import"

	secWithdraw     = "cart_withdraw"
	withdrawBlockID = "cart-withdraw"

	// Form fields (section 19).
	fieldEntry   = "entry"
	fieldVariant = "variant"
	fieldOpt1    = "o1" // option values of POST /add, positions 1 to 3 (section 25)
	fieldOpt2    = "o2"
	fieldOpt3    = "o3"
	fieldQty     = "qty"
	fieldNote    = "note"
	fieldCode    = "code"
	fieldRemove  = "remove"

	fieldPWYW           = "pwyw"
	fieldGiftTo         = "gc_to"
	fieldGiftMsg        = "gc_msg"
	fieldGiftOn         = "gc_on"
	fieldConsentDigital = "consent_digital"
	fieldRemind         = "remind"
	fieldReview         = "review"
	fieldNews           = "news"

	cookieCart   = "cart"
	cookieMsg    = "msg"
	cartMaxAge   = 2592000
	msgMaxAge    = 60
	hdrFetchSite = "sec-fetch-site"
	hdrStripeSig = "stripe-signature"
	cronMaintain = "maintain"
	cronRefresh  = "refresh"
	cronMail     = "mail"
	cronDaily    = "daily"

	// Page query keys (section 7).
	qT    = "t"
	qStep = "step"
	qNew  = "new"
	qW    = "w"

	// Values of qW (section 7).
	wConfirm = "confirm"
	wPick    = "pick"
	wDone    = "done"
	wError   = "error"

	// Builder source, template func and its parameters (sections 12, 14).
	sourceProducts   = "ext.cart.products"
	funcAvailability = "availability"
	paramCategory    = "category"
	paramIDs         = "ids"
	paramCollection  = "collection"
	paramRelatedTo   = "related_to"
	paramSort        = "sort"

	// Collections (sections 24, 26).
	slugAll           = "all"
	pathCollections   = "/collections"
	prefixCollections = "/collections/"
	secCollection     = "cart_collection"

	// Page query keys of /collections (section 26).
	qC     = "c"
	qMin   = "min"
	qMax   = "max"
	qAvail = "avail"
	qOpt   = "opt"
	qSort  = "sort"
	qPage  = "page"
	qCode  = "code" // result of POST /discount (section 26)

	// Collection kinds, match modes and sort values.
	kindRules  = "rules"
	kindManual = "manual"
	matchAll   = "all"
	matchAny   = "any"

	sortNew       = "new"
	sortPriceAsc  = "price_asc"
	sortPriceDesc = "price_desc"
	sortTitle     = "title"
	sortManual    = "manual"

	// Collection rule fields.
	ruleTerm    = "term"
	ruleBrand   = "brand"
	rulePrice   = "price"
	ruleOnSale  = "on_sale"
	ruleInStock = "in_stock"
	ruleNewest  = "newest"

	// Product entry attributes (section 18).
	kPrice        = "price"
	kVariants     = "variants"
	kOptionLabel  = "option_label"
	kConfirm      = "confirm_text"
	kPickupOnly   = "pickup_only"
	kMaxPerOrder  = "max_per_order"
	kSpecs        = "specs"
	kStep         = "quantity_step"
	kMin          = "min_per_order"
	kWeight       = "weight_g"
	kTaxCode      = "tax_code"
	kBrand        = "brand"
	kGTIN         = "gtin"
	kGallery      = "gallery"
	kSummary      = "summary"
	kNoWithdrawal = "no_withdrawal"

	// Settings (section 16.1).
	sShopCountry     = "shop_country"
	sCurrency        = "currency"
	sPricesInclTax   = "prices_include_tax"
	sTaxRate         = "tax_rate_percent"
	sNewStock        = "new_product_stock"
	sOversellDefault = "oversell_default"
	sLowStock        = "low_stock_threshold"
	sLowStockHour    = "low_stock_hour"

	sShopName      = "shop_name"
	sAutoTax       = "stripe_automatic_tax"
	sTaxMode       = "tax_mode"
	sTaxIDs        = "tax_id_collection"
	sStripeKey     = "stripe_secret_key"
	sStripeHook    = "stripe_webhook_secret"
	sPromoCodes    = "allow_promotion_codes"
	sDiscountCodes = "discount_codes"
	sInvoice       = "invoice_creation"
	sCollectPhone  = "collect_phone"
	sOrderPrefix   = "order_prefix"
	sSenderName    = "sender_name"
	sConfirmText   = "confirmation_text"
	sOwnerEmail    = "owner_email"
	sTermsPath     = "terms_path"
	sHoldMinutes   = "hold_minutes"

	sWithdrawal     = "withdrawal"
	sWithdrawalDays = "withdrawal_days"
	sGraceDays      = "withdrawal_grace_days"
	sReturnAddress  = "return_address"
	sReturnDays     = "return_days"
	sRetentionYears = "retention_years"
	sDownloadLimit  = "download_limit"
	sDownloadDays   = "download_days"
	sGiftExpiry     = "gift_card_expiry_months"
	sRemindAfter    = "remind_after_minutes"
	sReviewRequests = "review_requests"
	sReviewDays     = "review_after_days"
	sNewsletterTick = "newsletter_tick"
	sStripeCustomer = "stripe_customer"
	sFeedEnabled    = "feed_enabled"

	// tax_mode values.
	taxFlat   = "flat"
	taxTable  = "table"
	taxStripe = "stripe"

	maxLines     = 50
	maxLineQty   = 99
	maxSpecs     = 20
	maxSpecLabel = 40
	maxSpecValue = 120
	maxNote      = 500
	maxVariants  = 100 // the entry fallback cap
	variantsCap  = 250 // variants_cap, a code limit (section 28): the table cap
	maxOptions   = 3   // max_options, a code limit (section 24)

	maxOptionValues   = 20 // values per option
	maxOptionNameLen  = 40 // characters of an option name
	maxOptionValueLen = 40 // characters of an option value (option1 to option3)
	oversellDeny      = "deny"
	oversellContinue  = "continue"
	maxPickups        = 3 // max_pickup_locations, a code limit (section 15)

	// The order lookup and the email texts (CONTRACT.md sections 24 to 26).
	pathOrders      = "/orders"
	routeOrders     = "/orders"
	pathAccount     = "/account"
	routeReorder    = "/reorder"
	secAccount      = "cart_account"
	accountBlockID  = "cart-account"
	qSent           = "sent"
	fieldEmail      = "email"
	secLookup       = "cart_lookup"
	pathGiftCard    = "/gift-card"
	secGiftCard     = "cart_gift_card"
	scopeSite       = "site"
	scopeTest       = "test"
	maxLookupsEmail = 3  // lookup mails per address per hour
	maxLookupsSite  = 20 // lookups per site per hour
	maxTestMails    = 5  // email test sends per hour
	maxLookupOrders = 20 // orders in one lookup mail
	lookupMonths    = 24 // how far back a lookup looks

	// Gift cards (CONTRACT.md sections 24 and 25).
	maxGiftFailsCart  = 5   // failed codes per cart cookie per hour
	maxGiftFailsAll   = 200 // failed codes per hour for the site, an alarm threshold
	giftSendHour      = 8   // UTC hour of a dated gift card send
	maxGiftMessage    = 500 // characters of a gift card message
	giftMaxDays       = 365 // how far ahead a gift card send date may be
	stripeMinCharge   = 50  // the smallest amount Stripe takes, in minor units
	taxCodeNontaxable = "txcd_00000000"
	taxCodeShipping   = "txcd_92010001" // the Stripe Tax code of shipping

	// Email kinds written by this part (section 16.2).
	mailOrderConfirmed    = "order_confirmed"
	mailOwnerNewOrder     = "owner_new_order"
	mailOwnerPaidShort    = "owner_paid_short"
	mailOwnerAddressCheck = "owner_address_check"
	mailOwnerDoublePaid   = "owner_double_paid"
	mailOwnerLowStock     = "owner_low_stock"

	mailWithdrawalReceived = "withdrawal_received"
	mailOwnerWithdrawal    = "owner_withdrawal"
	mailOrdersLookup       = "orders_lookup"
	mailDownloadReady      = "download_ready"
	mailGiftCardSent       = "gift_card_sent"
	mailGiftCardReceipt    = "gift_card_receipt"
	mailOwnerGiftAlarm     = "owner_gift_card_alarm"
	mailCheckoutReminder   = "checkout_reminder"
	mailStockAlertConfirm  = "stock_alert_confirm"
	mailStockAlertBack     = "stock_alert_back"
	mailReviewRequest      = "review_request"

	reviewTokenDays = 60 // life of a review token, from the send

	// Email kinds the owner screens write (section 16.2). The dedupe key of
	// order_refunded ends in the refunded total after that refund.
	mailOrderShipped   = "order_shipped"
	mailOrderReady     = "order_ready"
	mailOrderCollected = "order_collected"
	mailOrderRefunded  = "order_refunded"
	mailOrderCancelled = "order_cancelled"

	// Checkout reminders and back in stock alerts (CONTRACT.md sections 24 and 25).
	maxRecoveryMailsHour = 120 // checkout_reminder, stock_alert_back and stock_alert_confirm together per hour
	maxAlertMailsHour    = 20  // stock_alert_confirm per hour
	maxAlertPending      = 500 // stock alert rows still waiting for their confirm mail
	restoreDays          = 7   // how long after the send the restore link works

	// Variant kinds, the files of one variant and the download links (section 25).
	kindPhysical       = "physical"
	kindDigital        = "digital"
	kindGiftCard       = "gift_card"
	maxFilesPerVariant = 5
	dlLinkTTL          = 600 // seconds a signed link stays valid
	dlTokenPrefix      = "cart-dl:"

	// variants.items.key.pattern of kit-schemas/product.json.
	variantKeyPattern = `^[a-z0-9][a-z0-9-]{0,39}$`
)
