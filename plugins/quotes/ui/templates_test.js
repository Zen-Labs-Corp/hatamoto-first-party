// Tests for the pure helpers of templates.js. No dependencies: node templates_test.js
"use strict";
const assert = require("assert");
const { TEMPLATES, templateFromPackage, templateToForm, templateBody, priceCell } = require("./templates.js");

// A package becomes one per-unit line with its price and minimum units.
const fromPkg = templateFromPackage({ id: "e1", name: "Feast", price_per_unit_minor: 6800, min_units: 80 });
assert.strictEqual(fromPkg.package_entry_id, "e1");
assert.deepStrictEqual(fromPkg.lines, [{ position: 0, kind: "per_unit", label: "Feast", unit_price_minor: 6800, min_units: 80, optional: false }]);

// Round trip: stored -> typed -> body gives the same numbers back.
const stored = {
  id: 4, name: "Day hire", package_entry_id: null, min_total_minor: 1200000, notes: "n",
  min_by_day_group: { sat: { min_units: 80, min_total_minor: 1500000 } },
  lines: [
    { position: 0, kind: "date_price", label: "Hire", unit_price_minor: 0, min_units: 0, optional: false },
    { position: 1, kind: "per_unit", label: "Feast", unit_price_minor: 6800, min_units: 80, optional: false },
    { position: 2, kind: "fixed", label: "Ceremony", unit_price_minor: 85050, min_units: 0, optional: true },
  ],
};
const form = templateToForm(stored, "GBP");
assert.strictEqual(form.minSpend, "12000.00");
assert.strictEqual(form.lines[2].price, "850.50");
const out = templateBody(form, "GBP");
assert.deepStrictEqual(out.body, stored);

// Problems are named; money is never read as a float.
const bad = (patch) => templateBody({ ...form, ...patch }, "GBP").error;
assert.strictEqual(bad({ name: "  " }), TEMPLATES.needName);
assert.strictEqual(bad({ lines: [] }), TEMPLATES.needLines);
assert.strictEqual(bad({ minSpend: "1.234" }), TEMPLATES.badMin);
assert.strictEqual(bad({ lines: [{ ...form.lines[2], price: "x" }] }), TEMPLATES.badLine(1));
assert.strictEqual(bad({ lines: [{ ...form.lines[1], minUnits: "1.5" }] }), TEMPLATES.badUnits(1));
assert.strictEqual(bad({ groups: { sat: { units: "a", spend: "" } } }), TEMPLATES.badGroup("sat"));

// A date_price line shows "from prices", others their price.
assert.strictEqual(priceCell(stored.lines[0], "GBP"), "from prices");
assert.strictEqual(priceCell(stored.lines[1], "GBP"), "£68.00");
console.log("templates_test ok");
