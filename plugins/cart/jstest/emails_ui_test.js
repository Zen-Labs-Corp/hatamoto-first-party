// Run with: node jstest/emails_ui_test.js
// Runs ui/emails.js against a minimal DOM stub; no dependencies.
"use strict";
const assert = require("node:assert/strict");
const { load, reply, textOf, find, buttons } = require("./dom.js");

const same = (got, want) => assert.equal(JSON.stringify(got), JSON.stringify(want));

const NAMES = [
  ["order_confirmed", "Order confirmed", "customer"], ["order_shipped", "Order shipped", "customer"],
  ["order_ready", "Ready to collect", "customer"], ["order_collected", "Order collected", "customer"],
  ["order_refunded", "Order refunded", "customer"], ["order_cancelled", "Order cancelled", "customer"],
  ["withdrawal_received", "Withdrawal received", "customer"], ["orders_lookup", "Your orders (lookup)", "customer"],
  ["owner_new_order", "New order", "owner"], ["owner_paid_short", "Paid, stock ran out", "owner"],
  ["owner_address_check", "Check the address", "owner"], ["owner_double_paid", "Paid twice", "owner"],
  ["owner_withdrawal", "Withdrawal received (owner)", "owner"], ["owner_low_stock", "Low stock", "owner"],
];
const EMAILS = NAMES.map(([name, label, to]) => ({ name, label, to, subject: "", intro: "", footer: "", edited_at: null, edited_by: "" }));
EMAILS[0] = { ...EMAILS[0], subject: "Thanks {name}", intro: "We got it.", edited_at: "2026-12-12T09:12:00Z", edited_by: "u1" };
EMAILS[1] = { ...EMAILS[1], footer: "Bye", edited_at: "2026-12-11T10:00:00Z", edited_by: "u2" };

async function boot(role, { data = {}, post, test, preview } = {}) {
  const posts = [];
  const respond = (method, p, body) => {
    if (method === "POST" && p === "/admin/emails") { posts.push({ p, body }); return post ? post(body) : reply(200, { ok: true, email: { ...EMAILS[0], ...body, edited_at: "2026-12-12T11:00:00Z", edited_by: "u1" } }); }
    if (method === "POST") { posts.push({ p, body }); return test ? test() : reply(200, { ok: true, to: "owner@example.com" }); }
    if (p === "/admin/emails") return reply(200, { ok: true, owner_email: "owner@example.com", placeholders: ["{order}", "{name}", "{shop}"], max: { subject: 150, intro: 2000, footer: 2000 }, emails: EMAILS.map((e) => ({ ...e })), ...data });
    if (/\/preview$/.test(p)) return preview ? preview() : reply(200, { ok: true, subject: "Your order", text: "Hello <b>Ann</b>\nThanks" });
    return reply(404, { error: "not found" });
  };
  const ctx = await load({ files: ["common.js", "emails.js", "app.js"], status: { role, user_id: "u1" }, respond });
  ctx.posts = posts;
  const before = ctx.routes.length;
  await ctx.get("EmailsTab.open()");
  ctx.calls = ctx.routes.slice(before);
  return ctx;
}

const panel = (ctx) => ctx.els["#panel-emails"];
const byLabel = (ctx, label) => find(panel(ctx), (n) => n.attrs && n.attrs["aria-label"] === label)[0];
const click = (ctx, text) => buttons(panel(ctx), text)[0].handlers.click();
const edit = (ctx, label) => byLabel(ctx, `Edit ${label}`).handlers.click();

(async () => {
  // an editor: the panel says so and no route is called
  let ctx = await boot("editor");
  assert.equal(textOf(panel(ctx)), "Only the shop owner can edit emails.");
  assert.equal(ctx.calls.length, 0);

  // the owner: 14 rows, who edited
  ctx = await boot("owner");
  const rows = find(panel(ctx), (n) => n.tag === "tr" && n.children.some((c) => c.tag === "td"));
  assert.equal(rows.length, 14);
  assert.match(textOf(rows[0]), /Order confirmed Customer .*by you/);
  assert.match(textOf(rows[1]), /by a team member/);
  assert.match(textOf(rows[2]), /Ready to collect Customer -$/);
  assert.match(textOf(rows[8]), /Shop owner/);

  // the editor shows the fields, the placeholders and the order_confirmed hint
  await edit(ctx, "Order confirmed");
  assert.equal(byLabel(ctx, "Order confirmed subject").value, "Thanks {name}");
  assert.equal(byLabel(ctx, "Order confirmed subject").maxLength, 150);
  assert.equal(byLabel(ctx, "Order confirmed intro").maxLength, 2000);
  assert.match(textOf(panel(ctx)), /Placeholders: \{order\} \{name\} \{shop\}/);
  assert.match(textOf(panel(ctx)), /Your intro replaces the order confirmation text from Settings\./);
  assert.equal(byLabel(ctx, "Order confirmed footer").placeholder, "Empty: the built-in text is used");
  await edit(ctx, "Order shipped");
  assert.equal(byLabel(ctx, "Order shipped subject").placeholder, "Empty: the built-in text is used");
  assert.equal(byLabel(ctx, "Order shipped intro").placeholder, "Empty: the built-in text is used");
  assert.ok(!/replaces the order confirmation text/.test(textOf(panel(ctx))));

  // every control is named or has visible text
  await edit(ctx, "Order confirmed");
  const controls = find(panel(ctx), (n) => ["input", "textarea", "button", "select"].includes(n.tag));
  for (const n of controls) assert.ok((n.attrs && n.attrs["aria-label"]) || n.textContent, `${n.tag} has no name`);
  assert.ok(find(panel(ctx), (n) => n.tag === "label").length >= 3);

  // Save posts exactly name, subject, intro, footer
  byLabel(ctx, "Order confirmed subject").value = "Hi {name}";
  byLabel(ctx, "Order confirmed footer").value = "Bye";
  await click(ctx, "Save");
  same(ctx.posts[0], { p: "/admin/emails", body: { name: "order_confirmed", subject: "Hi {name}", intro: "We got it.", footer: "Bye" } });
  assert.equal(ctx.notice().textContent, "Order confirmed saved.");

  // a 400 shows every error
  ctx = await boot("owner", { post: () => reply(400, { ok: false, error: "Links are not allowed in email texts.", errors: ["Links are not allowed in email texts.", "The subject is too long."] }) });
  await edit(ctx, "Order confirmed");
  await click(ctx, "Save");
  assert.match(textOf(panel(ctx)), /Links are not allowed in email texts\. The subject is too long\./);

  // Preview with saved fields reads the server and shows text only
  ctx = await boot("owner");
  await edit(ctx, "Order confirmed");
  await click(ctx, "Preview");
  const get = ctx.routes.filter((r) => r.method === "GET" && /preview/.test(r.p));
  assert.equal(get.length, 1);
  assert.equal(get[0].p, "/admin/emails/order_confirmed/preview");
  const box = find(panel(ctx), (n) => n.className === "preview" && n.textContent)[0];
  assert.equal(box.textContent, "Hello <b>Ann</b>\nThanks");
  assert.match(textOf(panel(ctx)), /Subject: Your order/);

  // Preview with an edited field makes no call
  byLabel(ctx, "Order confirmed intro").value = "Changed";
  await click(ctx, "Preview");
  assert.equal(ctx.routes.filter((r) => /preview/.test(r.p)).length, 1);
  assert.match(textOf(panel(ctx)), /Save first to preview your changes\./);

  // Test send, success and a 429
  ctx = await boot("owner");
  await edit(ctx, "Order confirmed");
  assert.match(buttons(panel(ctx), /^Send a test/)[0].textContent, /owner@example\.com/);
  await click(ctx, /^Send a test/);
  same(ctx.posts[0], { p: "/admin/emails/order_confirmed/test", body: {} });
  assert.equal(ctx.notice().textContent, "Test sent to owner@example.com.");
  ctx = await boot("owner", { test: () => reply(429, { ok: false, error: "You can send 5 test emails an hour. Try again later." }) });
  await edit(ctx, "Order confirmed");
  await click(ctx, /^Send a test/);
  assert.match(textOf(panel(ctx)), /You can send 5 test emails an hour\./);

  // Send a test with an edited field makes no call
  ctx = await boot("owner");
  await edit(ctx, "Order confirmed");
  byLabel(ctx, "Order confirmed intro").value = "Changed";
  await click(ctx, /^Send a test/);
  assert.equal(ctx.posts.length, 0);
  assert.match(textOf(panel(ctx)), /Save first to send a test of your changes\./);

  // no owner email: the test button is disabled and says why
  ctx = await boot("owner", { data: { owner_email: "" } });
  await edit(ctx, "Order confirmed");
  assert.equal(buttons(panel(ctx), /^Send a test/)[0].disabled, true);
  assert.match(textOf(panel(ctx)), /Set the owner email in Settings to send a test\./);

  // Reset needs two clicks, then posts empty fields
  ctx = await boot("owner");
  await edit(ctx, "Order confirmed");
  const reset = buttons(panel(ctx), "Reset to default")[0];
  await reset.handlers.click();
  assert.equal(ctx.posts.length, 0);
  assert.equal(reset.textContent, "Click again to reset");
  reset.armedAt -= 1000;
  await reset.handlers.click();
  same(ctx.posts[0], { p: "/admin/emails", body: { name: "order_confirmed", subject: "", intro: "", footer: "" } });

  console.log("emails_ui_test ok");
})().catch((e) => { console.error(e); process.exit(1); });
