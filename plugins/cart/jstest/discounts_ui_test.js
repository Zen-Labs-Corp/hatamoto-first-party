// Run with: node jstest/discounts_ui_test.js
// Runs ui/discounts.js against a minimal DOM stub; no dependencies.
"use strict";
const assert = require("node:assert/strict");
const { load, reply, textOf, find } = require("./dom.js");

const same = (got, want) => assert.equal(JSON.stringify(got), JSON.stringify(want));

const DISCOUNTS = [
  { id: 4, code: "SPRING10", title: "Spring sale", type: "percent", value: 1000, scope: "collections", scope_ids: ["3"], min_spend: 5000, min_qty: 0,
    starts_at: "2026-12-20T09:00:00+00:00", ends_at: null, max_uses: 100, once_per_email: true, active: true, used: 38, held: 2, amount_off: 41200,
    updated_at: "2027-01-01T10:00:00+00:00" },
  { id: 5, code: null, title: "Free delivery weekend", type: "free_shipping", value: 0, scope: "order", scope_ids: [], min_spend: 0, min_qty: 2,
    starts_at: null, ends_at: null, max_uses: 0, once_per_email: false, active: false, used: 0, held: 0, amount_off: 0, updated_at: "2027-01-02T10:00:00+00:00" },
];
const COLLECTIONS = [{ id: 3, title: "Knitwear" }, { id: 8, title: "Socks" }];

async function boot(role, { post } = {}) {
  const posts = [];
  const respond = (method, p, body) => {
    if (method === "POST") { posts.push(body); return post ? post(body) : reply(200, { ok: true, id: 9, updated_at: "2027-01-03T10:00:00.000000Z" }); }
    if (p === "/admin/discounts") return reply(200, { ok: true, discounts: DISCOUNTS, collections: COLLECTIONS, currency: "GBP" });
    return reply(404, { error: "not found" });
  };
  const ctx = await load({ files: ["common.js", "discounts.js", "app.js"], status: { role }, respond });
  ctx.posts = posts;
  await ctx.get("DiscountsTab.open()");
  return ctx;
}

const panel = (ctx) => ctx.els["#panel-discounts"];
const aria = (n) => n.attrs && n.attrs["aria-label"];
const control = (ctx, label) => find(panel(ctx), (n) => aria(n) === label)[0];
const click = (ctx, label) => control(ctx, label).handlers.click();
const typed = (ctx, label, value) => { const n = control(ctx, label); n.value = value; n.handlers.input(); };
const chosen = (ctx, label, value) => { const n = control(ctx, label); n.value = value; n.handlers.change(); };

(async () => {
  // the owner's list: what each does, its limits and its uses
  let ctx = await boot("owner");
  const text = textOf(panel(ctx));
  assert.match(text, /Discounts New discount/);
  assert.match(text, /SPRING10 Spring sale 10% Knitwear spend £50\.00 40 of 100 uses, once per email from 20 Dec 09:00 on Used 38 times · 2 in checkout · £412\.00 off/);
  assert.match(text, /Automatic: Free delivery weekend Free delivery Whole order 2 items none always off Used 0 times · £0\.00 off/);
  assert.equal(ctx.els["#tab-discounts"].hidden, false);

  // an editor does not get the tab
  ctx = await boot("editor");
  assert.equal(ctx.els["#tab-discounts"].hidden, true);

  // a new percent discount: 12.5 goes out as 1250 basis points, the start as UTC
  ctx = await boot("owner");
  await ctx.get("DiscountsTab.edit(null)");
  assert.equal(control(ctx, "Once per email").disabled, true, "once per email needs a code");
  typed(ctx, "Code", "SUMMER");
  assert.equal(control(ctx, "Once per email").disabled, false);
  typed(ctx, "Code", "");
  assert.equal(control(ctx, "Once per email").disabled, true);
  typed(ctx, "Code", "SUMMER");
  typed(ctx, "Value", "12.5");
  typed(ctx, "Starts (UTC)", "2026-12-20T09:00");
  typed(ctx, "Total uses", "50");
  control(ctx, "Once per email").checked = true;
  control(ctx, "Once per email").handlers.change();
  await click(ctx, "Save discount");
  assert.equal(ctx.posts.length, 1);
  same(ctx.posts[0].discount, { id: 0, code: "SUMMER", title: "", type: "percent", scope: "order", value: 1250, scope_ids: [], min_spend: 0,
    min_qty: 0, max_uses: 50, starts_at: "2026-12-20T09:00:00Z", ends_at: "", access_level: "", access_tiers: [], once_per_email: true, active: true });
  assert.equal(ctx.posts[0].action, "save");

  // the member scope: a level and comma-separated tiers
  ctx = await boot("owner");
  await ctx.get("DiscountsTab.edit(null)");
  typed(ctx, "Code", "FRIENDS");
  typed(ctx, "Value", "5");
  control(ctx, "Members").value = "members";
  control(ctx, "Members").handlers.change();
  typed(ctx, "Tiers (optional)", "friends, gold");
  await click(ctx, "Save discount");
  assert.equal(ctx.posts[0].discount.access_level, "members");
  same(ctx.posts[0].discount.access_tiers, ["friends", "gold"]);

  // a bad percentage or amount is refused before the server
  ctx = await boot("owner");
  await ctx.get("DiscountsTab.edit(null)");
  typed(ctx, "Code", "SUMMER");
  typed(ctx, "Value", "12.555");
  await click(ctx, "Save discount");
  assert.equal(ctx.posts.length, 0);
  assert.match(textOf(panel(ctx)), /A percentage is like 10 or 12\.5\./);
  assert.equal(ctx.get("DiscountsTab.parsePercentBP('100')"), 10000);
  assert.equal(ctx.get("DiscountsTab.parsePercentBP('0.05')"), 5);
  assert.ok(Number.isNaN(ctx.get("DiscountsTab.parsePercentBP('100.01')")));
  assert.ok(Number.isNaN(ctx.get("DiscountsTab.parsePercentBP('0')")));

  // an offer for collections with a fixed amount; the unchecked one is left out
  ctx = await boot("owner");
  await ctx.get("DiscountsTab.edit(null)");
  typed(ctx, "Title", "Knit offer");
  chosen(ctx, "Type", "fixed");
  typed(ctx, "Value", "5");
  chosen(ctx, "Applies to", "collections");
  const tick = control(ctx, "Collection Knitwear");
  tick.checked = true;
  tick.handlers.change();
  await click(ctx, "Save discount");
  assert.equal(ctx.posts[0].discount.value, 500);
  same(ctx.posts[0].discount.scope_ids, ["3"]);
  assert.equal(ctx.posts[0].discount.scope, "collections");
  assert.equal(ctx.posts[0].discount.code, "");

  // editing sends the token back; a stale save shows the message and reloads the list
  ctx = await boot("owner", { post: () => reply(409, { ok: false, error: "Changed elsewhere, reload." }) });
  await click(ctx, "Edit SPRING10");
  assert.equal(control(ctx, "Value").value, "10");
  assert.equal(control(ctx, "Starts (UTC)").value, "2026-12-20T09:00");
  await click(ctx, "Save discount");
  assert.equal(ctx.posts[0].updated_at, "2027-01-01T10:00:00+00:00");
  assert.equal(ctx.posts[0].discount.id, 4);
  assert.equal(ctx.notice().textContent, "Changed elsewhere, reload.");
  assert.match(textOf(panel(ctx)), /New discount/);

  // another refusal stays in the form
  ctx = await boot("owner", { post: () => reply(409, { ok: false, error: "That code is already used." }) });
  await ctx.get("DiscountsTab.edit(null)");
  typed(ctx, "Code", "SPRING10");
  typed(ctx, "Value", "5");
  await click(ctx, "Save discount");
  assert.match(textOf(panel(ctx)), /That code is already used\./);

  // delete is a two-click button and posts the id
  ctx = await boot("owner");
  await click(ctx, "Edit SPRING10");
  const del = find(panel(ctx), (n) => n.tag === "button" && n.textContent === "Delete")[0];
  await del.handlers.click();
  assert.equal(ctx.posts.length, 0);
  assert.equal(del.textContent, "Delete: click again");
  ctx.tick(1000);
  await del.handlers.click();
  same(ctx.posts[0], { action: "delete", discount: { id: 4 } });

  console.log("discounts_ui_test: ok");
})().catch((e) => { console.error(e); process.exit(1); });
