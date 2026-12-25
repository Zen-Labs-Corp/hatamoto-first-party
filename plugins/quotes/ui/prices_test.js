// Tests for the pure helpers of prices.js. No dependencies: node prices_test.js
"use strict";
const assert = require("assert");
const { cellKey, bodyToGrid, gridToBody, hireLineDraft } = require("./prices.js");

const view = {
  year: 2030, currency: "GBP",
  groups: [{ key: "mon-tue-wed", label: "Mon-Wed" }, { key: "sat", label: "Sat" }],
  resources: [{ slug: "hall", name: "Hall" }, { slug: "lawn", name: "Lawn" }],
  seasons: [{ id: 11, name: "Year", from: "2030-01-01", to: "2030-12-31" }, { id: 12, name: "Peak", from: "2030-07-01", to: "2030-07-31" }],
  prices: [
    { resource: "hall", season_id: 11, day_group: "sat", amount_minor: 250000 },
    { resource: "hall", season_id: 12, day_group: "sat", amount_minor: 300050 },
    { resource: "lawn", season_id: 99, day_group: "sat", amount_minor: 1 },
  ],
  specials: [
    { date: "2030-12-25", resource: "", day_group: "", amount_minor: null, closed: true, label: "Holiday" },
    { date: "2030-02-14", resource: "hall", day_group: "sat", amount_minor: null, closed: false, label: "" },
    { date: "2030-03-01", resource: "lawn", day_group: "", amount_minor: 99900, closed: false, label: "Fair" },
  ],
};

const grid = bodyToGrid(view);
assert.strictEqual(grid.cells[cellKey("hall", 0, "sat")], "2500.00");
assert.strictEqual(grid.cells[cellKey("hall", 1, "sat")], "3000.50");
assert.strictEqual(Object.keys(grid.cells).length, 2, "a price of an unknown season is dropped");
assert.deepStrictEqual(grid.specials.map((s) => s.kind), ["closed", "group", "amount"]);
assert.strictEqual(grid.specials[2].amount, "999.00");

// Round trip: what the server sent comes back in minor units, ids kept.
const { body, error } = gridToBody(grid);
assert.strictEqual(error, undefined);
assert.deepStrictEqual(body.seasons[0], { id: 11, name: "Year", from: "2030-01-01", to: "2030-12-31" });
assert.deepStrictEqual(body.prices, [
  { resource: "hall", season_index: 0, day_group: "sat", amount_minor: 250000 },
  { resource: "hall", season_index: 1, day_group: "sat", amount_minor: 300050 },
]);
assert.deepStrictEqual(body.specials[0], { date: "2030-12-25", resource: "", label: "Holiday", closed: true });
assert.deepStrictEqual(body.specials[1], { date: "2030-02-14", resource: "hall", label: "", day_group: "sat" });
assert.strictEqual(body.specials[2].amount_minor, 99900);

// Typed input: empty is left out, bad text is an error naming the cell.
const typed = bodyToGrid(view);
typed.cells[cellKey("lawn", 0, "mon-tue-wed")] = "1,200.5";
typed.cells[cellKey("hall", 0, "sat")] = "";
const t = gridToBody(typed);
assert.deepStrictEqual(t.body.prices.map((p) => [p.resource, p.season_index, p.amount_minor]), [["hall", 1, 300050], ["lawn", 0, 120050]]);
typed.cells[cellKey("lawn", 0, "mon-tue-wed")] = "12.345";
assert.match(gridToBody(typed).error, /Lawn, Year, Mon-Wed/);
typed.cells[cellKey("lawn", 0, "mon-tue-wed")] = "-1";
assert.match(gridToBody(typed).error, /Check the price/);

// Seasons and specials are checked.
const bad = bodyToGrid(view);
bad.seasons[1].to = "2030-06-30";
assert.match(gridToBody(bad).error, /season 2/);
const bad2 = bodyToGrid(view);
bad2.specials[0].date = "2031-12-25";
assert.match(gridToBody(bad2).error, /special date 1/);
const bad3 = bodyToGrid(view);
bad3.specials[1].group = "";
assert.match(gridToBody(bad3).error, /special date 2/);
const bad4 = bodyToGrid(view);
bad4.specials[2].amount = "x";
assert.match(gridToBody(bad4).error, /special date 3/);
const fresh = bodyToGrid(view);
fresh.seasons.push({ id: 0, name: " New ", from: "2030-09-01", to: "2030-09-30" });
assert.deepStrictEqual(gridToBody(fresh).body.seasons[2], { name: "New", from: "2030-09-01", to: "2030-09-30" });

// The hire line is the server's line, only written as typed text.
assert.deepStrictEqual(
  hireLineDraft({ description: "Hire Hall Sat 5 Jan 2030", qty_h: 100, unit: "", unit_price_minor: 250000 }, "GBP"),
  { description: "Hire Hall Sat 5 Jan 2030", qty: "1", unit: "", price: "2500.00", optional: false, ticked: false });
assert.strictEqual(hireLineDraft({ description: "x", qty_h: 150, unit_price_minor: 5 }, "GBP").qty, "1.5");
assert.strictEqual(hireLineDraft({ description: "x", qty_h: 100, unit_price_minor: 500 }, "JPY").price, "500");
console.log("prices_test ok");
