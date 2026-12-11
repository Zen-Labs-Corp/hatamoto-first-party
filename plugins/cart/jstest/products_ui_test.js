// Run with: node jstest/products_ui_test.js
// Runs ui/products.js against a minimal DOM stub; no dependencies.
"use strict";
const assert = require("node:assert/strict");
const { load, reply, textOf, find, buttons } = require("./dom.js");

const same = (got, want) => assert.equal(JSON.stringify(got), JSON.stringify(want));

const LIST = [
  { id: "jumper", name: "Fisherman jumper", status: "published", variants: 2, table: true, options: ["Colour", "Size"] },
  { id: "mug", name: "Enamel mug", status: "draft", variants: 0, table: false, options: [] },
];

const variant = (key, o1, o2, extra = {}) => ({
  key, label: `${o1} / ${o2}`, option1: o1, option2: o2, option3: "", price: null, compare_at: null, sku: "", barcode: "", weight_g: null,
  image_id: "", tax_class: "", oversell: "deny", oversell_text: "", position: 1, archived: false, on_hand: 3, reserved: 0, tracked: true, ...extra,
});

const DETAIL = {
  ok: true,
  product: { id: "jumper", name: "Fisherman jumper", status: "published", price: 4000, option_label: "" },
  options: [{ name: "Colour", values: ["Ink", "Moss"] }, { name: "Size", values: ["S"] }],
  variants: [
    variant("ink-s", "Ink", "S", { price: 4200, compare_at: 5000, sku: "J-INK-S", reserved: 1 }),
    variant("moss-s", "Moss", "S", { oversell: "continue", tracked: false, on_hand: null }),
    variant("old", "Old", "S", { archived: true }),
  ],
  moves: {}, cap: 250, oversell_default: "deny",
};

async function boot(role) {
  const respond = (method, p) => {
    if (method === "GET" && p === "/admin/products") return reply(200, { ok: true, products: LIST });
    if (method === "GET" && p === "/admin/products/jumper") return reply(200, DETAIL);
    return reply(404, { error: "not found" });
  };
  const ctx = await load({ files: ["common.js", "products.js", "app.js"], status: { role }, respond });
  await ctx.get("ProductsTab.open()");
  return ctx;
}

const panel = (ctx) => ctx.els["#panel-products"];
const rowOf = (ctx, text) => find(panel(ctx), (n) => n.tag === "tr").find((r) => textOf(r).includes(text));

(async () => {
  for (const role of ["owner", "editor"]) {
    const ctx = await boot(role);
    // the tab sits after Stock
    same(ctx.get("TABS"), ["orders", "stock", "products", "delivery"]);

    // list: one row per product, every cell labelled for the stacked layout
    const t = textOf(panel(ctx));
    assert.match(t, /Fisherman jumper/);
    assert.match(textOf(rowOf(ctx, "Fisherman jumper")), /Colour, Size/);
    same(find(rowOf(ctx, "Enamel mug"), (n) => n.tag === "td").map((td) => td.attrs["data-label"]), ["Product", "Status", "Variants", "Options", ""]);
    assert.equal(buttons(rowOf(ctx, "Enamel mug"), "Open")[0].attrs["aria-label"], "Open Enamel mug");

    // open: header, options, count, one row per live variant with data-label on every cell
    await buttons(rowOf(ctx, "Fisherman jumper"), "Open")[0].handlers.click();
    const d = textOf(panel(ctx));
    assert.match(d, /Products: Fisherman jumper \u00b7 entry published/);
    assert.match(d, /Option 1 Colour: Ink, Moss/);
    assert.match(d, /Option 2 Size: S/);
    assert.match(d, /2 variants \u00b7 cap 250/);
    const rows = find(panel(ctx), (n) => n.tag === "tbody").pop().children;
    assert.equal(rows.length, 2);
    for (const r of rows) {
      same(find(r, (n) => n.tag === "td").map((td) => td.attrs["data-label"]), ["Variant", "Price", "Was", "SKU", "Stock", "At zero"]);
    }
    const ink = textOf(rows[0]);
    assert.match(ink, /Ink \/ S/);
    assert.match(ink, /4,?200|42\.00/); // own price
    assert.match(ink, /J-INK-S/);
    assert.match(ink, /3 \(1 held\)/);
    assert.match(ink, /Stop selling/);
    const moss = textOf(rows[1]);
    assert.match(moss, /40\.00/); // inherits the product price
    assert.match(moss, /not tracked/);
    assert.match(moss, /Keep selling/);

    // nothing owner-only yet, and archived rows stay behind the toggle
    assert.equal(find(panel(ctx), (n) => n.tag === "input").length, 0);
    assert.doesNotMatch(d, /Old/);
    await buttons(panel(ctx), /Show archived/)[0].handlers.click();
    assert.match(textOf(panel(ctx)), /Old \/ S \(archived\)/);
    await buttons(panel(ctx), "Hide archived")[0].handlers.click();
    assert.doesNotMatch(textOf(panel(ctx)), /Old/);
  }

  // an empty shop says so
  const ctx = await load({ files: ["common.js", "products.js", "app.js"], respond: (m, p) => (p === "/admin/products" ? reply(200, { ok: true, products: [] }) : reply(404, {})) });
  await ctx.get("ProductsTab.open()");
  assert.match(textOf(panel(ctx)), /No products yet/);

  console.log("products_ui_test: ok");
})().catch((e) => { console.error(e); process.exit(1); });
