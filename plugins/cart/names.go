package main

// Every string the cart consumes from the contract (CONTRACT.md) lives here,
// so a rename is one edit.
const (
	pluginName     = "cart"
	pathCart       = "/cart"
	pathShop       = "/shop" // archive_path, sections 6 and 18
	prefixProducts = "/products/"
	schemaProduct  = "product"

	anchorCart   = "cart"
	secBuy       = "cart_buy"
	secLines     = "cart_lines"
	secNotice    = "cart_notice"
	buyBlockID   = "cart-buy"
	cartBlockID  = "cart-lines"
	actionPrefix = "/p/cart"

	routeAdd    = "/add"
	routeUpdate = "/update"
	routeRemove = "/remove"
	routeNote   = "/note"

	// Form fields (section 19).
	fieldEntry   = "entry"
	fieldVariant = "variant"
	fieldQty     = "qty"
	fieldNote    = "note"

	cookieCart   = "cart"
	cookieMsg    = "msg"
	cartMaxAge   = 2592000
	msgMaxAge    = 60
	hdrFetchSite = "sec-fetch-site"
	cronMaintain = "maintain"

	// Product entry attributes (section 18).
	kPrice       = "price"
	kVariants    = "variants"
	kOptionLabel = "option_label"
	kConfirm     = "confirm_text"
	kPickupOnly  = "pickup_only"
	kMaxPerOrder = "max_per_order"
	kSpecs       = "specs"
	kStep        = "quantity_step"
	kMin         = "min_per_order"

	// Settings (section 16.1).
	sShopCountry   = "shop_country"
	sCurrency      = "currency"
	sPricesInclTax = "prices_include_tax"
	sTaxRate       = "tax_rate_percent"
	sNewStock      = "new_product_stock"

	maxLines     = 50
	maxLineQty   = 99
	maxSpecs     = 20
	maxSpecLabel = 40
	maxSpecValue = 120
	maxNote      = 500
	maxVariants  = 100

	lowStockShown = 3 // buy box "Only N left"; a code constant, not a setting

	// variants.items.key.pattern of kit-schemas/product.json.
	variantKeyPattern = `^[a-z0-9][a-z0-9-]{0,39}$`
)
