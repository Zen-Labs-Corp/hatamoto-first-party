// Run with: node jstest/ui_test.js
// Runs the shell (ui/common.js, ui/app.js) against a minimal DOM stub; no dependencies.
"use strict";
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const { load, reply, UI } = require("./dom.js");

(async () => {
  // the sandbox has no modal dialogs, markup injection, network, storage or new windows
  const scripts = fs.readdirSync(UI).filter((f) => f.endsWith(".js"));
  assert.ok(scripts.includes("common.js") && scripts.includes("app.js") && scripts.includes("tax.js") && scripts.includes("emails.js"));
  for (const f of scripts) {
    const src = fs.readFileSync(path.join(UI, f), "utf8");
    for (const bad of [/\b(confirm|alert|prompt)\s*\(/, /innerHTML|outerHTML|insertAdjacentHTML/, /\beval\s*\(/, /hatamoto\.host/, /localStorage/, /\bfetch\s*\(/, /window\.open|window\.print/, /100vh/]) {
      assert.ok(!bad.test(src), `ui/${f} must not match ${bad}`);
    }
  }

  // the page has no inline script or style (CSP)
  const html = fs.readFileSync(path.join(UI, "index.html"), "utf8");
  assert.ok(!/<script(?![^>]*\bsrc=)[^>]*>/i.test(html), "no inline <script>");
  assert.ok(!/<script[^>]*>\s*\S/.test(html.replace(/<script[^>]*src=[^>]*>\s*<\/script>/gi, "")), "no script body");
  assert.ok(!/\sstyle\s*=/i.test(html), "no style attribute");
  assert.ok(!/<style/i.test(html), "no <style> element");

  // no owner email: the warning shows, for an editor too
  for (const role of ["owner", "editor"]) {
    const ctx = await load({ status: { role, owner_email_set: false } });
    assert.equal(ctx.els["#owner-warning"].hidden, false, `${role}: warning shown`);
    const text = ctx.els["#owner-warning"].textContent;
    if (role === "owner") assert.equal(text, "", "owner keeps the page text");
    else assert.match(text, /Ask the shop owner to set one in Settings\.$/);
  }
  let ctx = await load({ status: { owner_email_set: true } });
  assert.equal(ctx.els["#owner-warning"].hidden, true);

  // test mode shows the badge
  assert.equal(ctx.els["#mode"].hidden, true);
  ctx = await load({ status: { test_mode: true } });
  assert.equal(ctx.els["#mode"].hidden, false);

  // an editor sees orders, stock and delivery but not tax; the panels say "Coming soon" until the tab modules load
  ctx = await load({ status: { role: "editor" } });
  for (const t of ["orders", "stock", "collections", "delivery"]) assert.equal(ctx.els[`#tab-${t}`].hidden, false, `editor: ${t}`);
  assert.equal(ctx.els["#tab-tax"].hidden, true);
  assert.equal(ctx.els["#tab-emails"].hidden, true);
  assert.equal(ctx.els["#tab-discounts"].hidden, true);
  ctx = await load({ status: { role: "owner" } });
  assert.equal(ctx.els["#tab-discounts"].hidden, false);
  assert.equal(ctx.els["#tab-tax"].hidden, false);
  assert.equal(ctx.els["#tab-emails"].hidden, false);
  assert.equal(ctx.els["#tab-collections"].hidden, false);
  ctx = await load({ status: { role: "editor" } });
  assert.equal(ctx.els["#panel-orders"].hidden, false);
  assert.equal(ctx.els["#panel-stock"].hidden, true);
  assert.equal(ctx.get("isOwner()"), false);

  // the page loads tax.js after the other tabs and before app.js
  const order = [...html.matchAll(/<script src="([^"]+)">/g)].map((m) => m[1]);
  assert.ok(order.indexOf("delivery.js") < order.indexOf("tax.js") && order.indexOf("tax.js") < order.indexOf("app.js"));

  // emails.js loads after tax.js and before app.js; without it the Emails panel says "Coming soon"
  assert.ok(order.indexOf("tax.js") < order.indexOf("emails.js") && order.indexOf("emails.js") < order.indexOf("app.js"));
  ctx = await load({ status: { role: "owner" } });
  await ctx.get('showTab("emails")');
  assert.equal(ctx.els["#panel-emails"].hidden, false);
  assert.match(ctx.els["#panel-emails"].children[0].textContent, /Coming soon/);

  // the Customers tab is listed for both roles, its script loads before app.js, and a missing script says "Coming soon"
  assert.ok(order.indexOf("customers.js") > -1 && order.indexOf("customers.js") < order.indexOf("app.js"));
  for (const role of ["owner", "editor"]) {
    ctx = await load({ status: { role } });
    assert.equal(ctx.els["#tab-customers"].hidden, false, `${role}: customers`);
  }
  ctx = await load({ status: { role: "owner" } });
  await ctx.get('showTab("customers")');
  assert.equal(ctx.els["#panel-customers"].hidden, false);
  assert.equal(ctx.els["#panel-orders"].hidden, true);
  assert.match(ctx.els["#panel-customers"].children[0].textContent, /Coming soon/);

  // collections.js loads before app.js, which lists the tab for every role
  assert.ok(order.includes("collections.js") && order.indexOf("collections.js") < order.indexOf("app.js"));
  assert.ok(ctx.get("TABS").includes("collections") && ctx.get("typeof OPENERS.collections") === "function");

  // discounts.js loads before app.js; the tab sits after Collections and says "Coming soon" without its script
  assert.ok(order.indexOf("collections.js") < order.indexOf("discounts.js") && order.indexOf("discounts.js") < order.indexOf("app.js"));
  const tabs = ctx.get("TABS");
  assert.equal(tabs.indexOf("discounts"), tabs.indexOf("collections") + 1);
  assert.equal(ctx.get("typeof OPENERS.discounts"), "function");
  await ctx.get('showTab("discounts")');
  assert.match(ctx.els["#panel-discounts"].children[0].textContent, /Coming soon/);

  // a failed status shows the server's text and hides the tabs
  ctx = await load({ status: null, respond: () => reply(503, { error: "The shop could not answer; try again." }) });
  assert.equal(ctx.notice().textContent, "The shop could not answer; try again.");
  assert.equal(ctx.els["#tab-orders"].hidden, true);

  // money: minor units out, minor units in
  assert.match(ctx.get('money(1250, "GBP")'), /12\.50/);
  assert.equal(ctx.get('parseMoney("12,50", "GBP")'), 1250);
  assert.ok(Number.isNaN(ctx.get('parseMoney("12.505", "GBP")')));
  assert.equal(ctx.get('plainMoney(1250, "GBP")'), "12.50");

  console.log("ui_test: ok");
})().catch((e) => { console.error(e); process.exit(1); });
