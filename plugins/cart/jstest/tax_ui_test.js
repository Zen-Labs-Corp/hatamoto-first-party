// Run with: node jstest/tax_ui_test.js
// Runs ui/tax.js against a minimal DOM stub; no dependencies.
"use strict";
const assert = require("node:assert/strict");
const { load, reply, textOf, find, buttons } = require("./dom.js");

const same = (got, want) => assert.equal(JSON.stringify(got), JSON.stringify(want));

const PLACES = [
  { country: "ES", region: "", standard: 2100, reduced: 1000, zero: 0, shipping_taxed: true },
  { country: "ES", region: "CN", standard: 700, reduced: 300, zero: 0, shipping_taxed: false },
];

async function boot(role, { data = {}, post } = {}) {
  const posts = [];
  const respond = (method, p, body) => {
    if (method === "POST") { posts.push({ p, body }); return post ? post(p, body) : reply(200, { ok: true }); }
    if (p === "/admin/tax") return reply(200, { ok: true, mode: "table", tax_id_collection: true, prices_include_tax: true, virtual: false, places: PLACES, ...data });
    return reply(404, { error: "not found" });
  };
  const ctx = await load({ files: ["common.js", "tax.js", "app.js"], status: { role }, respond });
  ctx.posts = posts;
  const before = ctx.routes.length;
  await ctx.get("TaxTab.open()");
  ctx.calls = ctx.routes.slice(before);
  return ctx;
}

const panel = (ctx) => ctx.els["#panel-tax"];
const byLabel = (ctx, label) => find(panel(ctx), (n) => n.attrs && n.attrs["aria-label"] === label)[0];

(async () => {
  // an editor: the tab is hidden, the panel says so and no owner route is called
  let ctx = await boot("editor");
  assert.equal(ctx.els["#tab-tax"].hidden, true);
  assert.equal(textOf(panel(ctx)), "Only the shop owner can see tax.");
  assert.equal(ctx.calls.length, 0);

  // the owner sees the tab, the settings read-only and one row per place
  ctx = await boot("owner");
  assert.equal(ctx.els["#tab-tax"].hidden, false);
  let t = textOf(panel(ctx));
  assert.match(t, /Tax mode: Tax table/);
  assert.match(t, /VAT number field at payment: on/);
  assert.match(t, /Change these in Settings\./);
  assert.equal(find(panel(ctx), (n) => n.tag === "input" && n.attrs && /^Place/.test(n.attrs["aria-label"])).length, 2 * 5);
  assert.equal(byLabel(ctx, "Place 1 standard rate").value, "21");
  assert.match(textOf(panel(ctx)), /A state row is used only when the delivery zone asks for the state\./);
  assert.equal(byLabel(ctx, "Place 2 region").value, "CN");
  assert.equal(byLabel(ctx, "Place 2 shipping taxed").checked, false);
  assert.ok(!/Copied from your one tax rate/.test(t));

  // every control of every row is named
  const controls = find(panel(ctx), (n) => ["input", "select"].includes(n.tag) || (n.tag === "button" && n.textContent === "Remove"));
  assert.equal(controls.length, 2 * 6);
  for (const n of controls) assert.ok(n.attrs && n.attrs["aria-label"], `${n.tag} has no aria-label`);

  // percent turns into basis points; the zero class is sent as 0; country and region are upper-cased
  byLabel(ctx, "Place 1 standard rate").value = "20";
  byLabel(ctx, "Place 1 reduced rate").value = "5,5";
  byLabel(ctx, "Place 2 country").value = "es";
  byLabel(ctx, "Place 2 region").value = " cn ";
  await buttons(panel(ctx), "Save")[0].handlers.click();
  assert.equal(ctx.posts.length, 1);
  same(ctx.posts[0], {
    p: "/admin/tax", body: {
      places: [
        { country: "ES", region: "", standard: 2000, reduced: 550, zero: 0, shipping_taxed: true },
        { country: "ES", region: "CN", standard: 700, reduced: 300, zero: 0, shipping_taxed: false },
      ],
    },
  });
  assert.equal(ctx.notice().textContent, "Tax saved.");

  // a new place and a removed one
  ctx = await boot("owner");
  await buttons(panel(ctx), "Add place")[0].handlers.click();
  byLabel(ctx, "Place 3 country").value = "fr";
  byLabel(ctx, "Place 3 standard rate").value = "20";
  await buttons(panel(ctx), "Remove")[0].handlers.click();
  await buttons(panel(ctx), "Save")[0].handlers.click();
  same(ctx.posts[0].body.places.map((x) => [x.country, x.region, x.standard]), [["ES", "CN", 700], ["FR", "", 2000]]);

  // a rate that is not a percentage is stopped before any call
  ctx = await boot("owner");
  byLabel(ctx, "Place 1 standard rate").value = "abc";
  await buttons(panel(ctx), "Save")[0].handlers.click();
  assert.equal(ctx.posts.length, 0);
  assert.match(textOf(panel(ctx)), /Enter rates like 20 or 5\.5/);
  byLabel(ctx, "Place 1 standard rate").value = "101";
  await buttons(panel(ctx), "Save")[0].handlers.click();
  assert.equal(ctx.posts.length, 0);

  // the copied rate of the one-rate setting is explained
  ctx = await boot("owner", { data: { virtual: true, places: [PLACES[0]] } });
  assert.match(textOf(panel(ctx)), /Copied from your one tax rate; save to keep it\./);

  // every server error line is shown
  ctx = await boot("owner", { post: () => reply(400, { ok: false, error: "one", errors: ["Place 1: ES is listed twice.", "At most 100 places"] }) });
  await buttons(panel(ctx), "Save")[0].handlers.click();
  t = textOf(panel(ctx));
  assert.match(t, /Place 1: ES is listed twice\./);
  assert.match(t, /At most 100 places/);

  // Add place is disabled at 100 places
  const many = Array.from({ length: 100 }, (_, i) => ({ country: "AA", region: String(i), standard: 100, reduced: 0, zero: 0, shipping_taxed: true }));
  ctx = await boot("owner", { data: { places: many } });
  assert.equal(buttons(panel(ctx), "Add place")[0].disabled, true);

  // other modes say the table is not in use
  ctx = await boot("owner", { data: { mode: "flat", tax_id_collection: false, places: [] } });
  t = textOf(panel(ctx));
  assert.match(t, /Tax mode: One rate/);
  assert.match(t, /VAT number field at payment: off/);
  assert.match(t, /used only when the tax mode is Tax table/);

  console.log("tax_ui_test: ok");
})().catch((e) => { console.error(e); process.exit(1); });
