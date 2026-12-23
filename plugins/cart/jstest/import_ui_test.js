// Run with: node jstest/import_ui_test.js
// Runs ui/import.js (mounted by ui/products.js) against a minimal DOM stub; no dependencies.
"use strict";
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const { load, reply, textOf, find, buttons, settle } = require("./dom.js");

const fixture = (name) => fs.readFileSync(path.join(__dirname, "..", "testdata", name), "utf8");
const same = (got, want, msg) => assert.equal(JSON.stringify(got), JSON.stringify(want), msg);
const FILES = ["common.js", "import.js", "products.js", "app.js"];

const STATE_NONE = { ok: true, state: "none", total: 0, applied: 0, batches: [] };
const INPUTS = { payload: '{"i":"0123456789abcdef0123456789abcdef","b":1,"n":2,"e":[]}', status: "published" };
const STATE_RUNNING = { ok: true, state: "running", total: 6, applied: 0, batches: [{ n: 1, items: 4, applied: 0 }, { n: 2, items: 2, applied: 0 }], next: { batch: 1, inputs: INPUTS } };

// boot opens the Products tab. dry answers the dry-run parts, state the GET of the import.
async function boot({ role = "owner", dry, state = STATE_NONE, runInputs, commitStatus = 200 } = {}) {
  const posts = [];
  const respond = (method, p, body, query) => {
    if (p === "/admin/products") return reply(200, { ok: true, products: [] });
    if (p === "/admin/products/import" && method === "POST") {
      posts.push({ body, query });
      if (query && query.dry === "1") return reply(200, dry ? dry(body) : { ok: true, products: [], skipped: [], images: 0 });
      return reply(commitStatus, { ok: commitStatus === 200, staged: body.rows.length });
    }
    if (p === "/admin/products/import" && method === "GET") return reply(200, typeof state === "function" ? state() : state);
    return reply(404, { error: "not found" });
  };
  const ctx = await load({ files: FILES, status: { role }, respond, runInputs });
  ctx.posts = posts;
  await ctx.get("ProductsTab.open()");
  await settle();
  return ctx;
}

const panel = (ctx) => ctx.els["#panel-products"];
const importBox = (ctx) => find(panel(ctx), (n) => n.className === "panel-box import-panel")[0];
const radios = (ctx) => find(importBox(ctx), (n) => n.tag === "input" && n.type === "radio");
const pasteBox = (ctx) => find(importBox(ctx), (n) => n.tag === "textarea")[0];

async function paste(ctx, text, source = "shopify") {
  const [shop, woo] = radios(ctx);
  shop.checked = source === "shopify";
  woo.checked = source === "woocommerce";
  pasteBox(ctx).value = text;
  buttons(importBox(ctx), "Use pasted text")[0].handlers.click();
  await settle();
}

async function click(ctx, text) {
  const b = buttons(importBox(ctx), text);
  assert.equal(b.length, 1, `button ${text}`);
  await b[0].handlers.click();
  await settle();
}

const dryOf = (body) => ({
  ok: true,
  products: [{ slug: `p${body.part}`, name: `Product ${body.part}`, line: 2, options: 1, variants: body.rows.length, stock: 3, price: "9.00", exists: body.part === 1 }],
  skipped: body.part === 1 ? [{ line: 5, ref: "x", reason: "no title" }] : [],
  images: 2,
});

(async () => {
  // the parser reports the CSV line each record starts on, as the server does
  {
    const { parseCSV } = (await boot()).get("ProductImport.helpers");
    const shop = parseCSV(fixture("import_shopify.csv"));
    assert.equal(shop.rows.length, 20);
    assert.equal(shop.lines[0], 2);
    const note = shop.rows.findIndex((r) => r[0] === "paper-notebook");
    assert.equal(shop.lines[note], 20);
    assert.equal(shop.lines[note + 1], 22, "a record with a quoted newline takes two lines");
    assert.match(shop.rows[note][2], /Dotted pages,\nrecycled/);
    const crlf = parseCSV('a,b\r\n1,2\r\n\r\n"x\r\ny",3\r\n');
    same(crlf.rows, [["1", "2"], ["x\ny", "3"]]);
    same(crlf.lines, [2, 4]);
  }

  // WooCommerce: a variation stays with its parent even when it is listed before it
  {
    const ctx = await boot({ dry: dryOf });
    await paste(ctx, fixture("import_woo.csv"), "woocommerce");
    await click(ctx, "Check file");
    assert.equal(ctx.posts.length, 1);
    const { body, query } = ctx.posts[0];
    same(query, { dry: "1" });
    assert.equal(body.source, "woocommerce");
    assert.equal(body.part, 1);
    assert.equal(body.parts, 1);
    assert.equal(body.total, 15);
    assert.match(body.import, /^[0-9a-f]{32}$/);
    assert.ok(!body.header.includes("Published"), "columns the import does not read are dropped");
    assert.ok(body.header.includes("Weight (kg)"));
    const id = body.header.indexOf("ID");
    const ids = body.rows.map((r) => r[id]);
    assert.ok(ids.indexOf("109") < ids.indexOf("108"), "the parent leads its variations");
    assert.ok(ids.indexOf("109") < ids.indexOf("110"));
    assert.equal(body.rows.length, 15);
    assert.equal(body.lines.length, 15);
    assert.equal(body.lines[ids.indexOf("108")], 9);
    assert.match(textOf(importBox(ctx)), /Dry run: 1 products, 15 variants, 1 skipped \(no title\)/);
  }

  // Shopify: the summary, the list and the notes
  {
    const ctx = await boot({ dry: dryOf });
    await paste(ctx, fixture("import_shopify.csv"));
    await click(ctx, "Check file");
    const text = textOf(importBox(ctx));
    assert.match(text, /Dry run: 1 products, 20 variants, 1 skipped \(no title\)/);
    assert.match(text, /2 image links not imported/);
    assert.match(text, /1 products already exist: their variants and stock will be replaced/);
    assert.equal(buttons(importBox(ctx), "Start import").length, 1);
    assert.doesNotMatch(textOf(importBox(ctx)), /Product 1/);
    await click(ctx, "Show list");
    assert.match(textOf(importBox(ctx)), /Product 1 .*exists, will be replaced/);
    assert.match(textOf(importBox(ctx)), /Skipped rows .* 5 x no title/);
    await click(ctx, "Hide list");
    assert.doesNotMatch(textOf(importBox(ctx)), /Skipped rows/);
  }

  // a file of the wrong shape names the missing column and sends nothing
  {
    const ctx = await boot({ dry: dryOf });
    await paste(ctx, fixture("import_woo.csv"), "shopify");
    await click(ctx, "Check file");
    assert.equal(ctx.posts.length, 0);
    assert.match(ctx.notice().textContent, /column Handle is missing/);
  }

  // 2001 rows are refused before any request
  {
    const ctx = await boot({ dry: dryOf });
    const rows = ["Handle,Title,Variant Price"];
    for (let i = 0; i < 2001; i++) rows.push(`h${i},T${i},1.00`);
    await paste(ctx, rows.join("\n"));
    assert.equal(ctx.notice().textContent, "Split the file: at most 2000 rows per import.");
    assert.equal(buttons(importBox(ctx), "Check file").length, 0);
    assert.equal(ctx.posts.length, 0);
    rows.pop();
    await paste(ctx, rows.join("\n"));
    assert.equal(buttons(importBox(ctx), "Check file").length, 1, "2000 rows are taken");
  }

  // a big file goes in several parts and no product is split across two
  {
    const ctx = await boot({ dry: dryOf });
    const big = "<p>" + "x".repeat(4000) + "</p>";
    const lines = ["Handle,Title,Body (HTML),Option1 Name,Option1 Value,Variant Price"];
    for (let i = 0; i < 300; i++) {
      lines.push(`item-${i},Item ${i},${big},Size,S,1.00`);
      lines.push(`item-${i},,,,M,1.00`);
    }
    await paste(ctx, lines.join("\n"));
    await click(ctx, "Check file");
    assert.ok(ctx.posts.length >= 2, `${ctx.posts.length} parts`);
    const seen = new Map();
    ctx.posts.forEach(({ body }, i) => {
      assert.equal(body.part, i + 1);
      assert.equal(body.parts, ctx.posts.length);
      assert.equal(body.total, 600);
      assert.ok(JSON.stringify(body).length <= 880 * 1024, "a part stays under 880 KiB");
      body.rows.forEach((r) => {
        assert.ok(!seen.has(r[0]) || seen.get(r[0]) === i, `${r[0]} is in two parts`);
        seen.set(r[0], i);
      });
    });
    assert.equal(seen.size, 300);
    assert.equal(ctx.posts.reduce((n, { body }) => n + body.rows.length, 0), 600);
  }

  // Start import sends the same parts without dry; Create product pages calls runInputs from the click
  {
    const ctx = await boot({ dry: dryOf, runInputs: async () => ({ ok: true }) });
    await paste(ctx, fixture("import_shopify.csv"));
    await click(ctx, "Check file");
    const dryBodies = ctx.posts.map((x) => x.body);
    ctx.posts.length = 0;
    await click(ctx, "Start import");
    assert.equal(ctx.posts.length, dryBodies.length);
    ctx.posts.forEach((x, i) => {
      assert.equal(x.query, undefined, "the commit is not a dry run");
      same(x.body, dryBodies[i], "the same parts");
    });
    const gets = ctx.routes.filter((r) => r.method === "GET" && r.p === "/admin/products/import");
    assert.ok(gets.length >= 2, "the state is read after the commit");
  }

  // the panel shows the progress and the next batch when it opens
  {
    const ctx = await boot({ state: STATE_RUNNING, runInputs: async () => ({ ok: true }) });
    const text = textOf(importBox(ctx));
    assert.match(text, /0 of 6 products have their variants and stock/);
    assert.match(text, /Batch 1 of 2/);
    assert.match(text, /Core asks you to confirm, then you review and publish the changes under Changes/);
    assert.match(text, /Images are not imported/);
    assert.equal(ctx.runs.length, 0, "nothing starts without a click");
    await click(ctx, "Create product pages");
    assert.equal(ctx.runs.length, 1);
    assert.equal(ctx.runs[0].name, "import_products");
    same(ctx.runs[0].inputs, INPUTS, "the inputs go through unchanged");
    assert.equal(ctx.notice().textContent, "Started: watch it under Plugins, Shop, Runs, then publish its changes.");
  }
  {
    const ctx = await boot({ state: STATE_RUNNING, runInputs: async () => ({ ok: false, error: "Run refused" }) });
    await click(ctx, "Create product pages");
    assert.equal(ctx.notice().textContent, "Run refused");
    assert.equal(ctx.notice().classes.has("error"), true);
  }
  {
    const ctx = await boot({ state: STATE_RUNNING });
    await click(ctx, "Create product pages");
    assert.equal(ctx.notice().textContent, "This Hatamoto cannot start runs from the page.");
  }
  {
    const ctx = await boot({ state: { ...STATE_RUNNING, state: "done", applied: 6, next: undefined } });
    assert.match(textOf(importBox(ctx)), /6 of 6 products .* This import is finished/);
    assert.equal(buttons(importBox(ctx), "Create product pages").length, 0);
  }

  // an editor sees no panel and the page asks for nothing
  {
    const ctx = await boot({ role: "editor" });
    assert.equal(importBox(ctx), undefined);
    assert.doesNotMatch(textOf(panel(ctx)), /Import products/);
    assert.equal(ctx.routes.filter((r) => r.p === "/admin/products/import").length, 0);
  }

  // CSV text never goes through innerHTML
  assert.doesNotMatch(fs.readFileSync(path.join(__dirname, "..", "ui", "import.js"), "utf8"), /innerHTML|insertAdjacentHTML|outerHTML/);

  console.log("import_ui_test: ok");
})().catch((e) => { console.error(e); process.exit(1); });
