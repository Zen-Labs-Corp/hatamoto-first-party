// Run with: node jstest/customers_ui_test.js
// Runs ui/customers.js against a minimal DOM stub; no dependencies.
"use strict";
const assert = require("node:assert/strict");
const { load, reply, textOf, find, buttons, settle } = require("./dom.js");

const same = (got, want) => assert.equal(JSON.stringify(got), JSON.stringify(want));

const FILES = ["common.js", "customers.js", "app.js"];

const ROWS = [
  { email: "ann@example.com", orders: 3, spent: 5400, currency: "GBP", last_order: "2027-03-12T09:12:00Z", flags: [] },
  { email: "bo@example.org", orders: 1, spent: 1800, currency: "GBP", last_order: "2027-03-10T08:00:00Z", flags: [] },
];

function server() {
  const posts = [];
  const respond = (method, p, body, query) => {
    if (method === "POST") {
      posts.push({ p, body });
      if (p === "/admin/customers/export") return reply(200, { ok: true, customer: { email: body.email, orders: 3 }, orders: [{ ref: "HL-1042" }], csv: "ref\r\nHL-1042\r\n" });
      return reply(200, { ok: true, count: 3 });
    }
    if (p === "/admin/customers") return reply(200, { ok: true, rows: ROWS, next: 0, q: query && query.q });
    return reply(404, { error: "not found" });
  };
  return { respond, posts };
}

async function boot(role) {
  const s = server();
  const ctx = await load({ files: FILES, status: { role }, respond: s.respond });
  ctx.posts = s.posts;
  await ctx.get('showTab("customers")');
  await settle();
  return ctx;
}

const panel = (ctx) => ctx.els["#panel-customers"];
const byName = (ctx, text, email) => find(panel(ctx), (n) => n.tag === "button" && n.textContent === text && n.attrs && n.attrs["aria-label"] === `${text} ${email}`);

(async () => {
  // the list shows the columns, money, and "none recorded" for the consent flags
  let ctx = await boot("owner");
  const text = textOf(panel(ctx));
  assert.match(text, /ann@example\.com/);
  assert.match(text, /£54\.00/);
  assert.match(text, /none recorded/);
  const rows = find(panel(ctx), (n) => n.tag === "tr").slice(1);
  same(find(rows[0], (n) => n.tag === "td").slice(0, 5).map((td) => td.attrs["data-label"]), ["Email", "Orders", "Spent", "Last order", "Consent"]);

  // the owner's Export and Erase cell has a header and a data-label
  same(find(find(panel(ctx), (n) => n.tag === "tr")[0], (n) => n.tag === "th").map(textOf), ["Email", "Orders", "Spent", "Last order", "Consent", "Actions"]);
  assert.equal(find(rows[0], (n) => n.tag === "td")[5].attrs["data-label"], "Actions");

  // the search is labelled and goes in the query
  const label = find(panel(ctx), (n) => n.tag === "label" && textOf(n).startsWith("Search email"))[0];
  find(label, (n) => n.tag === "input")[0].value = " ann ";
  await buttons(panel(ctx), "Search")[0].handlers.click();
  same(ctx.routes.filter((r) => r.p === "/admin/customers").pop().query, { q: "ann" });

  // an editor sees the list but no Export or Erase
  ctx = await boot("editor");
  assert.match(textOf(panel(ctx)), /ann@example\.com/);
  assert.equal(buttons(panel(ctx), "Export").length, 0);
  assert.equal(buttons(panel(ctx), "Erase").length, 0);
  assert.equal(find(panel(ctx), (n) => n.tag === "th").length, 5);

  // export shows two labelled copy boxes and keeps the address out of the query
  ctx = await boot("owner");
  assert.equal(byName(ctx, "Export", "bo@example.org").length, 1, "buttons are named by address");
  await byName(ctx, "Export", "ann@example.com")[0].handlers.click();
  same(ctx.posts, [{ p: "/admin/customers/export", body: { email: "ann@example.com" } }]);
  const boxes = find(panel(ctx), (n) => n.tag === "input" && n.className === "copy");
  assert.equal(boxes.length, 2);
  assert.match(boxes[0].value, /"HL-1042"/);
  assert.match(boxes[1].value, /^ref\r\nHL-1042/);
  for (const b of boxes) assert.equal(b.readOnly, true);
  for (const name of ["JSON", "CSV"]) assert.ok(find(panel(ctx), (n) => n.tag === "label" && textOf(n).startsWith(name)).length);
  assert.ok(ctx.routes.filter((r) => r.p === "/admin/customers/export").every((r) => !r.query));

  // erase needs the typed address, then two clicks, and posts it in the body
  ctx = await boot("owner");
  await byName(ctx, "Erase", "ann@example.com")[0].handlers.click();
  const typed = find(find(panel(ctx), (n) => n.tag === "label" && textOf(n).startsWith("Type the email to confirm"))[0], (n) => n.tag === "input")[0];
  let confirm = buttons(panel(ctx), "Erase").pop();
  typed.value = "someone@example.com";
  await confirm.handlers.click();
  ctx.tick(1000);
  await confirm.handlers.click();
  assert.equal(ctx.posts.length, 0, "a wrong address sends nothing");
  assert.ok(ctx.notice().classes.has("error"));
  typed.value = " ANN@example.com ";
  confirm = buttons(panel(ctx), "Erase").pop();
  await confirm.handlers.click();
  assert.equal(ctx.posts.length, 0, "the first click only arms");
  ctx.tick(1000);
  await confirm.handlers.click();
  same(ctx.posts, [{ p: "/admin/customers/erase", body: { email: "ann@example.com", confirm: "ANN@example.com" } }]);
  assert.equal(ctx.notice().textContent, "Erased 3 orders.");
  assert.ok(ctx.routes.filter((r) => r.p === "/admin/customers/erase").every((r) => !r.query));

  console.log("customers_ui_test: ok");
})().catch((e) => { console.error(e); process.exit(1); });
