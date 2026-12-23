// Shop admin page: Orders, Customers, Stock, Products, Collections, Discounts, Gift cards, Reports, Delivery, Tax and Emails. The tab modules
// (orders.js, customers.js, stock.js, products.js, collections.js, discounts.js, giftcards.js, reports.js, delivery.js, tax.js, emails.js) and the helpers
// (common.js) are plain scripts that share this page's globals.
const TABS = ["orders", "customers", "stock", "products", "collections", "discounts", "giftcards", "reports", "delivery", "tax", "emails"];

const OPENERS = {
  orders: () => (typeof OrdersTab !== "undefined" ? OrdersTab.open() : soon("orders")),
  customers: () => (typeof CustomersTab !== "undefined" ? CustomersTab.open() : soon("customers")),
  stock: () => (typeof StockTab !== "undefined" ? StockTab.open() : soon("stock")),
  products: () => (typeof ProductsTab !== "undefined" ? ProductsTab.open() : soon("products")),
  collections: () => (typeof CollectionsTab !== "undefined" ? CollectionsTab.open() : soon("collections")),
  discounts: () => (typeof DiscountsTab !== "undefined" ? DiscountsTab.open() : soon("discounts")),
  giftcards: () => (typeof GiftCardsTab !== "undefined" ? GiftCardsTab.open() : soon("giftcards")),
  reports: () => (typeof ReportsTab !== "undefined" ? ReportsTab.open() : soon("reports")),
  delivery: () => (typeof DeliveryTab !== "undefined" ? DeliveryTab.open() : soon("delivery")),
  tax: () => (typeof TaxTab !== "undefined" ? TaxTab.open() : soon("tax")),
  emails: () => (typeof EmailsTab !== "undefined" ? EmailsTab.open() : soon("emails")),
};

function soon(tab) { $(`#panel-${tab}`).replaceChildren(p("Coming soon.", "muted")); }

function showTab(name) {
  if (!TABS.includes(name)) name = "orders";
  if (name !== "giftcards" && typeof GiftCardsTab !== "undefined") GiftCardsTab.close();
  for (const t of TABS) {
    $(`#panel-${t}`).hidden = t !== name;
    $(`#tab-${t}`).classList.toggle("active", t === name);
  }
  $("#slip").hidden = true;
  say("");
  return OPENERS[name]();
}

for (const tab of TABS) $(`#tab-${tab}`).addEventListener("click", () => showTab(tab));

const started = hatamoto.ready.then(async () => {
  try {
    state.status = await api("GET", "/admin/status");
  } catch (e) {
    say(e.message, true);
    for (const tab of TABS) $(`#tab-${tab}`).hidden = true;
    return;
  }
  $("#mode").hidden = !state.status.test_mode;
  $("#tab-discounts").hidden = !isOwner();
  $("#tab-giftcards").hidden = !isOwner();
  $("#tab-reports").hidden = !isOwner();
  $("#tab-tax").hidden = !isOwner();
  $("#tab-emails").hidden = !isOwner();
  if (!isOwner()) $("#owner-warning").textContent = "No owner email is set, so the shop gets no new-order or low-stock emails. Ask the shop owner to set one in Settings.";
  $("#owner-warning").hidden = state.status.owner_email_set !== false;
  await showTab("orders");
});
