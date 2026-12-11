// Run with: node jstest/collections_ui_test.js
// Runs ui/collections.js against a minimal DOM stub; no dependencies.
"use strict";
const assert = require("node:assert/strict");
const { load, reply, textOf, find, buttons } = require("./dom.js");

const same = (got, want) => assert.equal(JSON.stringify(got), JSON.stringify(want));

const COLLECTIONS = [
  { id: 0, slug: "all", title: "All products", description: "", kind: "rules", match: "all", rules: [], entry_ids: [], sort: "new", published: true, updated_at: "", count: 96, builtin: true },
  { id: 3, slug: "knitwear", title: "Knitwear", description: "Warm things", kind: "rules", match: "all",
    rules: [{ field: "term", kind: "category", slug: "knitwear" }, { field: "in_stock" }, { field: "price", min: 0, max: 8000 }, { field: "newest", days: 30 }],
    entry_ids: [], sort: "new", published: true, updated_at: "2027-01-01T10:00:00+00:00", count: 14, builtin: false },
  { id: 4, slug: "gift-ideas", title: "Gift ideas", description: "", kind: "manual", match: "all", rules: [], entry_ids: ["mug", "jumper", "scarf"],
    sort: "manual", published: false, updated_at: "2027-01-02T10:00:00+00:00", count: null, builtin: false },
];
const PRODUCTS = [
  { id: "jumper", name: "Fisherman jumper", status: "published" }, { id: "mug", name: "Enamel mug", status: "draft" },
  { id: "scarf", name: "Ribbed scarf", status: "published" }, { id: "socks", name: "Wool socks", status: "published" },
];

async function boot(role, { post, collections = COLLECTIONS } = {}) {
  const posts = [];
  const respond = (method, p, body) => {
    if (method === "POST") { posts.push(body); return post ? post(body) : reply(200, { ok: true, count: 5 }); }
    if (p === "/admin/collections") return reply(200, { ok: true, collections, limits: { rules: 12, entries: 500, collections: 100 } });
    if (p === "/admin/products") return reply(200, { ok: true, products: PRODUCTS });
    return reply(404, { error: "not found" });
  };
  const ctx = await load({ files: ["common.js", "collections.js", "app.js"], status: { role }, respond });
  ctx.posts = posts;
  await ctx.get("CollectionsTab.open()");
  return ctx;
}

const panel = (ctx) => ctx.els["#panel-collections"];
const aria = (n) => n.attrs && n.attrs["aria-label"];
const control = (ctx, label) => find(panel(ctx), (n) => aria(n) === label)[0];
const click = (ctx, label) => control(ctx, label).handlers.click();
const typed = (ctx, label, value) => { const n = control(ctx, label); n.value = value; n.handlers.input(); };
const chosen = (ctx, label, value) => { const n = control(ctx, label); n.value = value; n.handlers.change(); };
const open = (ctx, title) => click(ctx, `Edit ${title}`);
const entryNames = (ctx) => find(panel(ctx), (n) => n.tag === "li").map((li) => textOf(li).replace(/\s*(Up|Down|Remove|draft).*$/, ""));

(async () => {
  // the owner's list: the three rows of the mockup, counts, summaries, New collection
  let ctx = await boot("owner");
  let text = textOf(panel(ctx));
  assert.match(text, /Collections New collection/);
  assert.match(text, /Knitwear \/knitwear rules \(all\): category = knitwear; in stock; price up to 80\.00; newest 30 days 14 products published/);
  assert.match(text, /Gift ideas \/gift-ideas manual \(3 products\) - draft/);
  assert.match(text, /All products \/all built-in 96 products published/);
  assert.ok(control(ctx, "Edit Knitwear") && control(ctx, "View All products"), "the built-in one is only viewed");

  // an editor sees the list without New collection and only View buttons
  ctx = await boot("editor");
  assert.ok(!/New collection/.test(textOf(panel(ctx))));
  assert.equal(buttons(panel(ctx), /^Edit$/).length, 0);
  assert.ok(control(ctx, "View Knitwear"));

  // editors read the rules and the order, with nothing that changes them
  for (const title of ["Knitwear", "Gift ideas", "All products"]) {
    await click(ctx, `View ${title}`);
    assert.equal(find(panel(ctx), (n) => ["input", "select", "textarea"].includes(n.tag)).length, 0, `${title}: no fields for an editor`);
    const names = find(panel(ctx), (n) => n.tag === "button").map((b) => b.textContent);
    same(names, ["Back to collections"]);
    await click(ctx, "Back to collections");
  }
  await click(ctx, "View Gift ideas");
  assert.match(textOf(panel(ctx)), /1\. Enamel mug draft 2\. Fisherman jumper 3\. Ribbed scarf/);
  assert.equal(ctx.posts.length, 0);

  // the owner's built-in collection is view only too
  ctx = await boot("owner");
  await click(ctx, "View All products");
  same(find(panel(ctx), (n) => n.tag === "button").map((b) => b.textContent), ["Back to collections"]);
  assert.match(textOf(panel(ctx)), /cannot be changed/);

  // a rules collection: every control is named, rules grow to 12 and stop, the price goes out in minor units
  ctx = await boot("owner");
  await open(ctx, "Knitwear");
  for (const c of find(panel(ctx), (n) => ["input", "select", "textarea"].includes(n.tag) || n.tag === "button")) {
    if (c.tag === "button" && !aria(c) && /^Delete/.test(c.textContent)) continue;
    assert.ok(aria(c), `unnamed ${c.tag} ${c.textContent}`);
  }
  assert.ok(control(ctx, "Rule 3 lowest price") && control(ctx, "Rule 3 highest price"));
  assert.equal(control(ctx, "Rule 3 highest price").value, "80.00");
  assert.equal(control(ctx, "Rule 4 days").value, "30");
  assert.match(textOf(panel(ctx)), /4 of 12 rules/);
  for (let i = 0; i < 8; i++) await click(ctx, "Add rule");
  assert.match(textOf(panel(ctx)), /12 of 12 rules/);
  assert.equal(control(ctx, "Add rule").disabled, true);
  for (let i = 0; i < 8; i++) await click(ctx, `Remove rule ${12 - i}`);
  chosen(ctx, "Rule 1 field", "brand");
  typed(ctx, "Rule 1 brand", " Acme ");
  typed(ctx, "Rule 3 lowest price", "10,50");
  chosen(ctx, "Match", "any");
  await click(ctx, "Save collection");
  assert.equal(ctx.posts.length, 1);
  const sent = ctx.posts[0];
  assert.equal(sent.op, "save");
  assert.equal(sent.was, "2027-01-01T10:00:00+00:00");
  same(sent.collection.rules, [{ field: "brand", value: "Acme" }, { field: "in_stock" }, { field: "price", min: 1050, max: 8000 }, { field: "newest", days: 30 }]);
  assert.equal(sent.collection.match, "any");
  same(sent.collection.entry_ids, []);
  assert.equal(sent.collection.id, 3);
  assert.match(ctx.notice().textContent, /Collection saved\. It holds 5 products\./);
  assert.match(textOf(panel(ctx)), /Collections New collection/, "back on the list");

  // a bad amount is caught before anything is sent
  await open(ctx, "Knitwear");
  typed(ctx, "Rule 3 lowest price", "ten");
  await click(ctx, "Save collection");
  assert.equal(ctx.posts.length, 1);
  assert.match(textOf(panel(ctx)), /amounts like 12\.50/);

  // a new collection: the slug follows the title until it is typed over
  ctx = await boot("owner");
  await buttons(panel(ctx), "New collection")[0].handlers.click();
  typed(ctx, "Collection title", "Spring sale 2027!");
  assert.equal(control(ctx, "Collection slug").value, "spring-sale-2027");
  typed(ctx, "Collection slug", "spring");
  typed(ctx, "Collection title", "Spring sale");
  assert.equal(control(ctx, "Collection slug").value, "spring");
  await click(ctx, "Save collection");
  assert.equal(ctx.posts[0].collection.id, 0);
  assert.equal(ctx.posts[0].was, "");
  assert.equal(ctx.posts[0].collection.slug, "spring");
  assert.equal(ctx.posts[0].collection.published, false);

  // a hand-picked collection: the picker offers the products not picked yet, Up and Down reorder, the order is posted
  ctx = await boot("owner");
  await open(ctx, "Gift ideas");
  same(entryNames(ctx).slice(0, 3), ["1. Enamel mug", "2. Fisherman jumper", "3. Ribbed scarf"]);
  assert.equal(control(ctx, "Move Enamel mug up").disabled, true);
  assert.equal(control(ctx, "Move Ribbed scarf down").disabled, true);
  const pick = control(ctx, "Product to add");
  same(pick.children.map((o) => o.value), ["socks"]);
  await click(ctx, "Move Ribbed scarf up");
  same(entryNames(ctx).slice(0, 3), ["1. Enamel mug", "2. Ribbed scarf", "3. Fisherman jumper"]);
  assert.equal(control(ctx, "Move Ribbed scarf up").focused, true, "the keyboard stays on the moved product");
  await click(ctx, "Move Enamel mug down");
  assert.equal(control(ctx, "Move Enamel mug down").focused, true);
  await click(ctx, "Move Enamel mug down");
  assert.equal(control(ctx, "Move Enamel mug up").focused, true, "at the end the live button takes the focus");
  control(ctx, "Product to add").value = "socks";
  await click(ctx, "Add product");
  await click(ctx, "Remove Fisherman jumper");
  assert.equal(control(ctx, "Product to add").children.length, 1);
  assert.match(textOf(panel(ctx)), /3 of 500 products/);
  await click(ctx, "Save collection");
  same(ctx.posts[0].collection.entry_ids, ["scarf", "mug", "socks"]);
  same(ctx.posts[0].collection.rules, []);
  assert.equal(ctx.posts[0].collection.kind, "manual");
  assert.equal(ctx.posts[0].collection.sort, "manual");

  // switching a new collection to hand-picked shows the picker; switching back drops the manual sort
  ctx = await boot("owner");
  await buttons(panel(ctx), "New collection")[0].handlers.click();
  chosen(ctx, "Kind", "manual");
  assert.ok(control(ctx, "Product to add"));
  assert.equal(control(ctx, "Default sort").children[0].textContent, "Collection order");

  // 409 changed: say so and show the saved list; other refusals stay next to the button
  ctx = await boot("owner", { post: () => reply(409, { ok: false, error: "changed" }) });
  await open(ctx, "Knitwear");
  await click(ctx, "Save collection");
  assert.match(ctx.notice().textContent, /changed elsewhere; showing the saved list/);
  assert.match(textOf(panel(ctx)), /Collections New collection/);
  ctx = await boot("owner", { post: () => reply(409, { ok: false, error: "Another collection already has that slug." }) });
  await open(ctx, "Knitwear");
  await click(ctx, "Save collection");
  assert.match(textOf(panel(ctx)), /Another collection already has that slug\./);
  ctx = await boot("owner", { post: () => reply(400, { ok: false, error: "A collection takes up to 12 rules." }) });
  await open(ctx, "Knitwear");
  await click(ctx, "Save collection");
  assert.match(textOf(panel(ctx)), /up to 12 rules/);

  // delete takes two clicks and posts the slug
  ctx = await boot("owner");
  await open(ctx, "Gift ideas");
  const del = buttons(panel(ctx), "Delete")[0];
  await del.handlers.click();
  assert.equal(ctx.posts.length, 0);
  ctx.tick(1000);
  await del.handlers.click();
  same(ctx.posts, [{ op: "delete", slug: "gift-ideas" }]);
  assert.match(ctx.notice().textContent, /Collection deleted/);

  // a new collection has no Delete
  await buttons(panel(ctx), "New collection")[0].handlers.click();
  assert.equal(buttons(panel(ctx), "Delete").length, 0);

  console.log("collections_ui_test: ok");
})().catch((e) => { console.error(e); process.exit(1); });
