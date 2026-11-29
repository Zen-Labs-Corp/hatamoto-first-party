// Run with: node jstest/checkin_test.js
// Tests the pure helpers of ui/checkin.js. Lives outside ui/ because
// everything under ui/ is served.
"use strict";
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const src = fs.readFileSync(path.join(__dirname, "..", "ui", "checkin.js"), "utf8");
const mod = { exports: {} };
vm.runInContext(src, vm.createContext({ module: mod, BASE: "/api/v1/p/stay-booking" }));
const same = (got, want) => assert.equal(JSON.stringify(got), JSON.stringify(want));
const { checkinStatusText, printPath, registerCsvPath, guestLines } = mod.exports;

assert.equal(checkinStatusText("done"), "Checked in");
assert.equal(checkinStatusText("partial"), "Started");
assert.equal(checkinStatusText("weird"), "Not started");

assert.equal(printPath("42"), "/api/v1/p/stay-booking/admin/checkin/42?format=print");
assert.equal(printPath("4/2"), "/api/v1/p/stay-booking/admin/checkin/4%2F2?format=print");
assert.equal(registerCsvPath("es", "2027-06-12"), "/api/v1/p/stay-booking/admin/exports/checkin.csv?preset=es&date=2027-06-12");

same(guestLines({ no: 1, name: "Marta Lindqvist", nationality: "Sweden", birth_date: "1988-03-04", fields: [{ label: "Document number", value: "•••••4821" }] }),
  ["Guest 1: Marta Lindqvist · Sweden · 1988-03-04", "Document number: •••••4821"]);
same(guestLines({ no: 2, deleted: true, name: "x" }), ["Guest 2: ID details deleted"]);
same(guestLines({ no: 3, name: "Jonas Berg", note: "Document goes to the desk", fields: [] }),
  ["Guest 3: Jonas Berg", "Document goes to the desk"]);
console.log("checkin_test ok");
