// Run with: node jstest/enquiries_test.js
// Runs ui/app.js and then ui/enquiries.js in one context against a minimal DOM
// stub, as the browser loads them; no dependencies.
"use strict";
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const ui = (name) => fs.readFileSync(path.join(__dirname, "..", "ui", name), "utf8");
const appSrc = ui("app.js");
const enqSrc = ui("enquiries.js");
const html = ui("index.html");

class Node {
  constructor(tag) {
    this.tag = tag;
    this.children = [];
    this.handlers = {};
    this.hidden = false;
    this.value = "";
    this.checked = false;
    this.textContent = "";
    this.className = "";
    this.classes = new Set();
    this.classList = { toggle: (c, on) => (on ? this.classes.add(c) : this.classes.delete(c)), add: (c) => this.classes.add(c), remove: (c) => this.classes.delete(c) };
  }
  append(...kids) { this.children.push(...kids); }
  replaceChildren(...kids) { this.children = kids; }
  addEventListener(type, fn) { this.handlers[type] = fn; }
}

const textOf = (n) => (typeof n === "string" ? n : [n.textContent, ...n.children.map(textOf)].join(" "));
function find(n, pred, out = []) {
  if (typeof n === "string") return out;
  if (pred(n)) out.push(n);
  n.children.forEach((c) => find(c, pred, out));
  return out;
}
const same = (got, want, msg) => assert.equal(JSON.stringify(got), JSON.stringify(want), msg);
const reply = (status, obj) => ({ status, body: JSON.stringify(obj) });

const ROW = {
  id: 5, status: "new", day: "2027-01-16", at_time: "19:30", party: 12, space_name: "The Cellar", exclusive: false, occasion: "Birthday", budget: "60",
  name: "Lima", email: "lima@example.com", phone: "555 0100", notes: "Cake", replies: [], deposit_cents: null, currency: "EUR", hold: false,
  owner_mailed: true, guest_mailed: true, payment: null,
};
const PAID = { ...ROW, id: 6, status: "booked", name: "Mara", deposit_cents: 20000, payment: { status: "paid", amount_cents: 20000, refunded_cents: 0 } };
const LIST = {
  ok: true, deposits_ready: true, lost_this_month: 2, areas: [{ id: 1, name: "Terrace" }],
  enquiries: [ROW, { ...ROW, id: 7, status: "replied", name: "Noor", space_name: "" }, { ...ROW, id: 8, status: "lost", name: "Omar" }, PAID],
};

async function load(list = LIST, deposit = { ok: true, status: "replied", mailed: true }) {
  const els = new Proxy({}, { get(t, k) { return (t[k] ??= new Node(k)); } });
  const routes = [];
  const document = { querySelector: (s) => els[s], createElement: (t) => new Node(t) };
  const hatamoto = {
    ready: Promise.resolve(),
    route: async (method, p, body) => {
      routes.push({ method, p, body });
      if (p === "/admin/status") return reply(200, { ok: true, role: "owner", counts: {}, currency: "EUR", currency_exp: 2, payments: {} });
      if (p === "/admin/enquiries" && method === "GET") return reply(200, list);
      if (/^\/admin\/setup\//.test(p)) return reply(200, { ok: true, rows: [] });
      return reply(200, deposit);
    },
  };
  const mod = { exports: {} };
  let clock = 1000000;
  class FakeDate extends Date { static now() { return clock; } }
  const context = vm.createContext({ document, hatamoto, module: mod, setTimeout: () => 0, Date: FakeDate });
  vm.runInContext(appSrc, context);
  await mod.exports.started;
  const app = mod.exports;
  vm.runInContext(enqSrc, context);
  return { els, routes, app, enq: mod.exports, tick: (ms) => { clock += ms; }, panel: els["#panel-enquiries"], notice: els["#notice"] };
}

const posts = (ctx) => ctx.routes.filter((r) => r.method === "POST");
const button = (n, text) => find(n, (x) => x.tag === "button" && x.textContent === text)[0];
const card = (ctx, id) => find(ctx.panel, (n) => n.id === `enq-card-${id}`)[0];

(async () => {
  // no markup injection, network or remote address in the new script
  for (const bad of [/innerHTML|insertAdjacentHTML/, /\beval\s*\(/, /\b(confirm|alert|prompt)\s*\(/, /\bfetch\s*\(/, /localStorage/, /https?:\/\//i]) {
    assert.ok(!bad.test(enqSrc), `ui/enquiries.js must not match ${bad}`);
  }
  // the tab, the panel and the script (after app.js)
  assert.ok(html.includes('id="tab-enquiries"') && html.includes(">Private dining<") && html.includes('id="panel-enquiries"'));
  assert.ok(html.indexOf('src="app.js"') < html.indexOf('src="enquiries.js"'), "enquiries.js loads after app.js");

  // five columns in order with the Client view labels, the lost count in the last
  let ctx = await load();
  await ctx.app.showTab("enquiries");
  assert.equal(ctx.routes.at(-1).p, "/admin/enquiries");
  assert.ok(ctx.els["#tab-enquiries"].handlers.click, "the tab is wired");
  assert.equal(ctx.els["#panel-enquiries"].hidden, false);
  assert.equal(ctx.els["#panel-setup"].hidden, true);
  const cols = find(ctx.panel, (n) => /\benq-col\b/.test(n.className));
  same(cols.map((c) => c.children[0].textContent), ["New", "Replied", "Deposit asked", "Booked", "Lost"]);
  assert.ok(textOf(cols[4].children[0]).includes("2 this month"));
  same(cols.map((c) => c.children.length - 1), [1, 1, 0, 1, 1]);

  // a card shows name, party, date and space
  const first = textOf(card(ctx, 5));
  for (const want of ["Lima, 12", "Sat 16 Jan 19:30", "The Cellar", "Birthday", "lima@example.com"]) assert.ok(first.includes(want), `card shows ${want}: ${first}`);
  assert.ok(textOf(card(ctx, 7)).includes("No space chosen"));
  assert.ok(textOf(card(ctx, 6)).includes("\u20ac200, paid"));

  // the deposit sends the typed amount in minor units
  const amount = find(card(ctx, 5), (n) => n.name === "amount")[0];
  amount.value = "200";
  await button(card(ctx, 5), "Request deposit").handlers.click();
  same(posts(ctx).at(-1), { method: "POST", p: "/admin/enquiries/5/deposit", body: { amount_cents: 20000 } });
  assert.equal(ctx.notice.textContent, "Deposit link sent.");
  assert.equal(ctx.routes.at(-1).p, "/admin/enquiries", "the list is loaded again");
  // a bad amount sends nothing
  const before = posts(ctx).length;
  find(card(ctx, 5), (n) => n.name === "amount")[0].value = "20.555";
  await button(card(ctx, 5), "Request deposit").handlers.click();
  assert.equal(posts(ctx).length, before);
  assert.equal(ctx.notice.classes.has("error"), true);
  // the area of a card without a space rides along
  const area = find(card(ctx, 7), (n) => n.tag === "select")[0];
  area.value = "1";
  find(card(ctx, 7), (n) => n.name === "amount")[0].value = "50";
  await button(card(ctx, 7), "Request deposit").handlers.click();
  same(posts(ctx).at(-1).body, { amount_cents: 5000, area_id: 1 });
  await button(card(ctx, 7), "Mark booked").handlers.click();
  same(posts(ctx).at(-1), { method: "POST", p: "/admin/enquiries/7/status", body: { status: "booked" } });

  // the reply posts the text; an empty one sends nothing
  const text = find(card(ctx, 5), (n) => n.name === "reply")[0];
  await button(card(ctx, 5), "Send reply").handlers.click();
  assert.equal(posts(ctx).at(-1).p, "/admin/enquiries/7/status");
  text.value = "We have room.";
  await button(card(ctx, 5), "Send reply").handlers.click();
  same(posts(ctx).at(-1), { method: "POST", p: "/admin/enquiries/5/reply", body: { text: "We have room." } });

  // lost needs the confirming click
  ctx = await load();
  await ctx.app.showTab("enquiries");
  let lost = button(card(ctx, 5), "Mark lost");
  await lost.handlers.click();
  assert.equal(posts(ctx).length, 0, "the first click only arms");
  assert.equal(lost.textContent, "Confirm lost");
  ctx.tick(1000);
  await lost.handlers.click();
  same(posts(ctx).at(-1), { method: "POST", p: "/admin/enquiries/5/status", body: { status: "lost" } });

  // a paid card offers the refund with the lost action
  ctx = await load();
  await ctx.app.showTab("enquiries");
  const refund = find(card(ctx, 6), (n) => n.name === "refund")[0];
  assert.ok(refund, "the paid card has the refund box");
  refund.checked = true;
  lost = button(card(ctx, 6), "Mark lost");
  await lost.handlers.click();
  ctx.tick(1000);
  await lost.handlers.click();
  same(posts(ctx).at(-1), { method: "POST", p: "/admin/enquiries/6/status", body: { status: "lost", refund: true } });
  assert.equal(find(card(ctx, 5), (n) => n.name === "refund").length, 0, "an unpaid card has no refund box");

  // without Stripe keys the deposit is off and says why
  ctx = await load({ ...LIST, deposits_ready: false });
  await ctx.app.showTab("enquiries");
  assert.equal(button(card(ctx, 5), "Request deposit").disabled, true);
  assert.ok(textOf(card(ctx, 5)).includes("Add your Stripe keys in Settings to request deposits."));

  // a link that was not mailed is shown to the owner
  ctx = await load(LIST, { ok: true, status: "deposit_requested", mailed: false, checkout_url: "https://checkout.example/pay" });
  await ctx.app.showTab("enquiries");
  find(card(ctx, 5), (n) => n.name === "amount")[0].value = "10";
  await button(card(ctx, 5), "Request deposit").handlers.click();
  assert.ok(ctx.notice.textContent.includes("mail was not sent") && ctx.notice.textContent.includes("https://checkout.example/pay"));

  console.log("enquiries_test ok");
})().catch((e) => { console.error(e); process.exit(1); });
