// Tests for money.js. No dependencies: node money_test.js
"use strict";
const assert = require("assert");
const { exponent, parseMoney, parseQty, decimalAmount, formatMoney, formatQty } = require("./money.js");

assert.strictEqual(exponent("GBP"), 2);
assert.strictEqual(exponent("jpy"), 0);
assert.strictEqual(exponent("KWD"), 3);

assert.strictEqual(parseMoney("2,950", "GBP"), 295000);
assert.strictEqual(parseMoney("1,234.5", "GBP"), 123450);
assert.strictEqual(parseMoney("1234.50", "GBP"), 123450);
assert.strictEqual(parseMoney(" 6800 ", "EUR"), 680000);
assert.strictEqual(parseMoney("-20", "GBP"), -2000);
assert.strictEqual(parseMoney("-0", "GBP"), 0);
assert.strictEqual(parseMoney("0.05", "GBP"), 5);
assert.strictEqual(parseMoney("500", "JPY"), 500);
assert.strictEqual(parseMoney("1.234", "KWD"), 1234);
for (const bad of ["1.234", "", "abc", "1,23", "12,34,567", "1.", ".5", "--1", "1e3", "99999999999999999999"]) {
  assert.strictEqual(parseMoney(bad, "GBP"), null, `parseMoney(${JSON.stringify(bad)})`);
}
assert.strictEqual(parseMoney("500.5", "JPY"), null);

assert.strictEqual(parseQty("1.5"), 150);
assert.strictEqual(parseQty("16"), 1600);
assert.strictEqual(parseQty("0.25"), 25);
for (const bad of ["0", "0.00", "-1", "1.234", "", "x", "100000.01"]) {
  assert.strictEqual(parseQty(bad), null, `parseQty(${JSON.stringify(bad)})`);
}

assert.strictEqual(decimalAmount(680000, "GBP"), "6800.00");
assert.strictEqual(decimalAmount(5, "GBP"), "0.05");
assert.strictEqual(decimalAmount(-1234, "GBP"), "-12.34");
assert.strictEqual(decimalAmount(500, "JPY"), "500");
assert.strictEqual(decimalAmount(1234, "KWD"), "1.234");
// What decimalAmount writes parses back to the same amount.
for (const [n, cur] of [[0, "GBP"], [171360, "GBP"], [-7, "EUR"], [123456789, "JPY"], [1234, "KWD"]]) {
  assert.strictEqual(parseMoney(decimalAmount(n, cur), cur), n);
}

assert.strictEqual(formatQty(1400), "14");
assert.strictEqual(formatQty(150), "1.5");
assert.strictEqual(formatQty(25), "0.25");
assert.strictEqual(formatQty(105), "1.05");
for (const h of [1, 100, 150, 99, 10000000]) assert.strictEqual(parseQty(formatQty(h)), h);

const shown = formatMoney(171360, "GBP");
assert.ok(shown.includes("713") && shown.includes("60"), shown);
assert.ok(formatMoney(100, "ZZZZ").includes("1.00"), "an unknown currency falls back to a plain amount");

console.log("money_test.js ok");
