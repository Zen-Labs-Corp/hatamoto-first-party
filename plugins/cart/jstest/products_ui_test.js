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
  product: { id: "jumper", name: "Fisherman jumper", status: "published", price: 4000, weight_g: 640, option_label: "" },
  options: [{ name: "Colour", values: ["Ink", "Moss"] }, { name: "Size", values: ["S"] }],
  variants: [
    variant("ink-s", "Ink", "S", { price: 4200, compare_at: 5000, sku: "J-INK-S", reserved: 1 }),
    variant("moss-s", "Moss", "S", { oversell: "continue", tracked: false, on_hand: null }),
    variant("old", "Old", "S", { archived: true }),
  ],
  moves: {}, cap: 250, oversell_default: "deny",
};

async function boot(role, { detail = DETAIL, post, openAdmin } = {}) {
  const posts = [];
  const respond = (method, p, body) => {
    if (method === "POST") { posts.push({ p, body }); return post ? post(p, body) : reply(200, { ok: true }); }
    if (p === "/admin/products") return reply(200, { ok: true, products: LIST });
    if (p === "/admin/products/jumper") return reply(200, detail);
    return reply(404, { error: "not found" });
  };
  const ctx = await load({ files: ["common.js", "products.js", "app.js"], status: { role }, respond });
  if (openAdmin) ctx.get("hatamoto").openAdmin = openAdmin;
  ctx.posts = posts;
  await ctx.get("ProductsTab.open()");
  return ctx;
}

const OWNER_HEADS = ["Select", "Variant", "Price", "Was", "SKU", "Tax class", "Stock", "At zero", "Actions"];
const EDITOR_HEADS = ["Variant", "Price", "Was", "SKU", "Stock", "At zero", "Actions"];

const panel = (ctx) => ctx.els["#panel-products"];
const rowOf = (ctx, text) => find(panel(ctx), (n) => n.tag === "tr").find((r) => textOf(r).includes(text));

async function editing() {
  const aria = (n) => n.attrs && n.attrs["aria-label"];

  // every input, select and checkbox of the grid names its product and variant
  let ctx = await boot("owner");
  await ctx.get("ProductsTab.openProduct('jumper')");
  const grid = find(panel(ctx), (n) => n.tag === "tbody").pop();
  const controls = find(grid, (n) => ["input", "select"].includes(n.tag) || (n.tag === "button" && aria(n)));
  assert.ok(controls.length >= 14, `controls = ${controls.length}`);
  for (const c of controls) {
    assert.ok(aria(c), `unnamed ${c.tag}`);
    assert.match(aria(c), /Fisherman jumper, (Ink|Moss) \/ S$/, aria(c));
  }
  const names = controls.map(aria);
  for (const want of ["Price: Fisherman jumper, Ink / S", "Was price: Fisherman jumper, Ink / S", "SKU: Fisherman jumper, Ink / S", "On hand: Fisherman jumper, Ink / S",
    "At zero stock: Fisherman jumper, Ink / S", "Back-order note: Fisherman jumper, Ink / S", "Tax class: Fisherman jumper, Ink / S", "Select: Fisherman jumper, Ink / S", "History: Fisherman jumper, Ink / S",
    "Archive: Fisherman jumper, Ink / S", "Track Fisherman jumper, Moss / S"]) assert.ok(names.includes(want), want);
  // the option editor and bulk inputs name the product too
  for (const n of find(panel(ctx), (x) => x.tag === "input" && !grid.children.some((r) => find(r, (y) => y === x).length))) assert.match(aria(n), /Fisherman jumper$/, aria(n));

  // save posts only what changed: a price, a cleared was price, a rule and the note
  const row = (key) => find(grid, (n) => n.tag === "tr").find((r) => textOf(r).includes(key));
  const inp = (r, label) => find(r, (n) => aria(n) && aria(n).startsWith(label))[0];
  const ink = row("Ink / S");
  // the back-order note is a short box that still takes 80 characters, the Actions cell stays in the row
  // and the product facts sit above the grid
  const note = inp(ink, "Back-order note:");
  assert.equal(note.size, 18);
  assert.equal(note.title, note.value);
  assert.ok(find(ink, (n) => n.tag === "button" && aria(n) === "History: Fisherman jumper, Ink / S").length);
  assert.ok(find(ink, (n) => n.tag === "button" && aria(n) === "Archive: Fisherman jumper, Ink / S").length);
  assert.equal(note.maxLength, 80);
  assert.equal(note.className, "note");
  assert.match(require("node:fs").readFileSync(require("node:path").join(__dirname, "../ui/app.css"), "utf8"), /\.edit input\.note \{ width: 14em; max-width: 100%; \}/);
  assert.ok(textOf(panel(ctx)).includes("Kind Physical \u00b7 Tax class Standard \u00b7 Weight 640 g"), textOf(panel(ctx)));
  inp(ink, "Price:").value = "45.5";
  inp(ink, "Was price:").value = "";
  inp(ink, "At zero stock:").value = "continue";
  inp(ink, "Back-order note:").value = "Back in May";
  inp(ink, "Tax class:").value = "reduced";
  await buttons(panel(ctx), "Save changes")[0].handlers.click();
  same(ctx.posts, [{ p: "/admin/products/jumper/variants", body: { rows: [{ key: "ink-s", price: 4550, compare_at: null, tax_class: "reduced", oversell: "continue", oversell_text: "Back in May" }] } }]);
  assert.equal(ctx.notice().textContent, "Saved.");

  // a bad amount is refused before any call
  ctx = await boot("owner");
  await ctx.get("ProductsTab.openProduct('jumper')");
  inp(find(panel(ctx), (n) => n.tag === "tr").find((r) => textOf(r).includes("Ink / S")), "Price:").value = "abc";
  await buttons(panel(ctx), "Save changes")[0].handlers.click();
  assert.equal(ctx.posts.length, 0);
  assert.match(ctx.notice().textContent, /needs an amount/);

  // 30 changed rows save as 25 + 5
  const many = { ...DETAIL, variants: Array.from({ length: 30 }, (_, i) => variant(`k${i}`, `V${i}`, "S")) };
  ctx = await boot("owner", { detail: many });
  await ctx.get("ProductsTab.openProduct('jumper')");
  for (const r of find(panel(ctx), (n) => n.tag === "tr")) { const pi = inp(r, "Price:"); if (pi) pi.value = "10"; }
  await buttons(panel(ctx), "Save changes")[0].handlers.click();
  same(ctx.posts.map((x) => x.body.rows.length), [25, 5]);

  // bulk: select two rows, set a price, it lands in those rows only
  ctx = await boot("owner");
  await ctx.get("ProductsTab.openProduct('jumper')");
  const body = find(panel(ctx), (n) => n.tag === "tbody").pop();
  find(body, (n) => n.tag === "tr").forEach((r) => { const c = inp(r, "Select:"); if (c && textOf(r).includes("Moss")) c.checked = true; });
  find(panel(ctx), (n) => aria(n) === "Set price for selected rows: Fisherman jumper")[0].value = "9.99";
  await buttons(panel(ctx), "Apply to selected")[0].handlers.click();
  assert.equal(inp(row2(ctx, "Moss"), "Price:").value, "9.99");
  assert.equal(inp(row2(ctx, "Ink"), "Price:").value, "42.00");

  // the owner's option editor posts the options with the ones it read
  ctx = await boot("owner");
  await ctx.get("ProductsTab.openProduct('jumper')");
  let addIn = find(panel(ctx), (n) => aria(n) === "New value for Size: Fisherman jumper")[0];
  addIn.value = "M";
  await buttons(panel(ctx), "+ value").find((b) => aria(b).startsWith("Add value to Size"))?.handlers.click();
  await buttons(panel(ctx), "Save options")[0].handlers.click();
  same(ctx.posts, [{ p: "/admin/products/jumper", body: { options: [{ name: "Colour", values: ["Ink", "Moss"] }, { name: "Size", values: ["S", "M"] }], was: DETAIL.options } }]);
  // a third option is offered, a fourth is not
  assert.equal(buttons(panel(ctx), /\+ Add option/).length, 1);
  await buttons(panel(ctx), /\+ Add option/)[0].handlers.click();
  assert.equal(buttons(panel(ctx), /\+ Add option/).length, 0);

  // an editor saves stock only, through /admin/stock
  ctx = await boot("editor");
  await ctx.get("ProductsTab.openProduct('jumper')");
  inp(find(panel(ctx), (n) => n.tag === "tr").find((r) => textOf(r).includes("Ink / S")), "On hand:").value = "9";
  await buttons(panel(ctx), "Save changes")[0].handlers.click();
  same(ctx.posts, [{ p: "/admin/stock", body: { product_id: "jumper", variant_key: "ink-s", on_hand: 9, was: 3, track: true } }]);

  // archive needs two clicks and posts archive: true
  ctx = await boot("owner");
  await ctx.get("ProductsTab.openProduct('jumper')");
  const arch = buttons(panel(ctx), "Archive").find((b) => aria(b).includes("Ink / S"));
  await arch.handlers.click();
  assert.equal(ctx.posts.length, 0);
  ctx.tick(1000);
  await arch.handlers.click();
  same(ctx.posts, [{ p: "/admin/products/jumper/variants", body: { rows: [{ key: "ink-s", archive: true }] } }]);

  // Edit content: the host call when it exists, plain text when it does not
  const calls = [];
  ctx = await boot("owner", { openAdmin: async (a) => { calls.push(a); return { ok: true }; } });
  await ctx.get("ProductsTab.openProduct('jumper')");
  await buttons(panel(ctx), "Edit content")[0].handlers.click();
  same(calls, [{ screen: "entity.edit", id: "jumper" }]);
  ctx = await boot("owner", { openAdmin: async () => ({ ok: false }) });
  await ctx.get("ProductsTab.openProduct('jumper')");
  await buttons(panel(ctx), "Edit content")[0].handlers.click();
  assert.equal(ctx.notice().textContent, "Could not open the editor.");
  ctx = await boot("owner");
  await ctx.get("ProductsTab.openProduct('jumper')");
  assert.equal(buttons(panel(ctx), "Edit content").length, 0);
  assert.match(textOf(panel(ctx)), /Edit it in Content\./);

  // History opens the newest 20 moves, at most
  const moves = Array.from({ length: 25 }, (_, i) => ({ delta: i % 2 ? -1 : 5, reason: i % 2 ? "sale" : "count", ref: i % 2 ? "HL-1" : "", actor: i % 2 ? "system" : "u1", at: "2027-01-01T10:00:00Z" }));
  ctx = await boot("owner", { detail: { ...DETAIL, moves: { "ink-s": moves } } });
  await ctx.get("ProductsTab.openProduct('jumper')");
  await buttons(panel(ctx), "History").find((b) => aria(b).includes("Ink / S")).handlers.click();
  const items = find(panel(ctx), (n) => n.tag === "li");
  assert.equal(items.length, 20);
  assert.match(textOf(items[0]), /count \+5 staff/);
  assert.match(textOf(items[1]), /sale -1 HL-1 automatic/);
}

const row2 = (ctx, key) => find(panel(ctx), (n) => n.tag === "tr").find((r) => textOf(r).includes(key) && find(r, (n) => n.tag === "input").length);

(async () => {
  for (const role of ["owner", "editor"]) {
    const ctx = await boot(role);
    // the tab sits after Stock
    same(ctx.get("TABS"), ["orders", "customers", "stock", "products", "collections", "discounts", "delivery", "tax", "emails"]);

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
    if (role === "editor") {
      assert.match(d, /Option 1 Colour: Ink, Moss/);
      assert.match(d, /Option 2 Size: S/);
    } else {
      same(find(panel(ctx), (n) => n.tag === "input" && /^Option \d name/.test(n.attrs["aria-label"])).map((n) => n.value), ["Colour", "Size"]);
      assert.match(d, /Ink \u00d7 Moss \u00d7/);
    }
    assert.match(d, /2 variants \u00b7 cap 250/);
    const rows = find(panel(ctx), (n) => n.tag === "tbody").pop().children;
    assert.equal(rows.length, 2);
    for (const r of rows) {
      same(find(r, (n) => n.tag === "td").map((td) => td.attrs["data-label"]), role === "owner" ? OWNER_HEADS : EDITOR_HEADS);
    }
    const inks = find(rows[0], (n) => n.tag === "input" || n.tag === "select").map((n) => n.value);
    const moss = textOf(rows[1]);
    if (role === "owner") {
      // owner edits in place: own price, inherited price shown as a hint, codes, the at-zero rule
      assert.ok(inks.includes("42.00") && inks.includes("50.00") && inks.includes("J-INK-S") && inks.includes("deny"), inks.join("|"));
      const mossIn = find(rows[1], (n) => n.tag === "input" && n.attrs["aria-label"].startsWith("Price:"))[0];
      assert.equal(mossIn.value, "");
      assert.equal(mossIn.placeholder, "40.00");
      assert.equal(find(rows[1], (n) => n.tag === "select" && n.attrs["aria-label"].startsWith("At zero stock:"))[0].value, "continue");
      assert.equal(find(rows[1], (n) => n.tag === "select" && n.attrs["aria-label"].startsWith("Tax class:"))[0].value, "");
    } else {
      const ink = textOf(rows[0]);
      assert.match(ink, /42\.00/);
      assert.match(ink, /J-INK-S/);
      assert.match(moss, /40\.00/); // inherits the product price
      assert.match(moss, /Keep selling/);
      // an editor gets no price, code or at-zero input, no option editor, no archive
      assert.equal(find(panel(ctx), (n) => n.tag === "select").length, 0);
      assert.deepEqual(find(panel(ctx), (n) => n.tag === "input").map((n) => n.attrs["aria-label"].split(":")[0]).sort(), ["On hand", "Set stock for selected rows"]);
      assert.equal(buttons(panel(ctx), /Archive|Save options|\+ Add option/).length, 0);
    }
    assert.match(textOf(rows[0]), /\(1 held\)/);
    assert.match(moss, /not tracked/);

    // archived rows stay behind the toggle
    assert.doesNotMatch(d, /Old/);
    await buttons(panel(ctx), /Show archived/)[0].handlers.click();
    assert.match(textOf(panel(ctx)), /Old \/ S \(archived\)/);
    await buttons(panel(ctx), "Hide archived")[0].handlers.click();
    assert.doesNotMatch(textOf(panel(ctx)), /Old/);
  }

  await editing();

  // an entry with too many variants shows the notice in place of the grid and editor
  {
    const ctx = await boot("owner", { detail: { ...DETAIL, options: [], variants: [], entry_too_many: true } });
    await buttons(rowOf(ctx, "Fisherman jumper"), "Open")[0].handlers.click();
    const d = textOf(panel(ctx));
    assert.match(d, /more variants in its entry than the grid allows \(20 values per option\)\. Reduce them in the entry first\./);
    assert.equal(buttons(panel(ctx), /Save options|\+ Add option/).length, 0);
    assert.doesNotMatch(d, /0 variants/);
  }

  // a stored "standard" reads as the standard option: no phantom change, no "Per variant"
  {
    const std = { ...DETAIL, variants: [variant("ink-s", "Ink", "S", { tax_class: "standard", price: 4200 }), variant("moss-s", "Moss", "S")] };
    const ctx = await boot("owner", { detail: std });
    await ctx.get("ProductsTab.openProduct('jumper')");
    const sel = find(panel(ctx), (n) => n.attrs && n.attrs["aria-label"] === "Tax class: Fisherman jumper, Ink / S")[0];
    assert.equal(sel.value, "");
    assert.match(textOf(panel(ctx)), /Tax class Standard/);
    await buttons(panel(ctx), "Save changes")[0].handlers.click();
    assert.equal(ctx.posts.length, 0);
  }

  // an empty shop says so
  const ctx = await load({ files: ["common.js", "products.js", "app.js"], respond: (m, p) => (p === "/admin/products" ? reply(200, { ok: true, products: [] }) : reply(404, {})) });
  await ctx.get("ProductsTab.open()");
  assert.match(textOf(panel(ctx)), /No products yet/);

  console.log("products_ui_test: ok");
})().catch((e) => { console.error(e); process.exit(1); });
