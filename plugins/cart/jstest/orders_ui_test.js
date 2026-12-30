// Run with: node jstest/orders_ui_test.js
// Runs ui/orders.js against a minimal DOM stub; no dependencies.
"use strict";
const assert = require("node:assert/strict");
const { load, reply, textOf, find, buttons, settle } = require("./dom.js");

// same compares by JSON: the page runs in its own vm realm.
const same = (got, want) => assert.equal(JSON.stringify(got), JSON.stringify(want));

const FILES = ["common.js", "orders.js", "customers.js", "app.js"];

const ROWS = [
  { id: 7, number: 1046, ref: "HL-1046", status: "paid", method: "delivery", name: "Test Customer", email: "a@example.com", rate_name: "Tracked 48", currency: "GBP", items: 2, total: 1800, address_check: true, region: "GB-ORK", paid_at: "2027-03-11T08:40:00Z" },
  { id: 5, number: 1042, ref: "HL-1042", status: "paid", method: "delivery", name: "Test Customer", email: "b@example.com", rate_name: "Tracked 48", currency: "GBP", items: 3, total: 3295, address_check: false, paid_at: "2027-03-12T09:12:00Z" },
];

const NOT_PAID = [
  { id: 9, number: 0, ref: "", status: "expired", hold_state: "released", method: "delivery", name: "", email: "buyer@example.test", currency: "GBP", items: 3, item_text: "Waffle tea towel, Moss \u00d7 1; Smoked sea salt 200g \u00d7 2", total: 3295, created_at: "2027-03-12T09:00:00Z", reminder: "sent", reminder_sent_at: "2027-03-12T11:00:00Z" },
  { id: 8, number: 0, ref: "", status: "cancelled", hold_state: "released", method: "collection", name: "", email: "", currency: "GBP", items: 1, item_text: "Mug \u00d7 1", total: 800, created_at: "2027-03-11T09:00:00Z", reminder: "" },
  { id: 6, number: 0, ref: "", status: "expired", hold_state: "released", method: "delivery", name: "", email: "late@example.test", currency: "GBP", items: 1, item_text: "Mug \u00d7 1", total: 800, created_at: "2027-03-10T09:00:00Z", reminder: "waiting" },
];

const ORDER = {
  ok: true, id: 5, number: 1042, ref: "HL-1042", status: "paid", hold_state: "sold", method: "delivery", rate_name: "Tracked 48",
  pickup: {}, country: "GB", region: "GB-LDS", address_check: false, currency: "GBP", items_total: 2995, shipping_total: 300, total: 3295,
  paid_amount: 3295, refunded_amount: 0, email: "b@example.com", name: "Test Customer", phone: "",
  ship_name: "Test Customer", ship_line1: "12 Elm Road", ship_line2: "", ship_city: "Leeds", ship_state: "", ship_postal_code: "LS6 2AB", ship_country: "GB",
  tracking_url: "", note: "It's a gift, no prices please", paid_at: "2027-03-12T09:12:00Z",
  lines: [
    { pos: 1, name: "Waffle tea towel", variant_label: "Moss", sku: "TT-MOS", unit_amount: 1000, qty: 1, tracked: true, restocked: 0, shipped: 0, left: 1 },
    { pos: 2, name: "Smoked sea salt 200g", variant_label: "", sku: "SS-200", unit_amount: 995, qty: 2, tracked: true, restocked: 0, shipped: 0, left: 2 },
    { pos: 3, name: "Gift wrapping", variant_label: "", sku: "GW", unit_amount: 0, qty: 1, tracked: false, restocked: 0, shipped: 0, left: 1 },
  ],
  tags: ["wholesale"], fulfilments: [], events: [],
  withdrawals: [], can_refund: true, can_cancel: true,
};

const SLIP = (hide) => ({
  ok: true, slip: {
    ref: "HL-1042", date: "2027-03-12", method: "delivery", rate_name: "Tracked 48",
    ship: { name: "Test Customer", line1: "12 Elm Road", city: "Leeds", postal_code: "LS6 2AB", country: "GB" },
    lines: [{ name: "Waffle tea towel", variant: "Moss", sku: "TT-MOS", qty: 1, backorder: "Ships in May", ...(hide ? {} : { unit: 1000 }) }],
    note: "It's a gift, no prices please",
    ...(hide ? {} : { totals: { items: 2995, shipping: 300, total: 3295, currency: "GBP" } }),
  },
});

function server(over = {}) {
  const posts = [];
  const respond = (method, p, body, query) => {
    if (method === "POST") { posts.push({ p, body }); return over.post ? over.post(p, body) : reply(200, { ok: true }); }
    if (p === "/admin/orders" && query.tab === "not_paid") return reply(200, { ok: true, tab: "not_paid", rows: over.notPaid || NOT_PAID, counts: {}, next: 0 });
    if (p === "/admin/orders/9") return reply(200, { ...ORDER, id: 9, number: 0, ref: "", status: "expired", hold_state: "released", paid_at: null, email: "", can_refund: false, can_cancel: false });
    if (p === "/admin/orders") return reply(200, { ok: true, tab: query.tab, rows: ROWS, counts: { to_pack: 4, partly_shipped: 1, to_collect: 2, withdrawals: 1 }, next: 0 });
    const m = /^\/admin\/orders\/(\d+)\/slip$/.exec(p);
    if (m && m[1] !== "5") return reply(200, { ok: true, slip: { ...SLIP(false).slip, ref: `HL-${m[1]}` } });
    if (p === "/admin/orders/5") return reply(200, { ...ORDER, ...(over.order || {}) });
    if (p === "/admin/orders/5/slip") return reply(200, SLIP(query.hide_prices === "1"));
    if (p === "/admin/orders.csv") return { status: 200, body: "number,created\r\nHL-1042,2027-03-12\r\n" };
    return reply(404, { error: "not found" });
  };
  return { respond, posts };
}

async function boot(role, over) {
  const s = server(over);
  const ctx = await load({ files: FILES, status: { role }, respond: s.respond, download: over && over.download });
  ctx.posts = s.posts;
  await settle();
  return ctx;
}

const panel = (ctx) => ctx.els["#panel-orders"];

(async () => {
  // counts in the labels; the address-check order is first and flagged
  let ctx = await boot("owner");
  const text = textOf(panel(ctx));
  assert.match(text, /To pack \(4\)/);
  assert.match(text, /To collect \(2\)/);
  assert.match(text, /Withdrawals \(1\)/);
  assert.match(text, /Partly shipped \(1\)/);
  assert.match(text, /Shipped\b(?! \()/);
  const rows = find(panel(ctx), (n) => n.tag === "tr").slice(1);
  same(find(rows[0], (n) => n.tag === "td").map((td) => td.attrs["data-label"]), ["Order", "Customer", "Items", "Method", "Total", "Status"]);
  assert.match(textOf(rows[0]), /HL-1046/);
  const flags = find(panel(ctx), (n) => n.className === "cart-flag is-address-check");
  assert.equal(flags.length, 1);
  assert.equal(flags[0].textContent, "paid, check address");
  assert.equal(find(rows[1], (n) => n.className.includes("cart-flag")).length, 0);
  assert.equal(ctx.routes.filter((r) => r.p === "/admin/orders")[0].query.tab, "to_pack");

  // sub-tab switch asks for that list
  await buttons(panel(ctx), /^Shipped/)[0].handlers.click();
  assert.equal(ctx.routes.filter((r) => r.p === "/admin/orders").pop().query.tab, "shipped");

  // detail shows the region, the lines and the note; the flag shows on an address-check order
  ctx = await boot("owner", { order: { address_check: true, region: "GB-ORK" } });
  await buttons(panel(ctx), "HL-1042")[0].handlers.click();
  let d = textOf(panel(ctx));
  assert.match(d, /Region GB-ORK/);
  assert.match(d, /Waffle tea towel, Moss \(TT-MOS\)/);
  assert.match(d, /Note: It's a gift/);
  assert.equal(find(panel(ctx), (n) => n.className === "cart-flag is-address-check").length >= 1, true);

  // a withdrawal lists the withdrawn lines (stored as pos and qty, named by the server)
  ctx = await boot("owner", { order: { withdrawals: [{ id: 1, requested_at: "2027-03-13T10:00:00Z", status: "received", reason: "", lines: [{ pos: 1, qty: 1, name: "Waffle tea towel", variant_label: "Moss" }, { pos: 2, qty: 2, name: "Smoked sea salt 200g", variant_label: "" }] }] } });
  await buttons(panel(ctx), "HL-1042")[0].handlers.click();
  assert.match(textOf(panel(ctx)), /Withdrawal .*received, 1 \u00d7 Waffle tea towel, Moss; 2 \u00d7 Smoked sea salt 200g/);

  // an editor sees no Refund, Cancel or Export; the owner sees all three
  ctx = await boot("editor");
  assert.equal(buttons(panel(ctx), "Export CSV").length, 0);
  await buttons(panel(ctx), "HL-1042")[0].handlers.click();
  assert.equal(buttons(panel(ctx), "Refund").length, 0);
  assert.equal(buttons(panel(ctx), "Cancel order").length, 0);
  assert.equal(buttons(panel(ctx), "Mark shipped").length, 1);
  ctx = await boot("owner");
  assert.equal(buttons(panel(ctx), "Export CSV").length, 1);
  await buttons(panel(ctx), "HL-1042")[0].handlers.click();
  assert.equal(buttons(panel(ctx), "Refund").length, 1);
  assert.equal(buttons(panel(ctx), "Cancel order").length, 1);

  // Mark shipped posts the tracking link and shows the order again
  ctx = await boot("editor");
  await buttons(panel(ctx), "HL-1042")[0].handlers.click();
  const url = find(panel(ctx), (n) => n.tag === "input" && n.placeholder === "https://")[0];
  url.value = " https://track.example.com/15502398 ";
  await buttons(panel(ctx), "Mark shipped")[0].handlers.click();
  same(ctx.posts, [{ p: "/admin/orders/5/ship", body: { tracking_url: "https://track.example.com/15502398", lines: [{ pos: 1, qty: 1 }, { pos: 2, qty: 2 }, { pos: 3, qty: 1 }] } }]);
  assert.equal(ctx.notice().textContent, "Marked shipped.");

  // a refusal from the server is shown in the notice
  ctx = await boot("editor", { post: () => reply(400, { ok: false, error: "The tracking link must be a web address (http or https), up to 500 characters." }) });
  await buttons(panel(ctx), "HL-1042")[0].handlers.click();
  await buttons(panel(ctx), "Mark shipped")[0].handlers.click();
  assert.match(ctx.notice().textContent, /must be a web address/);
  assert.ok(ctx.notice().classes.has("error"));

  // pickup order: Ready then Collected
  ctx = await boot("editor", { order: { method: "collection", pickup: { name: "Shop", address: "1 High Street" } } });
  await buttons(panel(ctx), "HL-1042")[0].handlers.click();
  assert.equal(buttons(panel(ctx), "Mark shipped").length, 0);
  assert.equal(buttons(panel(ctx), "Nothing more to send").length, 0);
  assert.match(textOf(panel(ctx)), /Collect from Shop, 1 High Street/);
  await buttons(panel(ctx), "Ready")[0].handlers.click();
  await buttons(panel(ctx), "Collected")[0].handlers.click();
  same(ctx.posts.map((x) => x.p), ["/admin/orders/5/ready", "/admin/orders/5/collected"]);

  // refund: two clicks, minor units, restock only when ticked
  async function refundCtx(over) {
    const c = await boot("owner", over);
    await buttons(panel(c), "HL-1042")[0].handlers.click();
    await buttons(panel(c), "Refund")[0].handlers.click();
    return c;
  }
  ctx = await refundCtx();
  assert.equal(find(panel(ctx), (n) => n.className === "money")[0].value, "32.95");
  let confirm = buttons(panel(ctx), "Refund").pop();
  await confirm.handlers.click();
  assert.equal(ctx.posts.length, 0, "first click only arms");
  assert.equal(confirm.textContent, "Confirm refund");
  ctx.tick(1000);
  await confirm.handlers.click();
  same(ctx.posts, [{ p: "/admin/orders/5/refund", body: { amount: 3295, restock: [] } }]);

  // part refund with restock: only tracked lines, quantities as typed
  ctx = await refundCtx();
  const kind = find(panel(ctx), (n) => n.tag === "select")[0];
  kind.value = "part";
  await kind.handlers.change();
  const amount = find(panel(ctx), (n) => n.className === "money")[0];
  assert.equal(amount.disabled, false);
  amount.value = "10,50";
  const tick = find(panel(ctx), (n) => n.tag === "input" && n.type === "checkbox")[0];
  tick.checked = true;
  await tick.handlers.change();
  const qtys = find(panel(ctx), (n) => n.tag === "label" && /: put back/.test(textOf(n))).map((l) => find(l, (n) => n.type === "number")[0]);
  assert.equal(qtys.length, 2, "the untracked gift wrapping has no quantity");
  // each restock quantity sits inside a label that names its line
  for (const q of qtys) {
    const wrap = find(panel(ctx), (n) => n.tag === "label" && n.children.includes(q));
    assert.equal(wrap.length, 1, "a restock quantity has no label");
    assert.match(textOf(wrap[0]), /: put back/);
  }
  qtys[0].value = "0";
  qtys[1].value = "1";
  confirm = buttons(panel(ctx), "Refund").pop();
  await confirm.handlers.click();
  ctx.tick(1000);
  await confirm.handlers.click();
  same(ctx.posts, [{ p: "/admin/orders/5/refund", body: { amount: 1050, restock: [{ pos: 2, qty: 1 }] } }]);

  // a part refund by units: the amount box holds the net price of the units, and so does the restock quantity
  ctx = await refundCtx({ order: { discount_code: "SPRING10", discount_total: 300, lines: [
    { pos: 1, name: "Waffle tea towel", variant_label: "Moss", sku: "TT-MOS", unit_amount: 1000, qty: 1, discount: 100, net: 900, tracked: true, restocked: 0, shipped: 0, left: 1 },
    { pos: 2, name: "Smoked sea salt 200g", variant_label: "", sku: "SS-200", unit_amount: 995, qty: 2, discount: 200, net: 1790, tracked: true, restocked: 0, shipped: 0, left: 2 },
  ] } });
  assert.match(textOf(panel(ctx)), /SPRING10 -£3\.00/);
  const kind3 = find(panel(ctx), (n) => n.tag === "select")[0];
  kind3.value = "part";
  await kind3.handlers.change();
  const unitInputs = find(panel(ctx), (n) => n.tag === "label" && /: refund units/.test(textOf(n))).map((l) => find(l, (n) => n.type === "number")[0]);
  assert.equal(unitInputs.length, 2);
  unitInputs[1].value = "1";
  await unitInputs[1].handlers.input();
  assert.equal(find(panel(ctx), (n) => n.className === "money")[0].value, "8.95", "floor of 1790 / 2");
  unitInputs[1].value = "2";
  await unitInputs[1].handlers.input();
  assert.equal(find(panel(ctx), (n) => n.className === "money")[0].value, "17.90");
  const back3 = find(panel(ctx), (n) => n.tag === "input" && n.type === "checkbox")[0];
  back3.checked = true;
  await back3.handlers.change();
  confirm = buttons(panel(ctx), "Refund").pop();
  await confirm.handlers.click();
  ctx.tick(1000);
  await confirm.handlers.click();
  same(ctx.posts, [{ p: "/admin/orders/5/refund", body: { amount: 1790, restock: [{ pos: 1, qty: 1 }, { pos: 2, qty: 2 }] } }]);

  // an amount above what is left is refused client-side; a short-of-stock order offers no restock
  ctx = await refundCtx({ order: { status: "paid_short", hold_state: "held" } });
  assert.equal(find(panel(ctx), (n) => n.tag === "input" && n.type === "checkbox").length, 0);
  const kind2 = find(panel(ctx), (n) => n.tag === "select")[0];
  kind2.value = "part";
  await kind2.handlers.change();
  find(panel(ctx), (n) => n.className === "money")[0].value = "99.00";
  confirm = buttons(panel(ctx), "Refund").pop();
  await confirm.handlers.click();
  ctx.tick(1000);
  await confirm.handlers.click();
  assert.equal(ctx.posts.length, 0);
  assert.ok(ctx.notice().classes.has("error"));

  // an order part paid by gift card: both parts show, the dialog holds Stripe plus the card, untouched sold cards can be taken back
  ctx = await refundCtx({ order: { giftcard_total: 2000, giftcard_last4: "4HTE", paid_amount: 1295, stripe_refundable: 1295, card_refundable: 2000,
    sold_cards: [{ id: 11, last4: "9WDA", initial: 5000, balance: 5000, disabled: false, untouched: true },
      { id: 12, last4: "2XRP", initial: 5000, balance: 4000, disabled: false, untouched: false },
      { id: 13, last4: "", initial: 5000, balance: 5000, disabled: true, untouched: false }] } });
  assert.match(textOf(panel(ctx)), /Paid by gift card £20\.00 \(••••4HTE\) Paid by card \(Stripe\) £12\.95/);
  assert.match(textOf(panel(ctx)), /Left to refund: £32\.95 .*Stripe first, the rest back to the gift card\./);
  assert.equal(find(panel(ctx), (n) => n.className === "money")[0].value, "32.95");
  const takes = find(panel(ctx), (n) => n.tag === "label" && /Take back gift card/.test(textOf(n)));
  assert.equal(takes.length, 1, "only the untouched card can be taken back");
  assert.match(textOf(takes[0]), /Take back gift card ••••9WDA/);
  find(takes[0], (n) => n.type === "checkbox")[0].checked = true;
  confirm = buttons(panel(ctx), "Refund").pop();
  await confirm.handlers.click();
  ctx.tick(1000);
  await confirm.handlers.click();
  same(ctx.posts, [{ p: "/admin/orders/5/refund", body: { amount: 3295, restock: [], cards: [11] } }]);

  // cancel of a paid order: refund and restock ticks go in the body
  ctx = await boot("owner");
  await buttons(panel(ctx), "HL-1042")[0].handlers.click();
  await buttons(panel(ctx), "Cancel order")[0].handlers.click();
  const ticks = find(panel(ctx), (n) => n.tag === "input" && n.type === "checkbox");
  assert.equal(ticks.length, 2);
  ticks[1].checked = true;
  confirm = buttons(panel(ctx), "Cancel order").pop();
  await confirm.handlers.click();
  ctx.tick(1000);
  await confirm.handlers.click();
  same(ctx.posts, [{ p: "/admin/orders/5/cancel", body: { refund: true, restock: true } }]);

  // packing slip: prices by default, none after the hide-prices tick
  ctx = await boot("editor");
  await buttons(panel(ctx), "HL-1042")[0].handlers.click();
  await buttons(panel(ctx), "Packing slip")[0].handlers.click();
  let slip = ctx.els["#slip"];
  assert.equal(slip.hidden, false);
  assert.equal(panel(ctx).hidden, true);
  let s = textOf(slip);
  assert.match(s, /Packing slip HL-1042/);
  // address lines are compact divs, not paragraphs
  const addr = find(slip, (n) => n.className === "slip-address")[0];
  assert.ok(addr.children.length > 1 && addr.children.every((c) => c.tag === "div"));
  assert.match(s, /TT-MOS/);
  assert.match(s, /Waffle tea towel, Moss \(Ships in May\)/);
  assert.match(s, /£10\.00/);
  assert.match(s, /total £32\.95/);
  const hide = find(slip, (n) => n.tag === "input" && n.type === "checkbox")[0];
  hide.checked = true;
  await hide.handlers.change();
  await settle();
  slip = ctx.els["#slip"];
  s = textOf(slip);
  assert.equal(ctx.routes.filter((r) => r.p === "/admin/orders/5/slip").pop().query.hide_prices, "1");
  assert.doesNotMatch(s, /£/);
  assert.match(s, /TT-MOS/);
  assert.match(s, /\(Ships in May\)/);
  assert.match(s, /Print this page from your browser/);
  await buttons(slip, "Back")[0].handlers.click();
  assert.equal(slip.hidden, true);
  assert.equal(panel(ctx).hidden, false);

  // CSV is shown in a box to copy
  ctx = await boot("owner");
  await buttons(panel(ctx), "Export CSV")[0].handlers.click();
  const box = find(panel(ctx), (n) => n.tag === "textarea")[0];
  assert.match(box.value, /^number,created/);
  assert.match(textOf(panel(ctx)), /Copy it \(Ctrl\+C\) into a spreadsheet/);

  // with a download bridge the button asks for the file and shows no box
  ctx = await boot("owner", { download: () => ({ ok: true }) });
  await buttons(panel(ctx), "Export CSV")[0].handlers.click();
  same(ctx.downloads, [{ path: "/admin/orders.csv", query: {} }]);
  assert.equal(find(panel(ctx), (n) => n.tag === "textarea").length, 0);
  // a refusal shows the message; a rejection shows its text
  ctx = await boot("owner", { download: () => ({ ok: false }) });
  await buttons(panel(ctx), "Export CSV")[0].handlers.click();
  assert.match(ctx.notice().textContent, /limited to 5000 orders. Search the All tab/);
  // a body the host does pass wins
  ctx = await boot("owner", { download: () => ({ ok: false, body: JSON.stringify({ error: "Too many." }) }) });
  await buttons(panel(ctx), "Export CSV")[0].handlers.click();
  assert.equal(ctx.notice().textContent, "Too many.");
  ctx = await boot("owner", { download: () => { throw new Error("One download per click."); } });
  await buttons(panel(ctx), "Export CSV")[0].handlers.click();
  assert.equal(ctx.notice().textContent, "One download per click.");

  // the Discount code filter is an ordinary input of the All tab
  ctx = await boot("owner");
  await buttons(panel(ctx), /^All/)[0].handlers.click();
  const labelOf = (c, text) => find(panel(c), (n) => n.tag === "label" && textOf(n).startsWith(text))[0];
  assert.equal(find(labelOf(ctx, "Discount code"), (n) => n.tag === "input")[0].disabled, false);
  assert.ok(!/arrives with discounts/.test(textOf(panel(ctx))));

  // search sends the filters, every control has a label
  const ctl = (c, text) => find(labelOf(c, text), (n) => n.tag === "input" || n.tag === "select")[0];
  for (const t of ["Search: number, name, email", "From", "To", "Status", "Tag", "Discount code"]) assert.ok(labelOf(ctx, t), `label ${t}`);
  ctl(ctx, "Search").value = " 1042 ";
  ctl(ctx, "From").value = "2027-03-01";
  ctl(ctx, "Status").value = "paid";
  ctl(ctx, "Tag").value = "wholesale";
  ctl(ctx, "Discount code").value = " SPRING10 ";
  await buttons(panel(ctx), "Search")[0].handlers.click();
  same(ctx.routes.filter((r) => r.p === "/admin/orders").pop().query, { tab: "all", q: "1042", from: "2027-03-01", status: "paid", tag: "wholesale", code: "SPRING10" });
  assert.equal(ctl(ctx, "Search").value, "1042", "the search stays in the box");
  assert.equal(ctl(ctx, "Discount code").value, "SPRING10", "the code stays in the box");
  // Export CSV on the All tab sends the search; on another tab it sends none
  ctx = await boot("owner", { download: () => ({ ok: true }) });
  await buttons(panel(ctx), /^All/)[0].handlers.click();
  ctl(ctx, "From").value = "2027-03-01";
  await buttons(panel(ctx), "Search")[0].handlers.click();
  await buttons(panel(ctx), "Export CSV")[0].handlers.click();
  same(ctx.downloads.pop(), { path: "/admin/orders.csv", query: { from: "2027-03-01" } });
  await buttons(panel(ctx), /^Shipped/)[0].handlers.click();
  await buttons(panel(ctx), "Export CSV")[0].handlers.click();
  same(ctx.downloads.pop(), { path: "/admin/orders.csv", query: {} });
  await buttons(panel(ctx), /^Shipped/)[0].handlers.click();
  assert.equal(ctx.routes.filter((r) => r.p === "/admin/orders").pop().query.q, undefined);

  // the Not paid tab lists the unpaid checkouts: email, items, total, reminder state, and only an Open button
  for (const role of ["editor", "owner"]) {
    ctx = await boot(role);
    await buttons(panel(ctx), /^Not paid/)[0].handlers.click();
    assert.equal(ctx.routes.filter((r) => r.p === "/admin/orders").pop().query.tab, "not_paid");
    const np = find(panel(ctx), (n) => n.tag === "tr").slice(1);
    assert.equal(np.length, 3);
    same(find(np[0], (n) => n.tag === "td").map((td) => td.attrs["data-label"]), ["Checkout", "Email", "Items", "Total", "Reminder", "Action"]);
    const t0 = textOf(np[0]);
    assert.match(t0, /Checkout 9 checkout expired/);
    assert.match(t0, /buyer@example\.test/);
    assert.match(t0, /Waffle tea towel, Moss \u00d7 1; Smoked sea salt 200g \u00d7 2/);
    assert.match(t0, /£32\.95/);
    assert.match(t0, /reminder sent/);
    assert.match(textOf(np[1]), /Checkout 8 cancelled/);
    assert.doesNotMatch(textOf(np[1]), /reminder/);
    assert.match(textOf(np[2]), /reminder due/);
    assert.equal(buttons(panel(ctx), "Open").length, 3);
    assert.equal(find(panel(ctx), (n) => n.type === "checkbox").length, 0, "no tick boxes on unpaid checkouts");
    assert.equal(buttons(panel(ctx), /Mark shipped|Print slips|Refund|Cancel/).length, 0);
    assert.doesNotMatch(textOf(panel(ctx)), /appear here from 0\.3/);
    // Open shows the checkout detail
    await buttons(panel(ctx), "Open")[0].handlers.click();
    assert.equal(ctx.routes.filter((r) => /^\/admin\/orders\/\d+$/.test(r.p)).pop().p, "/admin/orders/9");
    assert.match(textOf(panel(ctx)), /Checkout 9 checkout expired/);
  }
  ctx = await boot("owner", { notPaid: [] });
  await buttons(panel(ctx), /^Not paid/)[0].handlers.click();
  assert.match(textOf(panel(ctx)), /No unpaid checkouts in the last 30 days\./);

  // row checkboxes are named by order number
  ctx = await boot("editor");
  const boxLabels = find(panel(ctx), (n) => n.tag === "label" && find(n, (c) => c.type === "checkbox").length === 1);
  same(boxLabels.map(textOf), ["Select HL-1046", "Select HL-1042"]);

  // bulk bar: counts follow the ticks, ship posts the ids, the 51st is refused
  const pick = async (c, i, on = true) => {
    const box = find(find(panel(c), (n) => n.tag === "label" && n.className === "pick-box")[i], (n) => n.type === "checkbox")[0];
    box.checked = on;
    await box.handlers.change();
    return box;
  };
  assert.equal(buttons(panel(ctx), /^Mark shipped \(0\)/)[0].disabled, true);
  await pick(ctx, 0);
  await pick(ctx, 1);
  assert.equal(buttons(panel(ctx), "Mark shipped (2)").length, 1);
  await pick(ctx, 1, false);
  assert.equal(buttons(panel(ctx), "Mark shipped (1)").length, 1);
  await pick(ctx, 1);
  ctx.posts.length = 0;
  await buttons(panel(ctx), "Mark shipped (2)")[0].handlers.click();
  same(ctx.posts, [{ p: "/admin/orders/ship", body: { ids: [7, 5] } }]);
  assert.match(ctx.notice().textContent, /^Shipped 0, skipped 0/);

  const many = Array.from({ length: 51 }, (_, i) => ({ ...ROWS[1], id: 100 + i, number: 2000 + i, ref: `HL-${2000 + i}` }));
  const bigCtx = await load({ files: FILES, status: { role: "editor" }, respond: (m, p) => (p === "/admin/orders" ? reply(200, { ok: true, rows: many, counts: {}, next: 0 }) : reply(404, {})) });
  await settle();
  let last;
  for (let i = 0; i < 51; i++) last = await pick(bigCtx, i);
  assert.equal(last.checked, false, "the 51st tick is undone");
  assert.equal(buttons(panel(bigCtx), "Mark shipped (50)").length, 1);
  assert.match(bigCtx.notice().textContent, /Select at most 50 orders\./);

  // bulk slips: one slip per order in the one slip view, each with a page break
  ctx = await boot("editor");
  await pick(ctx, 0);
  await pick(ctx, 1);
  await buttons(panel(ctx), "Print slips (2)")[0].handlers.click();
  await settle();
  const view = ctx.els["#slip"];
  assert.equal(view.hidden, false);
  const pages = find(view, (n) => n.className === "slip slip-break");
  assert.equal(pages.length, 2);
  same(pages.map((n) => /Packing slip (HL-\d+)/.exec(textOf(n))[1]), ["HL-7", "HL-1042"]);
  same(ctx.routes.filter((r) => /slip$/.test(r.p)).map((r) => r.p), ["/admin/orders/7/slip", "/admin/orders/5/slip"]);
  assert.match(textOf(view), /Print this page from your browser/);

  // the ship form posts the chosen lines only, with the parcels and tracking link
  ctx = await boot("editor", { order: { status: "partly_shipped", lines: ORDER.lines.map((l) => (l.pos === 1 ? { ...l, shipped: 1, left: 0 } : l)), fulfilments: [{ id: 3, lines: [{ pos: 1, qty: 1 }], tracking_url: "https://track.example.com/1", shipped_at: "2027-03-13T10:00:00Z", actor: "u1" }] } });
  await buttons(panel(ctx), "HL-1042")[0].handlers.click();
  assert.match(textOf(panel(ctx)), /1 \(parcel 1\)/);
  const qtyBox = (c, name) => find(c, (n) => n.tag === "label" && textOf(n).startsWith(`Ship qty: ${name}`)).map((l) => find(l, (n) => n.type === "number")[0])[0];
  assert.equal(qtyBox(panel(ctx), "Waffle tea towel, Moss").disabled, true);
  qtyBox(panel(ctx), "Smoked sea salt 200g").value = "1";
  qtyBox(panel(ctx), "Gift wrapping").value = "0";
  find(panel(ctx), (n) => n.tag === "input" && n.placeholder === "https://")[0].value = "https://track.example.com/2";
  ctx.posts.length = 0;
  await buttons(panel(ctx), "Mark shipped")[0].handlers.click();
  same(ctx.posts, [{ p: "/admin/orders/5/ship", body: { tracking_url: "https://track.example.com/2", lines: [{ pos: 2, qty: 1 }] } }]);
  assert.ok(find(panel(ctx), (n) => n.tag === "label" && textOf(n).startsWith("Tracking URL (https)")).length);

  // over-shipping is refused before the call
  qtyBox(panel(ctx), "Smoked sea salt 200g").value = "3";
  ctx.posts.length = 0;
  await buttons(panel(ctx), "Mark shipped")[0].handlers.click();
  assert.equal(ctx.posts.length, 0);
  assert.ok(ctx.notice().classes.has("error"));

  // a partly shipped order can be closed with nothing more to send
  ctx.posts.length = 0;
  await buttons(panel(ctx), "Nothing more to send")[0].handlers.click();
  same(ctx.posts, [{ p: "/admin/orders/5/ship", body: { finish: true } }]);

  // timeline: actor labels
  const events = [
    { at: "2027-03-14T10:12:00Z", actor: "stripe", kind: "refund", text: "refunded 500 in the Stripe dashboard" },
    { at: "2027-03-13T16:40:00Z", actor: "u1", kind: "status", text: "partly_shipped parcel 412" },
    { at: "2027-03-13T09:03:00Z", actor: "u2", kind: "note", text: "Scarf back in stock Friday" },
    { at: "2027-03-12T09:12:00Z", actor: "buyer", kind: "status", text: "withdrawal requested" },
    { at: "2027-03-12T09:11:00Z", actor: "system", kind: "mail", text: "order_paid" },
    { at: "2027-03-12T09:10:00Z", actor: "stripe", kind: "payment", text: "paid 4999" },
    { at: "2027-03-12T09:09:00Z", actor: "u1", kind: "status", text: "cancelled" },
  ];
  const fulfilments = [{ id: 398, lines: [] }, { id: 412, lines: [] }];
  ctx = await load({ files: FILES, status: { role: "editor", user_id: "u1" }, respond: server({ order: { events, fulfilments } }).respond });
  await settle();
  await buttons(panel(ctx), "HL-1042")[0].handlers.click();
  const items = find(find(panel(ctx), (n) => n.className === "timeline")[0], (n) => n.tag === "li").map(textOf);
  assert.match(items[0], /Refund of £5\.00 made in the Stripe dashboard by Stripe$/);
  assert.match(items[1], /Parcel 2 shipped by you$/);
  assert.match(items[2], /Note: "Scarf back in stock Friday" by a team member$/);
  assert.match(items[3], /by buyer$/);
  assert.doesNotMatch(items[4], / by /);
  assert.match(items[5], /Payment of £49\.99 received by Stripe$/);
  assert.match(items[6], /Order cancelled by you$/);
  assert.doesNotMatch(items.join("\n"), /\b(4999|412|partly_shipped)\b/);
  assert.match(textOf(panel(ctx)), /Timeline/);

  // a note posts, then the form is empty again; the note box is labelled
  ctx = await boot("editor");
  await buttons(panel(ctx), "HL-1042")[0].handlers.click();
  const noteLabel = find(panel(ctx), (n) => n.tag === "label" && textOf(n).startsWith("Add a staff note (not shown to the buyer)"))[0];
  find(noteLabel, (n) => n.tag === "textarea")[0].value = " Pack in tissue ";
  ctx.posts.length = 0;
  await buttons(panel(ctx), "Add note")[0].handlers.click();
  same(ctx.posts, [{ p: "/admin/orders/5/note", body: { text: "Pack in tissue" } }]);
  const again = find(panel(ctx), (n) => n.tag === "label" && textOf(n).startsWith("Add a staff note"))[0];
  assert.equal(find(again, (n) => n.tag === "textarea")[0].value, "");
  assert.equal(find(again, (n) => n.tag === "textarea")[0].maxLength, 1000);

  // tags show as chips and save as a list
  assert.equal(find(panel(ctx), (n) => n.className === "chip").length, 1);
  const tagLabel = find(panel(ctx), (n) => n.tag === "label" && textOf(n).startsWith("Tags (comma separated"))[0];
  find(tagLabel, (n) => n.tag === "input")[0].value = "wholesale, gift , ";
  ctx.posts.length = 0;
  await buttons(panel(ctx), "Save tags")[0].handlers.click();
  same(ctx.posts, [{ p: "/admin/orders/5/tags", body: { tags: ["wholesale", "gift"] } }]);

  // a digital line lists its files with uses and expiry; only the owner can reset them
  const dls = { method: "digital", downloads: [
    { pos: 1, media_id: "a", used: 2, max_uses: 5, until: "2027-04-10T09:00:00Z" },
    { pos: 1, media_id: "b", used: 0, max_uses: 5, until: "2027-04-10T09:00:00Z" },
  ] };
  ctx = await boot("editor", { order: dls });
  await buttons(panel(ctx), "HL-1042")[0].handlers.click();
  assert.match(textOf(panel(ctx)), /Downloads Waffle tea towel, Moss File 1: 2 of 5 used, until .*File 2: 0 of 5 used/);
  assert.equal(buttons(panel(ctx), "Reset downloads").length, 0);
  assert.doesNotMatch(textOf(panel(ctx)), /Ship to/);
  ctx = await boot("owner", { order: dls });
  await buttons(panel(ctx), "HL-1042")[0].handlers.click();
  assert.equal(buttons(panel(ctx), "Reset downloads").length, 1);
  ctx.posts.length = 0;
  await buttons(panel(ctx), "Reset downloads")[0].handlers.click();
  same(ctx.posts, [{ p: "/admin/orders/5/downloads/reset", body: { pos: 1 } }]);
  assert.equal(ctx.notice().textContent, "Downloads reset.");
  // an order without downloads shows no such block
  ctx = await boot("owner");
  await buttons(panel(ctx), "HL-1042")[0].handlers.click();
  assert.doesNotMatch(textOf(panel(ctx)), /Downloads/);

  console.log("orders_ui_test: ok");
})().catch((e) => { console.error(e); process.exit(1); });
