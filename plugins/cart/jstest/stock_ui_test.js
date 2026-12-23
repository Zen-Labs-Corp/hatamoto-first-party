// Run with: node jstest/stock_ui_test.js
// Runs ui/stock.js against a minimal DOM stub; no dependencies.
"use strict";
const assert = require("node:assert/strict");
const { load, reply, textOf, find, buttons, settle } = require("./dom.js");

const same = (got, want) => assert.equal(JSON.stringify(got), JSON.stringify(want));

const ROWS = [
  { product_id: "tea-towel", product: "Waffle tea towel", variant_key: "moss", variant: "Moss", sku: "TT-MOS", state: "low", tracked: true, on_hand: 3, reserved: 1, in_carts: 1, rules_conflict: false },
  { product_id: "tea-towel", product: "Waffle tea towel", variant_key: "ink", variant: "Ink", sku: "TT-INK", state: "sold out", tracked: true, on_hand: 0, reserved: 0, in_carts: 0, rules_conflict: true },
  { product_id: "sea-salt", product: "Smoked sea salt 200g", variant_key: "", variant: "", sku: "SS-200", state: "ok", tracked: true, on_hand: 24, reserved: 0, in_carts: 2, rules_conflict: false, no_weight: true },
  { product_id: "gift-wrap", product: "Gift wrapping", variant_key: "", variant: "", sku: "GW", state: "untracked", tracked: false, on_hand: 7, reserved: 0, in_carts: 0, rules_conflict: false },
];

async function boot(role, post, moves = {}, download) {
  const posts = [];
  const gets = [];
  const respond = (method, p, body, query) => {
    if (method === "GET" && p.startsWith("/admin/products/")) { gets.push(p + (query && query.moves === "1" ? "?moves=1" : "")); return reply(200, { ok: true, moves }); }
    if (method === "POST") { posts.push(body); return post ? post(body) : reply(200, { ok: true }); }
    if (p === "/admin/stock.csv") return { status: 200, body: "product,variant\nTea,Moss\n" };
    if (p === "/admin/stock") return reply(200, { ok: true, rows: ROWS, low: 2, threshold: 3, hour: "08:00", new_product_stock: "sold_out" });
    return reply(404, { error: "not found" });
  };
  const ctx = await load({ files: ["common.js", "stock.js", "app.js"], status: { role }, respond, download });
  ctx.posts = posts;
  ctx.gets = gets;
  await ctx.get("StockTab.open()");
  return ctx;
}

const panel = (ctx) => ctx.els["#panel-stock"];
const rowOf = (ctx, sku) => find(panel(ctx), (n) => n.tag === "tr").find((r) => textOf(r).includes(sku));

(async () => {
  // header counts the low variants; threshold and hour are read-only text
  let ctx = await boot("owner");
  let t = textOf(panel(ctx));
  assert.match(t, /2 low/);
  assert.match(t, /Low-stock alert at 3 \u00b7 Daily email at 08:00 UTC \(change in Settings\)/);
  assert.match(t, /Edit products in Content/);
  assert.equal(find(panel(ctx), (n) => n.tag === "input" && n.value === "08:00").length, 0);
  assert.match(textOf(rowOf(ctx, "TT-INK")), /sold out/);
  // every cell names its column, for the stacked narrow layout
  const heads = find(rowOf(ctx, "TT-INK"), (n) => n.tag === "td").map((td) => td.attrs["data-label"]);
  same(heads, ["Product", "Variant", "SKU", "On hand", "In carts", "Status"]);
  assert.match(textOf(rowOf(ctx, "TT-MOS")), /\blow\b/);

  // the No weight badge shows only on a row flagged no_weight
  const badge = (sku) => find(rowOf(ctx, sku), (n) => n.className === "badge").map((n) => n.textContent);
  same(badge("SS-200"), ["No weight"]);
  same(badge("TT-MOS"), []);
  same(badge("GW"), []);

  // Save posts the typed count with the count it was loaded with
  let r = rowOf(ctx, "TT-MOS");
  const input = find(r, (n) => n.tag === "input")[0];
  assert.equal(input.attrs["aria-label"], "On hand: Waffle tea towel, Moss");
  assert.equal(buttons(r, "Save")[0].attrs["aria-label"], "Save Waffle tea towel, Moss");
  assert.equal(buttons(r, "Stop tracking")[0].attrs["aria-label"], "Stop tracking Waffle tea towel, Moss");
  assert.equal(buttons(rowOf(ctx, "SS-200"), "Save")[0].attrs["aria-label"], "Save Smoked sea salt 200g");
  assert.equal(buttons(rowOf(ctx, "GW"), "Track")[0].attrs["aria-label"], "Track Gift wrapping");
  input.value = "12";
  await buttons(r, "Save")[0].handlers.click();
  same(ctx.posts, [{ product_id: "tea-towel", variant_key: "moss", on_hand: 12, was: 3, track: true }]);
  assert.equal(ctx.notice().textContent, "Saved.");

  // a decimal or negative count is refused before any call
  ctx = await boot("owner");
  r = rowOf(ctx, "TT-MOS");
  for (const bad of ["1.5", "-1", "", "100000"]) {
    find(r, (n) => n.tag === "input")[0].value = bad;
    await buttons(r, "Save")[0].handlers.click();
  }
  assert.equal(ctx.posts.length, 0);
  assert.match(textOf(r), /whole number from 0 to 99999/);

  // a 409 shows the server's text next to the row and keeps the typed value
  ctx = await boot("owner", () => reply(409, { ok: false, error: "3 are held in open checkouts", reserved: 3 }));
  r = rowOf(ctx, "TT-MOS");
  find(r, (n) => n.tag === "input")[0].value = "1";
  await buttons(r, "Save")[0].handlers.click();
  assert.match(textOf(r), /3 are held in open checkouts/);
  assert.equal(find(r, (n) => n.tag === "input")[0].value, "1");

  // stop tracking
  ctx = await boot("owner");
  await buttons(rowOf(ctx, "SS-200"), "Stop tracking")[0].handlers.click();
  same(ctx.posts, [{ product_id: "sea-salt", variant_key: "", was: 24, track: false }]);

  // an untracked row shows "not tracked" and Track
  ctx = await boot("owner");
  r = rowOf(ctx, "GW");
  assert.match(textOf(r), /not tracked/);
  assert.equal(find(r, (n) => n.tag === "input").length, 0);
  await buttons(r, "Track")[0].handlers.click();
  same(ctx.posts, [{ product_id: "gift-wrap", variant_key: "", on_hand: 0, was: 7, track: true }]);

  // a step or minimum that conflicts with max per order is flagged on its row only
  ctx = await boot("owner");
  assert.match(textOf(rowOf(ctx, "TT-INK")), /Max per order does not fit the step or minimum; fix it in the product/);
  assert.doesNotMatch(textOf(rowOf(ctx, "TT-MOS")), /Max per order/);

  // an editor can save
  ctx = await boot("editor");
  r = rowOf(ctx, "TT-MOS");
  find(r, (n) => n.tag === "input")[0].value = "5";
  await buttons(r, "Save")[0].handlers.click();
  await settle();
  same(ctx.posts, [{ product_id: "tea-towel", variant_key: "moss", on_hand: 5, was: 3, track: true }]);

  // History fetches the product once and shows its newest 20 moves under the row
  const moves = Array.from({ length: 25 }, (_, i) => ({ delta: i % 2 ? -2 : 8, reason: i % 2 ? "sale" : "count", ref: i % 2 ? "HL-7" : "", actor: i % 2 ? "system" : "u1", at: "2027-01-01T10:00:00Z" }));
  ctx = await boot("editor", null, { moss: moves, ink: [] });
  const hist = (sku) => buttons(rowOf(ctx, sku), "History")[0];
  assert.equal(hist("TT-MOS").attrs["aria-label"], "History: Waffle tea towel, Moss");
  assert.equal(ctx.gets.length, 0);
  await hist("TT-MOS").handlers.click();
  same(ctx.gets, ["/admin/products/tea-towel?moves=1"]);
  let items = find(panel(ctx), (n) => n.tag === "li");
  assert.equal(items.length, 20);
  assert.match(textOf(items[1]), /sale -2 HL-7 automatic/);
  assert.match(textOf(items[0]), /count \+8 staff/);
  // another variant of the same product reads from the cache, an empty one says so
  await hist("TT-INK").handlers.click();
  assert.equal(ctx.gets.length, 1);
  assert.match(textOf(panel(ctx)), /No stock changes yet/);
  // a second click closes it
  const trs = find(panel(ctx), (n) => n.tag === "tr" && n.className === "history");
  assert.equal(trs.filter((t) => !t.hidden).length, 2);
  await hist("TT-MOS").handlers.click();
  assert.equal(trs.filter((t) => !t.hidden).length, 1);

  // Download CSV is for the owner and asks the bridge for the file, with no box
  ctx = await boot("editor");
  assert.equal(buttons(panel(ctx), "Download CSV").length, 0);
  ctx = await boot("owner", null, {}, () => ({ ok: true }));
  await buttons(panel(ctx), "Download CSV")[0].handlers.click();
  same(ctx.downloads, [{ path: "/admin/stock.csv", query: {} }]);
  assert.equal(find(panel(ctx), (n) => n.tag === "textarea").length, 0);
  // a refusal shows the message
  ctx = await boot("owner", null, {}, () => ({ ok: false }));
  await buttons(panel(ctx), "Download CSV")[0].handlers.click();
  assert.match(ctx.notice().textContent, /could not be downloaded/);
  // without the bridge the route body opens in a box to copy
  ctx = await boot("owner");
  await buttons(panel(ctx), "Download CSV")[0].handlers.click();
  assert.match(find(panel(ctx), (n) => n.tag === "textarea")[0].value, /^product,variant/);

  console.log("stock_ui_test: ok");
})().catch((e) => { console.error(e); process.exit(1); });
