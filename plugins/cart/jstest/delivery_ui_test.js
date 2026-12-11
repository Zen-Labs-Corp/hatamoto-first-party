// Run with: node jstest/delivery_ui_test.js
// Runs ui/delivery.js against a minimal DOM stub; no dependencies.
"use strict";
const assert = require("node:assert/strict");
const { load, reply, textOf, find, buttons } = require("./dom.js");

const same = (got, want) => assert.equal(JSON.stringify(got), JSON.stringify(want));

const ZONE = { id: 4, name: "UK", countries: ["GB"], rates: [{ key: "std", name: "Tracked 48", amount: 395, free_over: 5000, days_min: 2, days_max: 3 }], regions: [], position: 2, active: true };
const PICKUP = (id) => ({ id, name: `Shop ${id}`, address: "1 High Street", hours: "Mon-Fri 9-5", instructions: "", ready_text: "Ready in 1 hour", active: true });

async function boot(role, { zones = [ZONE], pickups = [PICKUP(1)], post } = {}) {
  const posts = [];
  const respond = (method, p, body) => {
    if (method === "POST") { posts.push({ p, body }); return post ? post(p, body) : reply(200, { ok: true, id: 1 }); }
    if (p === "/admin/zones") return reply(200, { ok: true, zones });
    if (p === "/admin/pickups") return reply(200, { ok: true, pickups });
    return reply(404, { error: "not found" });
  };
  const ctx = await load({ files: ["common.js", "delivery.js", "app.js"], status: { role }, respond });
  ctx.posts = posts;
  const before = ctx.routes.length;
  await ctx.get("DeliveryTab.open()");
  ctx.calls = ctx.routes.slice(before);
  return ctx;
}

const panel = (ctx) => ctx.els["#panel-delivery"];
const inputs = (n) => find(n, (x) => x.tag === "input");

(async () => {
  // an editor sees the note and nothing is fetched
  let ctx = await boot("editor");
  assert.equal(textOf(panel(ctx)), "Only the shop owner can change delivery.");
  assert.equal(ctx.calls.length, 0);

  // the owner sees zones with countries and rate counts, and the pickup places
  ctx = await boot("owner");
  let t = textOf(panel(ctx));
  assert.match(t, /UK GB \u00b7 1 rate \u00b7 0 region rules/);
  assert.match(t, /Shop 1 1 High Street/);

  // a new zone: prices parse to minor units, countries and region codes are upper-cased
  await buttons(panel(ctx), "Add zone")[0].handlers.click();
  const [name, countries] = inputs(panel(ctx));
  name.value = "Europe";
  countries.value = "ie, fr de";
  const money = find(panel(ctx), (n) => n.className === "money");
  money[0].value = "4,95";
  money[1].value = "50";
  await buttons(panel(ctx), "Add region rule")[0].handlers.click();
  const code = find(panel(ctx), (n) => n.className === "code")[0];
  code.value = " fr-75 ";
  // every control in the rate and region rows is named by its row
  const rows = find(panel(ctx), (n) => n.className === "edit");
  assert.equal(rows.length, 2);
  const named = rows.flatMap((tbl) => find(tbl, (n) => ["input", "select"].includes(n.tag) || (n.tag === "button" && n.textContent === "Remove")));
  assert.equal(named.length, 8 + 1 + 3 + 1);
  for (const n of named) assert.ok(n.attrs && n.attrs["aria-label"], `${n.tag} ${n.className} has no aria-label`);
  same(named.map((n) => n.attrs["aria-label"]), [
    "Rate 1 name", "Rate 1 price by", "Rate 1 price", "Rate 1 free over", "Rate 1 minimum order", "Rate 1 local delivery postcodes",
    "Rate 1 days from", "Rate 1 days to", "Remove rate 1",
    "Region rule 1 type", "Region rule 1 code", "Region rule 1 mode", "Remove region rule 1",
  ]);
  await buttons(panel(ctx), "Save")[0].handlers.click();
  assert.equal(ctx.posts.length, 1);
  assert.equal(ctx.posts[0].p, "/admin/zones");
  same(ctx.posts[0].body, {
    name: "Europe", countries: ["IE", "FR", "DE"],
    rates: [{ key: "", name: "Standard", amount: 495, free_over: 5000, days_min: 2, days_max: 4 }],
    regions: [{ kind: "subdivision", code: "FR-75", mode: "include" }], position: 1, active: true,
  });

  // price by weight: bands post as integers, the last "to" is sent as 0; postcodes split and trimmed; minimum order in minor units
  ctx = await boot("owner");
  await buttons(panel(ctx), "Add zone")[0].handlers.click();
  inputs(panel(ctx))[0].value = "Local";
  inputs(panel(ctx))[1].value = "GB";
  const kindOf = (c) => find(panel(c), (n) => n.tag === "select" && n.attrs["aria-label"] === "Rate 1 price by")[0];
  const byLabel = (c, label) => find(panel(c), (n) => n.attrs && n.attrs["aria-label"] === label)[0];
  kindOf(ctx).value = "weight";
  await kindOf(ctx).handlers.change();
  assert.equal(byLabel(ctx, "Rate 1 price"), undefined);
  assert.match(textOf(panel(ctx)), /by band/);
  await buttons(panel(ctx), "Add band")[0].handlers.click();
  byLabel(ctx, "Rate 1 band 1 to").value = "500";
  byLabel(ctx, "Rate 1 band 1 price").value = "3,50";
  byLabel(ctx, "Rate 1 band 2 from").value = "500";
  byLabel(ctx, "Rate 1 band 2 price").value = "6";
  byLabel(ctx, "Rate 1 minimum order").value = "20";
  byLabel(ctx, "Rate 1 local delivery postcodes").value = " ls1 , LS2,, ";
  await buttons(panel(ctx), "Save")[0].handlers.click();
  same(ctx.posts[0].body.rates, [{
    key: "", name: "Standard", amount: 0, free_over: 0, days_min: 2, days_max: 4, kind: "weight",
    bands: [{ from: 0, to: 500, price: 350 }, { from: 500, to: 0, price: 600 }], postcodes: ["ls1", "LS2"], min_order: 2000,
  }]);

  // Add band is disabled at 8 bands; value bands are money
  const eight = Array.from({ length: 8 }, (_, i) => ({ from: i * 1000, to: i === 7 ? 0 : (i + 1) * 1000, price: 100 + i }));
  ctx = await boot("owner", { zones: [{ ...ZONE, rates: [{ ...ZONE.rates[0], kind: "value", bands: eight }] }] });
  await buttons(panel(ctx), "Edit")[0].handlers.click();
  assert.equal(buttons(panel(ctx), "Add band")[0].disabled, true);
  assert.equal(byLabel(ctx, "Rate 1 band 2 from").value, "10.00");
  assert.equal(byLabel(ctx, "Rate 1 band 8 to").value, "");
  assert.equal(byLabel(ctx, "Rate 1 band 8 to").disabled, true); // the last band has no upper limit
  assert.equal(byLabel(ctx, "Rate 1 band 7 to").disabled, false);
  await buttons(panel(ctx), "Save")[0].handlers.click();
  same(ctx.posts[0].body.rates[0].bands[7], { from: 7000, to: 0, price: 107 });
  assert.equal(ctx.posts[0].body.rates[0].kind, "value");

  // a band limit that is not a number is stopped before any call
  ctx = await boot("owner", { zones: [{ ...ZONE, rates: [{ ...ZONE.rates[0], kind: "weight", bands: [{ from: 0, to: 0, price: 100 }] }] }] });
  await buttons(panel(ctx), "Edit")[0].handlers.click();
  byLabel(ctx, "Rate 1 band 1 to").value = "2kg";
  await buttons(panel(ctx), "Save")[0].handlers.click();
  assert.equal(ctx.posts.length, 0);
  assert.match(textOf(panel(ctx)), /Enter band limits and prices/);

  // a rate with a kind, postcodes and a minimum keeps them when edited
  ctx = await boot("owner", { zones: [{ ...ZONE, rates: [{ ...ZONE.rates[0], postcodes: ["LS1"], min_order: 1500 }] }] });
  await buttons(panel(ctx), "Edit")[0].handlers.click();
  assert.equal(byLabel(ctx, "Rate 1 local delivery postcodes").value, "LS1");
  assert.equal(byLabel(ctx, "Rate 1 minimum order").value, "15.00");
  await buttons(panel(ctx), "Save")[0].handlers.click();
  same(ctx.posts[0].body.rates[0], { key: "std", name: "Tracked 48", amount: 395, free_over: 5000, days_min: 2, days_max: 3, postcodes: ["LS1"], min_order: 1500 });

  // editing keeps id, key and position; delete needs two clicks
  ctx = await boot("owner");
  await buttons(panel(ctx), "Edit")[0].handlers.click();
  await buttons(panel(ctx), "Save")[0].handlers.click();
  same(ctx.posts[0].body, { name: "UK", countries: ["GB"], rates: [{ key: "std", name: "Tracked 48", amount: 395, free_over: 5000, days_min: 2, days_max: 3 }], regions: [], position: 2, active: true, id: 4 });
  ctx = await boot("owner");
  await buttons(panel(ctx), "Edit")[0].handlers.click();
  const del = buttons(panel(ctx), "Delete zone")[0];
  await del.handlers.click();
  assert.equal(ctx.posts.length, 0);
  ctx.tick(1000);
  await del.handlers.click();
  same(ctx.posts[0], { p: "/admin/zones", body: { id: 4, delete: true } });

  // Add region rule is disabled at 50 rules
  const fifty = Array.from({ length: 50 }, (_, i) => ({ kind: "postcode", code: `AB${i}`, mode: "exclude" }));
  ctx = await boot("owner", { zones: [{ ...ZONE, regions: fifty }] });
  await buttons(panel(ctx), "Edit")[0].handlers.click();
  assert.equal(buttons(panel(ctx), "Add region rule")[0].disabled, true);
  assert.equal(find(panel(ctx), (n) => n.className === "code").length, 50);
  await buttons(panel(ctx), "Save")[0].handlers.click();
  same(ctx.posts[0].body.regions[49], { kind: "postcode", code: "AB49", mode: "exclude" });

  // Add rate is disabled at 5 rates; Add zone at 10 zones
  const five = Array.from({ length: 5 }, (_, i) => ({ key: `r${i}`, name: `R${i}`, amount: 100, free_over: 0, days_min: 0, days_max: 1 }));
  ctx = await boot("owner", { zones: [{ ...ZONE, rates: five }] });
  await buttons(panel(ctx), "Edit")[0].handlers.click();
  assert.equal(buttons(panel(ctx), "Add rate")[0].disabled, true);
  ctx = await boot("owner", { zones: Array.from({ length: 10 }, (_, i) => ({ ...ZONE, id: i + 1 })) });
  assert.equal(buttons(panel(ctx), "Add zone")[0].disabled, true);

  // every server error line is shown
  ctx = await boot("owner", { post: () => reply(400, { ok: false, error: "one", errors: ["A zone needs 1 to 50 countries.", "Rate 1: the price is out of range."] }) });
  await buttons(panel(ctx), "Add zone")[0].handlers.click();
  await buttons(panel(ctx), "Save")[0].handlers.click();
  t = textOf(panel(ctx));
  assert.match(t, /A zone needs 1 to 50 countries\./);
  assert.match(t, /Rate 1: the price is out of range\./);

  // a price that is not an amount is stopped before any call
  ctx = await boot("owner");
  await buttons(panel(ctx), "Add zone")[0].handlers.click();
  find(panel(ctx), (n) => n.className === "money")[0].value = "abc";
  await buttons(panel(ctx), "Save")[0].handlers.click();
  assert.equal(ctx.posts.length, 0);
  assert.match(textOf(panel(ctx)), /Enter prices like 4\.95/);

  // pickup places: Add is disabled at 3; a new place sends no position
  ctx = await boot("owner", { pickups: [PICKUP(1), PICKUP(2), PICKUP(3)] });
  assert.equal(buttons(panel(ctx), "Add pickup place")[0].disabled, true);
  ctx = await boot("owner");
  await buttons(panel(ctx), "Add pickup place")[0].handlers.click();
  const [pname, address, hours, instructions, ready] = inputs(panel(ctx));
  pname.value = "Warehouse"; address.value = "2 Mill Lane"; hours.value = "Sat 10-2"; instructions.value = "Ring the bell"; ready.value = "Ready next day";
  await buttons(panel(ctx), "Save")[0].handlers.click();
  same(ctx.posts, [{ p: "/admin/pickups", body: { name: "Warehouse", address: "2 Mill Lane", hours: "Sat 10-2", instructions: "Ring the bell", ready_text: "Ready next day", active: true } }]);

  console.log("delivery_ui_test: ok");
})().catch((e) => { console.error(e); process.exit(1); });
