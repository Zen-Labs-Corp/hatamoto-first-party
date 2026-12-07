// Run with: node ui/dashboard_test.js
// Loads ui/dashboard.js without a DOM and checks the pure helpers.
"use strict";
const assert = require("node:assert/strict");
const fs = require("node:fs");
const d = require("./dashboard.js");

assert.equal(d.fmtInt(4912), "4,912");
assert.equal(d.fmtInt(0), "0");
assert.equal(d.fmtInt(null), "0");
assert.equal(d.fmtSigned(214), "+214");
assert.equal(d.fmtSigned(-3), "-3");
assert.equal(d.fmtSigned(0), "+0");
assert.equal(d.fmtSigned(null), "");
assert.equal(d.fmtPct(1.9), "1.9%");
assert.equal(d.fmtPct(61), "61%");
assert.equal(d.fmtPct(0), "0%");
assert.equal(d.fmtPct(null), "-");
assert.equal(d.fmtMoney(894000, "EUR"), "EUR 8,940");
assert.equal(d.fmtMoney(894050, "eur"), "EUR 8,940.50");
assert.equal(d.fmtMoney(0, "EUR"), "EUR 0");
assert.equal(d.fmtMoney(1234567, "JPY"), "JPY 1,234,567");
assert.equal(d.fmtMoney(12345, "KWD"), "KWD 12.345");
assert.equal(d.fmtMoney(-500, "USD"), "USD -5");

const ins = { members: 4912, members_30d: 214, paid: 1131, paid_delta: 37, mrr: [{ currency: "EUR", minor: 894000, estimated: false }], mrr_change_pct: 4.2, churn_pct: 1.9, free_to_paid_pct: 6.1 };
assert.deepEqual(d.headline(ins), ["4,912 members +214 in 30 d", "1,131 paid +37", "EUR 8,940 MRR +4.2%", "1.9% monthly churn", "6.1% free to paid, 90 days"]);
const young = d.headline({ ...ins, churn_pct: null, paid_delta: null, mrr_change_pct: null, free_to_paid_pct: null, mrr: [{ currency: "EUR", minor: 1000, estimated: true }, { currency: "USD", minor: 50000, estimated: false }] });
assert.deepEqual(young, ["4,912 members +214 in 30 d", "1,131 paid", "EUR 10 MRR estimated", "- monthly churn (history begins at install)", "- free to paid, 90 days"]);
assert.equal(d.headline({ ...ins, mrr_change_pct: -1 })[2], "EUR 8,940 MRR -1%");
assert.equal(d.headline({})[2], "0 MRR");
assert.deepEqual(d.otherCurrencies({ mrr: [{ currency: "EUR", minor: 1 }, { currency: "USD", minor: 50000 }] }), ["USD 500 MRR, not converted"]);
assert.deepEqual(d.otherCurrencies({}), []);

assert.equal(d.sourcesLine({ mode: "labels", sources: [{ key: "search", n: 34, pct: 34 }, { key: "direct", n: 22, pct: 22 }, { key: "shared", n: 19, pct: 19 }, { key: "newsletter", n: 15, pct: 15 }, { key: "social", n: 10, pct: 10 }] }),
  "Signup sources: search 34%, direct 22%, shared links 19%, other newsletters 15%, social 10%. Page traffic lives in Analytics.");
assert.equal(d.sourcesLine({ mode: "stored", sources: [{ key: "on-site", n: 61, pct: 61 }, { key: "import", n: 30, pct: 30 }, { key: "added", n: 5, pct: 5 }, { key: "checkout", n: 4, pct: 4 }] }),
  "Signup sources: on-site forms 61%, import 30%, added by you 5%, checkout 4%. Page traffic lives in Analytics.");
assert.equal(d.sourcesLine({ mode: "stored", sources: [] }), "Signup sources: none yet. Page traffic lives in Analytics.");
assert.equal(d.sourcesLine(undefined), "Signup sources: none yet. Page traffic lives in Analytics.");

assert.deepEqual(d.bars([{ members: 100, paid: 25 }, { members: 50, paid: 50 }, { members: 0, paid: 0 }]),
  [{ x: 0, h: 100, hPaid: 25 }, { x: 10, h: 50, hPaid: 50 }, { x: 20, h: 0, hPaid: 0 }]);
assert.deepEqual(d.bars([{ members: 0, paid: 0 }]), [{ x: 0, h: 0, hPaid: 0 }]);
assert.deepEqual(d.bars([]), []);
assert.deepEqual(d.bars(undefined), []);

assert.equal(d.hasBars([]), false);
assert.equal(d.hasBars(undefined), false);
assert.equal(d.hasBars([{ members: 0, paid: 0 }]), false);
assert.equal(d.hasBars([{ members: 0 }, { members: 3 }]), true);

const src = fs.readFileSync(`${__dirname}/dashboard.js`, "utf8");
for (const banned of ["innerHTML", "fetch(", "localStorage", "onclick", " style=", ".style."]) {
  assert.ok(!src.includes(banned), `dashboard.js contains ${banned}`);
}
assert.ok(src.includes("The chart fills in from the first daily snapshot."));
assert.ok(/hasBars\(ins\.weeks\)/.test(src), "mount must use hasBars for the chart");
const css = fs.readFileSync(`${__dirname}/app.css`, "utf8");
assert.ok(/\.headline \.stat \+ \.stat\s*\{[^}]*border-left/.test(css), "stat strip needs a separator between figures");
console.log("dashboard_test ok");
