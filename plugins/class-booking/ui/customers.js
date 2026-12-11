// Class booking admin page: the Customers tab (search, add, one customer with
// credits, bookings and purchases, a desk sale, the owner's delete and CSV
// link). It is loaded after app.js and uses its helpers. Text is set with
// textContent or value, never as markup; the sandboxed page has no dialogs and
// cannot download, so the CSV is an address to copy.

const CUSTOMER_STRINGS = {
  title: "Customers", search: "Search", searchHint: "Name or email", add: "+ Customer", exportCsv: "Export CSV",
  csvHint: "The page cannot download. Copy the address and open it in a new tab.",
  name: "Name", email: "Email", phone: "Phone", phoneOptional: "Phone (optional)", lastVisit: "Last visit", credits: "Credits", membership: "Membership",
  none: "-", more: "More", noMatch: "No customers match.", save: "Add customer", close: "Close", back: "< Customers",
  added: "Customer added.", existing: "That email is already a customer.",
  lots: "Credits", noLots: "No credits left.", left: "Left", expires: "Expires", noExpiry: "Never", byHand: "Given by hand",
  bookings: "Recent classes", purchases: "Recent purchases", noBookings: "No classes yet.", noPurchases: "No purchases yet.",
  date: "Date", class: "Class", status: "Status", source: "Booked with", product: "Product", amount: "Amount", method: "Method",
  sell: "Sell a pack or intro", sellButton: "Record sale", sellHint: "Paid in person. Memberships are sold online.", noSellable: "No pack or intro offer is on sale.",
  cash: "Cash", card: "Card", sold: "Sale recorded.", soldAlready: "That sale was already recorded.",
  settledOne: "1 open desk booking paid from it.", settledMany: "open desk bookings paid from it.",
  delete: "Delete customer", deleteArmed: "Click again to anonymise",
  deleteHint: "Click again to anonymise this customer now. Their purchases and credits stay, without a name or email. This cannot be undone.",
  deleted: "Customer anonymised.", pastDue: "past due",
};

const customers = { q: "", busy: false };

const CSV_PATH = "/api/v1/p/class-booking/admin/exports/customers.csv";

// copyField is a read-only field that selects its text on click.
function copyField(value) {
  const input = el("input", { type: "text", className: "cb-copy", readOnly: true, value });
  input.addEventListener("click", () => {
    input.select();
    say("Selected. Press Ctrl+C to copy.");
  });
  return input;
}

// dayIn is "8 Dec" for an instant, in the studio's time zone.
function dayIn(iso, tz) {
  if (!iso) return CUSTOMER_STRINGS.none;
  return new Date(iso).toLocaleDateString("en-GB", { day: "numeric", month: "short", timeZone: tz || "UTC" });
}

function membershipText(m) {
  return m ? `${m.product}${m.status === "past_due" ? ` (${CUSTOMER_STRINGS.pastDue})` : ""}` : CUSTOMER_STRINGS.none;
}

// customersRun runs one action once at a time: a double click is one request.
async function customersRun(fn) {
  if (customers.busy) return undefined;
  customers.busy = true;
  $("#panel-customers").classList.add("cb-busy");
  try { return await run(fn); } finally {
    customers.busy = false;
    $("#panel-customers").classList.remove("cb-busy");
  }
}

async function openCustomers(q) {
  if (q !== undefined) customers.q = q;
  const box = $("#panel-customers");
  box.replaceChildren(p(STRINGS.loading, "cb-muted"));
  const out = await api("GET", "/admin/customers", null, { q: customers.q });
  renderCustomers(box, out);
}

function renderCustomers(box, out) {
  const search = el("input", { type: "search", maxLength: 80, value: customers.q, placeholder: CUSTOMER_STRINGS.searchHint });
  const go = () => run(() => openCustomers(search.value.trim()));
  const formBox = el("div");
  const csvBox = el("div");
  const bar = el("div", { className: "cb-row" },
    el("form", { className: "cb-row", onsubmit: (e) => { e.preventDefault(); go(); } }, search, button(CUSTOMER_STRINGS.search, go)),
    button(CUSTOMER_STRINGS.add, () => formBox.replaceChildren(customerForm(formBox)), { className: "cb-primary" }));
  if (state.status.role === "owner") {
    bar.append(button(CUSTOMER_STRINGS.exportCsv, () => csvBox.replaceChildren(copyField(CSV_PATH), el("span", { className: "cb-muted", textContent: CUSTOMER_STRINGS.csvHint }))));
  }
  const body = el("tbody");
  appendCustomerRows(body, out);
  const more = el("div");
  const table = el("table", { className: "cb-customers" },
    el("thead", {}, el("tr", {}, ...[CUSTOMER_STRINGS.name, CUSTOMER_STRINGS.email, CUSTOMER_STRINGS.lastVisit, CUSTOMER_STRINGS.credits, CUSTOMER_STRINGS.membership].map((h) => el("th", { textContent: h })))), body);
  box.replaceChildren(el("h2", { textContent: CUSTOMER_STRINGS.title }), bar, csvBox, formBox, table, p(out.customers.length ? "" : CUSTOMER_STRINGS.noMatch, "cb-muted"), more);
  showMore(more, body, out);
}

function appendCustomerRows(body, out) {
  for (const c of out.customers) {
    body.append(el("tr", {},
      el("td", {}, button(c.name || c.email, () => run(() => openCustomer(c.id)), { className: "cb-link" })),
      el("td", { textContent: c.email }), el("td", { textContent: dayIn(c.last_visit, out.timezone) }),
      el("td", { textContent: String(c.credits) }), el("td", { textContent: membershipText(c.membership) })));
  }
}

// showMore adds a More button while the server says there is another page.
function showMore(more, body, out) {
  more.replaceChildren();
  if (!out.more) return;
  const last = out.customers[out.customers.length - 1];
  more.append(button(CUSTOMER_STRINGS.more, () => run(async () => {
    const next = await api("GET", "/admin/customers", null, { q: customers.q, after: String(last.id) });
    appendCustomerRows(body, next);
    showMore(more, body, next);
  })));
}

function customerForm(formBox) {
  const f = {
    name: el("input", { type: "text", maxLength: 120 }), email: el("input", { type: "email", maxLength: 254 }),
    phone: el("input", { type: "text", maxLength: 40 }),
  };
  return el("div", { className: "cb-box" }, el("h2", { textContent: CUSTOMER_STRINGS.add }), el("form", { className: "cb-form", onsubmit: (e) => e.preventDefault() },
    labelled(CUSTOMER_STRINGS.name, f.name), labelled(CUSTOMER_STRINGS.email, f.email), labelled(CUSTOMER_STRINGS.phoneOptional, f.phone),
    button(CUSTOMER_STRINGS.save, () => customersRun(async () => {
      const out = await api("POST", "/admin/customers", { name: f.name.value, email: f.email.value, phone: f.phone.value });
      formBox.replaceChildren();
      await openCustomer(out.id);
      say(out.existing ? CUSTOMER_STRINGS.existing : CUSTOMER_STRINGS.added);
    }), { className: "cb-primary" }), button(CUSTOMER_STRINGS.close, () => formBox.replaceChildren())));
}

function simpleTable(heads, rows) {
  return el("table", {}, el("thead", {}, el("tr", {}, ...heads.map((h) => el("th", { textContent: h })))),
    el("tbody", {}, ...rows.map((r) => el("tr", {}, ...r.map((v) => el("td", { textContent: v }))))));
}

async function openCustomer(id) {
  const box = $("#panel-customers");
  const out = await api("GET", `/admin/customers/${id}`);
  const c = out.customer;
  const tz = out.timezone;
  const facts = el("dl", { className: "cb-facts" });
  const fact = (k, v) => facts.append(el("dt", { textContent: k }), el("dd", { textContent: v }));
  fact(CUSTOMER_STRINGS.name, c.name || CUSTOMER_STRINGS.none);
  fact(CUSTOMER_STRINGS.email, c.email);
  fact(CUSTOMER_STRINGS.phone, c.phone || CUSTOMER_STRINGS.none);
  fact(CUSTOMER_STRINGS.lastVisit, dayIn(c.last_visit, tz));
  fact(CUSTOMER_STRINGS.credits, String(c.credits));
  fact(CUSTOMER_STRINGS.membership, membershipText(out.membership));
  const lots = out.lots.length
    ? simpleTable([CUSTOMER_STRINGS.product, CUSTOMER_STRINGS.left, CUSTOMER_STRINGS.expires],
      out.lots.map((l) => [l.product || CUSTOMER_STRINGS.byHand, `${l.left}/${l.credits}`, l.expires_at ? dayIn(l.expires_at, tz) : CUSTOMER_STRINGS.noExpiry]))
    : p(CUSTOMER_STRINGS.noLots, "cb-muted");
  const bookings = out.bookings.length
    ? simpleTable([CUSTOMER_STRINGS.date, CUSTOMER_STRINGS.class, CUSTOMER_STRINGS.status, CUSTOMER_STRINGS.source],
      out.bookings.map((b) => [dayIn(b.starts_at, tz), b.class_name, b.status.replace("_", " "), b.source]))
    : p(CUSTOMER_STRINGS.noBookings, "cb-muted");
  const purchases = out.purchases.length
    ? simpleTable([CUSTOMER_STRINGS.date, CUSTOMER_STRINGS.product, CUSTOMER_STRINGS.amount, CUSTOMER_STRINGS.method, CUSTOMER_STRINGS.status],
      out.purchases.map((u) => [dayIn(u.paid_at || u.created_at, tz), u.product, `${u.currency} ${fromMinor(u.amount_cents, u.currency)}`, u.method, u.status]))
    : p(CUSTOMER_STRINGS.noPurchases, "cb-muted");
  const owner = state.status.role === "owner";
  box.replaceChildren(button(CUSTOMER_STRINGS.back, () => run(() => openCustomers())),
    el("h2", { textContent: c.name || c.email }), facts,
    el("h3", { textContent: CUSTOMER_STRINGS.lots }), lots,
    el("h3", { textContent: CUSTOMER_STRINGS.bookings }), bookings,
    el("h3", { textContent: CUSTOMER_STRINGS.purchases }), purchases,
    saleBox(id, out.sellable),
    ...(owner ? [el("div", { className: "cb-box" }, confirmButton(CUSTOMER_STRINGS.delete, CUSTOMER_STRINGS.deleteArmed, CUSTOMER_STRINGS.deleteHint, () => customersRun(async () => {
      await api("POST", `/admin/customers/${id}/delete`, { confirm: "delete" });
      await openCustomers();
      say(CUSTOMER_STRINGS.deleted);
    })))] : []));
}

// saleBox sells a pack or an intro offer paid in person. The sale key is made
// when the form opens, so a double click or a retry records one sale.
function saleBox(id, sellable) {
  if (!sellable.length) return el("div", { className: "cb-box" }, el("h3", { textContent: CUSTOMER_STRINGS.sell }), p(CUSTOMER_STRINGS.noSellable, "cb-muted"));
  const key = crypto.randomUUID();
  const product = select(sellable.map((x) => [x.id, `${x.name} \u00b7 ${x.currency} ${fromMinor(x.price_cents, x.currency)}`]), sellable[0].id);
  const method = select([["cash", CUSTOMER_STRINGS.cash], ["card", CUSTOMER_STRINGS.card]], "cash");
  return el("div", { className: "cb-box" }, el("h3", { textContent: CUSTOMER_STRINGS.sell }), p(CUSTOMER_STRINGS.sellHint, "cb-hint"),
    el("form", { className: "cb-form", onsubmit: (e) => e.preventDefault() },
      labelled(CUSTOMER_STRINGS.product, product), labelled(CUSTOMER_STRINGS.method, method),
      button(CUSTOMER_STRINGS.sellButton, () => customersRun(async () => {
        const out = await api("POST", `/admin/customers/${id}/purchases`, { product_id: Number(product.value), method: method.value, desk_key: key });
        await openCustomer(id);
        say(out.already ? CUSTOMER_STRINGS.soldAlready : out.settled
          ? `${CUSTOMER_STRINGS.sold} ${out.settled === 1 ? CUSTOMER_STRINGS.settledOne : `${out.settled} ${CUSTOMER_STRINGS.settledMany}`}`
          : CUSTOMER_STRINGS.sold);
      }), { className: "cb-primary" })));
}

$("#tab-customers").addEventListener("click", () => showTab("customers"));
