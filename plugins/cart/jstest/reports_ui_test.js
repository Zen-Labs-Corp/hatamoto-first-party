// Run with: node jstest/reports_ui_test.js
// Runs ui/reports.js against a minimal DOM stub; no dependencies.
"use strict";
const assert = require("node:assert/strict");
const { load, reply, textOf, find, buttons, settle } = require("./dom.js");

const same = (got, want) => assert.equal(JSON.stringify(got), JSON.stringify(want));

const REPORT = {
  ok: true, time_zone: "Europe/Berlin", tz_fallback: false, from: "2026-02-14", to: "2026-03-15", currency: "EUR",
  sales: 841230, orders: 131, average: 6422, discounts: 5000, refunds: { count: 2, amount: 3000 }, net: 838230,
  days: [{ key: "2026-03-14", sales: 1000, orders: 1 }, { key: "2026-03-15", sales: 4000, orders: 2 }],
  months: [{ key: "2026-02", sales: 300000, orders: 50 }, { key: "2026-03", sales: 541230, orders: 81 }],
  top_products: [{ product_id: "tea", name: "Tea towel", qty: 40, sales: 120000 }],
  codes: [{ code: "SAVE10", uses: 12, discount: 9000 }],
  gift_card_owed: 115000, stock_value: { value: 250000, missing_cost: 3 }, other_currency_orders: 0,
};

async function boot(role, answer, download) {
  const gets = [];
  const respond = (method, p, body, query) => {
    if (method === "GET" && p === "/admin/reports") { gets.push(query || {}); return answer ? answer(query || {}) : reply(200, { ...REPORT, ...(query && query.from ? { from: query.from, to: query.to } : {}) }); }
    if (method === "GET" && p === "/admin/reports.csv") { gets.push({ csv: query }); return { status: 200, body: "date,orders\n2026-03-15,2\n" }; }
    return reply(404, { error: "not found" });
  };
  const ctx = await load({ files: ["common.js", "reports.js", "app.js"], status: { role }, respond, download });
  ctx.gets = gets;
  return ctx;
}

const panel = (ctx) => ctx.els["#panel-reports"];

(async () => {
  // the tab is for the owner only
  let ctx = await boot("editor");
  assert.equal(ctx.els["#tab-reports"].hidden, true);
  ctx = await boot("owner");
  assert.equal(ctx.els["#tab-reports"].hidden, false);

  // opening reads the default range and shows the figures
  await ctx.get("ReportsTab.open()");
  same(ctx.gets, [{}]);
  let t = textOf(panel(ctx));
  assert.match(t, /Sales, last 30 days/);
  assert.match(t, /8,412\.30/);
  assert.match(t, /Orders 131/);
  assert.match(t, /Average order/);
  assert.match(t, /Gift card balance owed/);
  assert.match(t, /1,150\.00/);
  assert.match(t, /Tea towel/);
  assert.match(t, /SAVE10/);
  assert.match(t, /2,500\.00/);
  assert.match(t, /3 variants have no cost/);
  assert.match(t, /Days follow the site time zone \(Europe\/Berlin\)/);
  assert.doesNotMatch(t, /does not share/);

  // up to 92 days it draws a bar per day, longer ranges a bar per month
  let bars = find(panel(ctx), (n) => n.className === "bar");
  assert.equal(bars.length, 2);
  assert.equal(bars[1].style.height, "100%");
  assert.equal(bars[0].style.height, "25%");
  assert.equal(bars[1].attrs["aria-label"], "2026-03-15: \u20ac40.00");
  assert.equal(bars[1].title, "2026-03-15: \u20ac40.00");

  // a preset sends from and to, counted back from the last day of the report
  let sel = find(panel(ctx), (n) => n.tag === "select")[0];
  sel.value = "7";
  sel.handlers.change();
  await settle();
  same(ctx.gets[1], { from: "2026-03-09", to: "2026-03-15" });
  sel = find(panel(ctx), (n) => n.tag === "select")[0];
  sel.value = "365";
  sel.handlers.change();
  await settle();
  same(ctx.gets[2], { from: "2025-03-16", to: "2026-03-15" });
  bars = find(panel(ctx), (n) => n.className === "bar");
  assert.equal(bars.length, 2);
  assert.match(bars[0].attrs["aria-label"], /^2026-02: /);

  // custom shows two dates and sends them
  sel = find(panel(ctx), (n) => n.tag === "select")[0];
  sel.value = "custom";
  sel.handlers.change();
  await settle();
  const dates = find(panel(ctx), (n) => n.tag === "input" && n.type === "date");
  assert.equal(dates.length, 2);
  dates[0].value = "2026-01-01";
  dates[1].value = "2026-01-31";
  buttons(panel(ctx), "Show")[0].handlers.click();
  await settle();
  same(ctx.gets[3], { from: "2026-01-01", to: "2026-01-31" });

  // without a download bridge the CSV opens in a box to copy, for the range on screen
  buttons(panel(ctx), "Download CSV")[0].handlers.click();
  await settle();
  same(ctx.gets[4], { csv: { from: "2026-01-01", to: "2026-01-31" } });
  const box = find(panel(ctx), (n) => n.tag === "textarea")[0];
  assert.match(box.value, /^date,orders/);

  // with a download bridge it asks for the file
  const asked = [];
  ctx.get("hatamoto").download = async (a) => { asked.push(a); return { ok: true }; };
  buttons(panel(ctx), "Download CSV")[0].handlers.click();
  await settle();
  same(asked, [{ path: "/admin/reports.csv", query: { from: "2026-01-01", to: "2026-01-31" } }]);

  // a bridge refusal shows the message and no box
  ctx = await boot("owner", null, () => ({ ok: false }));
  await ctx.get("ReportsTab.open()");
  buttons(panel(ctx), "Download CSV")[0].handlers.click();
  await settle();
  assert.match(ctx.notice().textContent, /could not be downloaded/);
  assert.equal(find(panel(ctx), (n) => n.tag === "textarea").length, 0);
  assert.equal(ctx.downloads.length, 1);

  // a host without the site time zone says so
  ctx = await boot("owner", () => reply(200, { ...REPORT, tz_fallback: true, time_zone: "UTC" }));
  await ctx.get("ReportsTab.open()");
  t = textOf(panel(ctx));
  assert.match(t, /This Hatamoto does not share the site time zone yet, so days are in UTC\./);
  assert.doesNotMatch(t, /Days follow/);

  // a refusal shows its message
  ctx = await boot("owner", () => reply(400, { ok: false, error: "the range is longer than 366 days" }));
  await ctx.get("ReportsTab.open()");
  assert.equal(ctx.notice().textContent, "the range is longer than 366 days");
  assert.ok(ctx.notice().classes.has("error"));

  console.log("reports_ui_test ok");
})().catch((e) => { console.error(e); process.exit(1); });
