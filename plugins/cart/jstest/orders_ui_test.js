// Run with: node jstest/orders_ui_test.js
// Runs ui/orders.js against a minimal DOM stub; no dependencies.
"use strict";
const assert = require("node:assert/strict");
const { load, reply, textOf, find, buttons, settle } = require("./dom.js");

// same compares by JSON: the page runs in its own vm realm.
const same = (got, want) => assert.equal(JSON.stringify(got), JSON.stringify(want));

const FILES = ["common.js", "orders.js", "app.js"];

const ROWS = [
  { id: 7, number: 1046, ref: "HL-1046", status: "paid", method: "delivery", name: "Test Customer", email: "a@example.com", rate_name: "Tracked 48", currency: "GBP", items: 2, total: 1800, address_check: true, region: "GB-ORK", paid_at: "2027-03-11T08:40:00Z" },
  { id: 5, number: 1042, ref: "HL-1042", status: "paid", method: "delivery", name: "Test Customer", email: "b@example.com", rate_name: "Tracked 48", currency: "GBP", items: 3, total: 3295, address_check: false, paid_at: "2027-03-12T09:12:00Z" },
];

const ORDER = {
  ok: true, id: 5, number: 1042, ref: "HL-1042", status: "paid", hold_state: "sold", method: "delivery", rate_name: "Tracked 48",
  pickup: {}, country: "GB", region: "GB-LDS", address_check: false, currency: "GBP", items_total: 2995, shipping_total: 300, total: 3295,
  paid_amount: 3295, refunded_amount: 0, email: "b@example.com", name: "Test Customer", phone: "",
  ship_name: "Test Customer", ship_line1: "12 Elm Road", ship_line2: "", ship_city: "Leeds", ship_state: "", ship_postal_code: "LS6 2AB", ship_country: "GB",
  tracking_url: "", note: "It's a gift, no prices please", paid_at: "2027-03-12T09:12:00Z",
  lines: [
    { pos: 1, name: "Waffle tea towel", variant_label: "Moss", sku: "TT-MOS", unit_amount: 1000, qty: 1, tracked: true, restocked: 0 },
    { pos: 2, name: "Smoked sea salt 200g", variant_label: "", sku: "SS-200", unit_amount: 995, qty: 2, tracked: true, restocked: 0 },
    { pos: 3, name: "Gift wrapping", variant_label: "", sku: "GW", unit_amount: 0, qty: 1, tracked: false, restocked: 0 },
  ],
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
    if (p === "/admin/orders") return reply(200, { ok: true, tab: query.tab, rows: ROWS, counts: { to_pack: 4, to_collect: 2, withdrawals: 1 }, next: 0 });
    if (p === "/admin/orders/5") return reply(200, { ...ORDER, ...(over.order || {}) });
    if (p === "/admin/orders/5/slip") return reply(200, SLIP(query.hide_prices === "1"));
    if (p === "/admin/orders.csv") return { status: 200, body: "number,created\r\nHL-1042,2027-03-12\r\n" };
    return reply(404, { error: "not found" });
  };
  return { respond, posts };
}

async function boot(role, over) {
  const s = server(over);
  const ctx = await load({ files: FILES, status: { role }, respond: s.respond });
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
  same(ctx.posts, [{ p: "/admin/orders/5/ship", body: { tracking_url: "https://track.example.com/15502398" } }]);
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
  const qtys = find(panel(ctx), (n) => n.tag === "input" && n.type === "number");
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

  console.log("orders_ui_test: ok");
})().catch((e) => { console.error(e); process.exit(1); });
