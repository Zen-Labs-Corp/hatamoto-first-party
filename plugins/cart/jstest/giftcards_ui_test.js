// Run with: node jstest/giftcards_ui_test.js
// Runs ui/giftcards.js against a minimal DOM stub; no dependencies.
"use strict";
const assert = require("node:assert/strict");
const { load, reply, textOf, find } = require("./dom.js");

const same = (got, want) => assert.equal(JSON.stringify(got), JSON.stringify(want));

const CARDS = [
  { id: 7, last4: "4HTE", initial: 5000, balance: 3500, currency: "GBP", send_at: "2027-01-01T10:00:00Z", sent_at: "2027-01-01T10:05:00Z", expires_at: null, status: "sent", source: "order HL-1049" },
  { id: 6, last4: "", initial: 2500, balance: 2500, currency: "GBP", send_at: "2027-02-14T08:00:00Z", sent_at: null, expires_at: null, status: "scheduled", source: "order HL-1048" },
  { id: 5, last4: "9WDA", initial: 1000, balance: 0, currency: "GBP", send_at: "2027-01-01T10:00:00Z", sent_at: null, expires_at: null, status: "disabled", source: "issued" },
];
const MOVES = [
  { at: "2027-01-01T10:00:00Z", delta: 5000, reason: "sale", order: "HL-1049" },
  { at: "2027-01-02T11:00:00Z", delta: -1500, reason: "spend", order: "HL-1051" },
];

async function boot(role, { post } = {}) {
  const posts = [];
  const queries = [];
  const respond = (method, p, body, query) => {
    if (p !== "/admin/gift-cards") return reply(404, { error: "not found" });
    if (method === "POST") { posts.push(body); return post ? post(body) : reply(200, { ok: true, id: 8 }); }
    queries.push(query);
    if (query && query.id) return reply(200, { ok: true, id: Number(query.id), moves: MOVES });
    return reply(200, { ok: true, cards: CARDS, more: false });
  };
  const ctx = await load({ files: ["common.js", "giftcards.js", "app.js"], status: { role }, respond });
  ctx.posts = posts;
  ctx.queries = queries;
  await ctx.get("GiftCardsTab.open()");
  return ctx;
}

const panel = (ctx) => ctx.els["#panel-giftcards"];
const aria = (n) => n.attrs && n.attrs["aria-label"];
const control = (ctx, label) => find(panel(ctx), (n) => aria(n) === label)[0];
const click = (ctx, label) => control(ctx, label).handlers.click();
const typed = (ctx, label, value) => { const n = control(ctx, label); n.value = value; n.handlers.input && n.handlers.input(); };

(async () => {
  // the list: masked card, amounts, source, send state and status; the owner has the tab
  let ctx = await boot("owner");
  const text = textOf(panel(ctx));
  assert.match(text, /••••4HTE £50\.00 £35\.00 order HL-1049 \d+ Jan 10:05 sent/);
  assert.match(text, /Not sent yet £25\.00 £25\.00 order HL-1048 due 14 Feb 08:00 scheduled/);
  assert.match(text, /••••9WDA £10\.00 £0\.00 issued disabled/);
  assert.equal(ctx.els["#tab-giftcards"].hidden, false);

  // an editor does not get the tab
  ctx = await boot("editor");
  assert.equal(ctx.els["#tab-giftcards"].hidden, true);

  // the ledger of one card
  ctx = await boot("owner");
  await click(ctx, "Ledger of ••••4HTE");
  same(ctx.queries[ctx.queries.length - 1], { id: "7" });
  assert.match(textOf(panel(ctx)), /Ledger ••••4HTE .*£50\.00 Sold HL-1049.*-£15\.00 Spent HL-1051/);

  // a disabled card has no Disable button; the others need a second click and post {do, id}
  ctx = await boot("owner");
  assert.equal(find(panel(ctx), (n) => n.tag === "button" && n.textContent === "Disable").length, 2);
  const dis = find(panel(ctx), (n) => n.tag === "button" && n.textContent === "Disable")[0];
  await dis.handlers.click();
  assert.equal(ctx.posts.length, 0);
  assert.equal(dis.textContent, "Disable: click again");
  ctx.tick(1000);
  await dis.handlers.click();
  same(ctx.posts, [{ do: "disable", id: 7 }]);

  // issue: the amount goes out in minor units; the code shows once and is gone when the tab closes
  ctx = await boot("owner", { post: () => reply(200, { ok: true, id: 8, code: "K7QM-2XRP-9WDA-4HTE" }) });
  typed(ctx, "Amount", "abc");
  await click(ctx, "Issue a card");
  assert.equal(ctx.posts.length, 0);
  assert.match(textOf(panel(ctx)), /Enter an amount like 25\.00\./);
  typed(ctx, "Amount", "25");
  typed(ctx, "Message", "Enjoy");
  await click(ctx, "Issue a card");
  same(ctx.posts, [{ do: "issue", amount: 2500, recipient: "", message: "Enjoy" }]);
  assert.match(textOf(panel(ctx)), /Copy this code now; it is not shown again\./);
  assert.equal(find(panel(ctx), (n) => n.tag === "input" && n.value === "K7QM-2XRP-9WDA-4HTE").length, 1);
  await ctx.get("showTab('orders')");
  const left = (n) => JSON.stringify(n, (k, v) => (k === "handlers" ? undefined : v));
  assert.ok(!left(panel(ctx)).includes("K7QM"), "the code is gone once the panel closes");
  await ctx.get("GiftCardsTab.open()");
  assert.ok(!left(panel(ctx)).includes("K7QM"), "the code is not back on reopening");

  // with a recipient no code comes back and the form says it is queued
  ctx = await boot("owner");
  typed(ctx, "Amount", "10");
  typed(ctx, "Recipient email", "friend@example.org");
  await click(ctx, "Issue a card");
  same(ctx.posts, [{ do: "issue", amount: 1000, recipient: "friend@example.org", message: "" }]);
  assert.match(textOf(panel(ctx)), /The card is queued/);
  assert.ok(!/Copy this code/.test(textOf(panel(ctx))));

  console.log("giftcards_ui_test: ok");
})().catch((e) => { console.error(e); process.exit(1); });
