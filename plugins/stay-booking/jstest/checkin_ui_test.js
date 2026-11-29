// Run with: node jstest/checkin_ui_test.js
// Tests the pure helpers of ui/checkin.js. Lives outside ui/ because
// everything under ui/ is served.
"use strict";
const assert = require("node:assert/strict");
const { statusLabel, printPath, exportPath, guestLines, cardModel } = require("../ui/checkin.js");

assert.equal(statusLabel("done"), "Done");
assert.equal(statusLabel("partial"), "Started");
assert.equal(statusLabel("none"), "None");
assert.equal(statusLabel("weird"), "None");

assert.equal(printPath("42"), "/api/v1/p/stay-booking/admin/checkin/42?format=print");
assert.equal(printPath("4/2"), "/api/v1/p/stay-booking/admin/checkin/4%2F2?format=print");
assert.equal(exportPath("2027-06-12", "es"), "/api/v1/p/stay-booking/admin/exports/checkin.csv?date=2027-06-12&preset=es");
assert.equal(exportPath("2027-06-12", "a&b"), "/api/v1/p/stay-booking/admin/exports/checkin.csv?date=2027-06-12&preset=a%26b");

assert.deepEqual(guestLines({ no: 1, name: "Marta Lindqvist", nationality: "Sweden", birth_date: "1988-03-04", fields: [{ label: "Document number", value: "•••••4821" }] }),
  ["Guest 1: Marta Lindqvist · Sweden · 1988-03-04", "Document number: •••••4821"]);
assert.deepEqual(guestLines({ no: 2, deleted: true, name: "x" }), ["Guest 2: ID details deleted"]);
assert.deepEqual(guestLines({ no: 3, name: "Jonas Berg", note: "Document goes to the desk", fields: [] }),
  ["Guest 3: Jonas Berg", "Document goes to the desk"]);

const m = cardModel({ code: "CA-4K7Q", status: "done", stay: "Sat 12 to Tue 15 Jun", nights: 3, room: "Courtyard Double", arrival_time: "18:00",
  signed_name: "Marta Lindqvist", deletes_on: "2027-07-16", qr: "data:image/png;base64,AAAA",
  guests: [{ no: 1, name: "Marta", fields: [{ label: "Document number", value: "•••••4821" }] }] });
assert.equal(m.title, "CA-4K7Q · Done");
assert.equal(m.stay, "Sat 12 to Tue 15 Jun · 3 nights · Courtyard Double · arrives ~18:00");
assert.equal(m.sign, "Signed: Marta Lindqvist");
assert.equal(m.retention, "ID details are deleted automatically on 2027-07-16");
assert.equal(m.canReveal, true);
assert.equal(m.qr, "data:image/png;base64,AAAA");
// Only a PNG data address is ever used as an image source.
assert.equal(cardModel({ code: "X", qr: "https://evil.example/x.png", guests: [] }).qr, "");
assert.equal(cardModel({ code: "X", guests: [] }).canReveal, false);
assert.equal(cardModel({ code: "X", id_deleted_at: "2027-07-16", guests: [] }).retention, "ID details deleted on 2027-07-16");
console.log("checkin_ui_test ok");
