// Run with: node jstest/giftcards_test.js
// Runs ui/app.js and then ui/giftcards.js in one context against a minimal DOM
// stub, as the browser loads them; no dependencies.
"use strict";
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const ui = (name) => fs.readFileSync(path.join(__dirname, "..", "ui", name), "utf8");
const appSrc = ui("app.js");
const giftSrc = ui("giftcards.js");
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
  click() { this.clicked = true; }
  select() { this.selected = true; }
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

const MONEY = { id: 1, tail: "2XPD", recipient: "Mara", kind: "money", experience: "", party: 0, amount: 5000, balance: 3850, uses: 0, currency: "EUR", state: "active", valid_until: "2031-12-22T10:00:00Z", send_at: null };
const LIST = {
  ok: true, outstanding: 431000, currency: "EUR",
  cards: [
    MONEY,
    { ...MONEY, id: 2, tail: "AAAA", recipient: "Noor", state: "scheduled", send_at: "2026-12-24T08:00:00Z" },
    { ...MONEY, id: 3, tail: "BBBB", recipient: "", balance: 0, state: "spent" },
    { ...MONEY, id: 4, tail: "CCCC", state: "expired" },
    { ...MONEY, id: 5, tail: "DDDD", balance: 0, state: "void" },
    { ...MONEY, id: 6, tail: "EEEE", kind: "experience", experience: "Tasting", party: 2, amount: 17000, balance: 0, uses: 1 },
  ],
};
const CHECK = { ok: true, id: 1, kind: "money", state: "active", balance: 5000, uses_left: 0, experience: "", party: 0, valid_until: "2031-12-22T10:00:00Z", expired: false, currency: "EUR" };

async function load({ role = "owner", handler = () => null } = {}) {
  const els = new Proxy({}, { get(t, k) { return (t[k] ??= new Node(k)); } });
  const routes = [];
  let copied = 0;
  const document = { execCommand: () => { copied++; return true; }, querySelector: (s) => els[s], createElement: (t) => new Node(t) };
  const hatamoto = {
    ready: Promise.resolve(),
    route: async (method, p, body, query) => {
      // core refuses a query string in the path: it goes in the fourth argument
      if (p.includes("?")) return { status: 0, error: "bad route" };
      routes.push({ method, p, body, query });
      const custom = handler(method, p, body);
      if (custom) return custom;
      if (p === "/admin/status") return reply(200, { ok: true, role, counts: {}, currency: "EUR", currency_exp: 2, payments: {} });
      if (method === "GET" && p === "/admin/giftcards" && query?.format === "csv") return { status: 200, body: "code,state\n" };
      if (method === "GET" && p.startsWith("/admin/giftcards")) return reply(200, LIST);
      if (/^\/admin\/setup\//.test(p)) return reply(200, { ok: true, rows: [] });
      if (p === "/admin/giftcards/check") return reply(200, CHECK);
      if (p === "/admin/giftcards/redeem") return reply(200, { ok: true, left: 1150 });
      return reply(200, { ok: true, left: 2000, code: "GC-ABCD-EFGH" });
    },
  };
  const mod = { exports: {} };
  let clock = 1000000;
  class FakeDate extends Date { static now() { return clock; } }
  const made = [];
  const URLStub = { createObjectURL: () => "blob:x", revokeObjectURL: () => {} };
  const context = vm.createContext({ document, hatamoto, module: mod, setTimeout: () => 0, Date: FakeDate, URL: URLStub, Blob: class { constructor(parts) { made.push(parts.join("")); } } });
  vm.runInContext(appSrc, context);
  await mod.exports.started;
  const app = mod.exports;
  vm.runInContext(giftSrc, context);
  return { get copied() { return copied; }, els, routes, app, made, tick: (ms) => { clock += ms; }, panel: els["#panel-giftcards"], notice: els["#notice"] };
}

const posts = (ctx) => ctx.routes.filter((r) => r.method === "POST");
const button = (n, text) => find(n, (x) => x.tag === "button" && x.textContent === text)[0];
const input = (n, name) => find(n, (x) => x.name === name)[0];

(async () => {
  for (const bad of [/innerHTML|insertAdjacentHTML/, /\beval\s*\(/, /\b(confirm|alert|prompt)\s*\(/, /\bfetch\s*\(/, /localStorage/, /https?:\/\//i]) {
    assert.ok(!bad.test(giftSrc), `ui/giftcards.js must not match ${bad}`);
  }
  assert.ok(html.includes('id="tab-giftcards"') && html.includes(">Gift cards<") && html.includes('id="panel-giftcards"'));
  assert.ok(html.indexOf('src="app.js"') < html.indexOf('src="giftcards.js"'), "giftcards.js loads after app.js");

  // the tab loads the list and shows the outstanding total and the states
  let ctx = await load();
  await ctx.app.showTab("giftcards");
  assert.equal(ctx.routes.at(-1).p, "/admin/giftcards");
  assert.ok(ctx.els["#tab-giftcards"].handlers.click, "the tab is wired");
  assert.equal(ctx.panel.hidden, false);
  assert.equal(ctx.els["#panel-setup"].hidden, true);
  assert.equal(find(ctx.panel, (n) => n.id === "gift-outstanding")[0].textContent, "Outstanding \u20ac4310");
  const rowText = (id) => textOf(find(ctx.panel, (n) => n.id === `gift-row-${id}`)[0]);
  assert.ok(rowText(1).includes("...2XPD") && rowText(1).includes("Mara") && rowText(1).includes("\u20ac50") && rowText(1).includes("\u20ac38.50") && rowText(1).includes("Active"));
  assert.ok(rowText(2).includes("Sends 24 Dec 2026"));
  assert.ok(rowText(3).includes("Spent") && rowText(4).includes("Expired") && rowText(5).includes("Void"));
  assert.ok(rowText(6).includes("Tasting for 2"));

  // desk: check, then redeem the typed amount in a decimal string
  const redeem = find(ctx.panel, (n) => n.id === "gift-redeem")[0];
  input(redeem, "code").value = "gc-2xpd";
  await button(redeem, "Check").handlers.click();
  same(posts(ctx).at(-1), { method: "POST", p: "/admin/giftcards/check", body: { code: "gc-2xpd" } });
  assert.ok(textOf(redeem).includes("Balance \u20ac50") && textOf(redeem).includes("Valid until 22 Dec 2031"));
  const amount = input(redeem, "amount");
  amount.value = "38.50";
  amount.handlers.input();
  const go = button(redeem, "Redeem \u20ac38.50");
  assert.ok(go, "the button shows the amount");
  await go.handlers.click();
  same(posts(ctx).at(-1), { method: "POST", p: "/admin/giftcards/redeem", body: { code: "gc-2xpd", amount: "38.50" } });
  assert.equal(ctx.notice.textContent, "Done. \u20ac11.50 left.");
  assert.equal(ctx.routes.at(-1).p, "/admin/giftcards", "the list is loaded again");
  assert.equal(input(find(ctx.panel, (n) => n.id === "gift-redeem")[0], "code").value, "", "the code is cleared");

  // a bad amount sends nothing
  const redeem2 = find(ctx.panel, (n) => n.id === "gift-redeem")[0];
  input(redeem2, "code").value = "GC-2XPD";
  await button(redeem2, "Check").handlers.click();
  input(redeem2, "amount").value = "1.234";
  const before = posts(ctx).length;
  await button(redeem2, "Redeem").handlers.click();
  assert.equal(posts(ctx).length, before);
  assert.equal(ctx.notice.classes.has("error"), true);

  // an experience card shows its use button
  ctx = await load({ handler: (m, p) => (p === "/admin/giftcards/check" ? reply(200, { ...CHECK, kind: "experience", experience: "Tasting", party: 2, uses_left: 1 }) : null) });
  await ctx.app.showTab("giftcards");
  let desk = find(ctx.panel, (n) => n.id === "gift-redeem")[0];
  input(desk, "code").value = "GC-2XPD";
  await button(desk, "Check").handlers.click();
  await button(desk, "Use: Tasting for 2").handlers.click();
  same(posts(ctx).at(-1), { method: "POST", p: "/admin/giftcards/redeem", body: { code: "GC-2XPD", use: true } });
  assert.equal(ctx.notice.textContent, "Done. Tasting for 2 used.");

  // an unknown code and a refusal show their fixed text
  ctx = await load({ handler: (m, p) => (p === "/admin/giftcards/check" ? reply(404, { ok: false, error: "not_found" }) : null) });
  await ctx.app.showTab("giftcards");
  desk = find(ctx.panel, (n) => n.id === "gift-redeem")[0];
  input(desk, "code").value = "nope";
  await button(desk, "Check").handlers.click();
  assert.equal(ctx.notice.textContent, "No card with that code.");

  // the owner issues, adjusts and voids; the code is shown once
  ctx = await load();
  await ctx.app.showTab("giftcards");
  const issue = find(ctx.panel, (n) => n.id === "gift-issue")[0];
  assert.ok(issue, "the owner sees the issue form");
  input(issue, "amount").value = "75";
  input(issue, "recipient_name").value = "Lima";
  input(issue, "reason").value = "Contest prize";
  await button(issue, "Issue").handlers.click();
  same(posts(ctx).at(-1), { method: "POST", p: "/admin/giftcards", body: { amount: "75", recipient_name: "Lima", recipient_email: "", message: "", send_on: "", reason: "Contest prize" } });
  assert.ok(ctx.notice.textContent.includes("GC-ABCD-EFGH"));
  const row = find(ctx.panel, (n) => n.id === "gift-row-1")[0];
  await button(row, "Adjust").handlers.click();
  assert.equal(ctx.notice.textContent, "Write a reason first.");
  input(row, "reason").value = "Goodwill";
  input(row, "adjust").value = "-5";
  await button(row, "Adjust").handlers.click();
  same(posts(ctx).at(-1), { method: "POST", p: "/admin/giftcards/1/adjust", body: { amount: "-5", reason: "Goodwill" } });
  const voidRow = find(ctx.panel, (n) => n.id === "gift-row-1")[0];
  input(voidRow, "reason").value = "Lost card";
  const v = button(voidRow, "Void");
  await v.handlers.click();
  assert.equal(posts(ctx).at(-1).p, "/admin/giftcards/1/adjust", "the first click only arms");
  ctx.tick(1000);
  await v.handlers.click();
  same(posts(ctx).at(-1), { method: "POST", p: "/admin/giftcards/1/void", body: { reason: "Lost card" } });

  // an editor sees no owner controls; a refused call says so
  ctx = await load({ role: "editor" });
  await ctx.app.showTab("giftcards");
  assert.equal(find(ctx.panel, (n) => n.id === "gift-issue").length, 0);
  assert.equal(button(ctx.panel, "Adjust"), undefined);
  assert.equal(button(ctx.panel, "Void"), undefined);
  assert.ok(button(ctx.panel, "Check") && button(ctx.panel, "Export CSV"));
  ctx = await load({ role: "owner", handler: (m, p) => (p === "/admin/giftcards" && m === "POST" ? reply(403, { ok: false, error: "not allowed" }) : null) });
  await ctx.app.showTab("giftcards");
  const issue2 = find(ctx.panel, (n) => n.id === "gift-issue")[0];
  input(issue2, "amount").value = "10";
  await button(issue2, "Issue").handlers.click();
  assert.equal(ctx.notice.textContent, "Only the owner can do this.");
  ctx = await load({ role: "owner", handler: (m, p) => (p === "/admin/giftcards" && m === "POST" ? reply(503, { ok: false, error: "no site address" }) : null) });
  await ctx.app.showTab("giftcards");
  const issue3 = find(ctx.panel, (n) => n.id === "gift-issue")[0];
  input(issue3, "amount").value = "10";
  await button(issue3, "Issue").handlers.click();
  assert.equal(ctx.notice.textContent, "Set the site address and add a Reserve page first.");
  ctx = await load({ role: "owner", handler: (m, p) => (p === "/admin/giftcards" && m === "POST" ? reply(503, { ok: false, error: "unavailable" }) : null) });
  await ctx.app.showTab("giftcards");
  const issue4 = find(ctx.panel, (n) => n.id === "gift-issue")[0];
  input(issue4, "amount").value = "10";
  await button(issue4, "Issue").handlers.click();
  assert.equal(ctx.notice.textContent, "Gift cards are unavailable right now. Try again.");

  // the export shows the CSV to copy: the sandbox cannot download a file
  ctx = await load();
  await ctx.app.showTab("giftcards");
  await button(ctx.panel, "Export CSV").handlers.click();
  assert.equal(ctx.routes.at(-1).p, "/admin/giftcards");
  assert.equal(JSON.stringify(ctx.routes.at(-1).query), JSON.stringify({ format: "csv" }));
  assert.equal(ctx.made.length, 0, "no blob is made for a download");
  const csv = input(ctx.panel, "csv");
  assert.equal(csv.value, "code,state\n");
  assert.equal(csv.readOnly, true);
  await button(ctx.panel, "Copy").handlers.click();
  assert.equal(csv.selected, true);
  assert.equal(ctx.copied, 1);
  assert.equal(ctx.notice.textContent, "Copied.");

  // the filter reloads with q
  const q = input(ctx.panel, "q");
  q.value = "2XPD";
  await q.handlers.change();
  assert.equal(ctx.routes.at(-1).p, "/admin/giftcards");
  assert.equal(JSON.stringify(ctx.routes.at(-1).query), JSON.stringify({ q: "2XPD" }));

  console.log("giftcards_test ok");
})().catch((e) => { console.error(e); process.exit(1); });
