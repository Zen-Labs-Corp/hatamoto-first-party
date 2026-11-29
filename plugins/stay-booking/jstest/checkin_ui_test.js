// Run with: node jstest/checkin_ui_test.js
// Tests the pure helpers of ui/checkin.js. Lives outside ui/ because
// everything under ui/ is served.
"use strict";
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const ui = (f) => fs.readFileSync(path.join(__dirname, "..", "ui", f), "utf8");
const { statusLabel, cardPath, printQuery, exportPath, exportQuery, printParts, guestLines, cardModel, registerNotice, failText } = require("../ui/checkin.js");

assert.equal(statusLabel("done"), "Done");
assert.equal(statusLabel("partial"), "Started");
assert.equal(statusLabel("none"), "None");
assert.equal(statusLabel("weird"), "None");

// Both go through the bridge, as plugin routes: not as /api/v1 addresses, which
// answer 401 to the admin session.
assert.equal(cardPath("42"), "/admin/checkin/42");
assert.equal(cardPath("4/2"), "/admin/checkin/4%2F2");
assert.deepEqual(printQuery, { format: "print" });
assert.equal(exportPath, "/admin/exports/checkin.csv");
assert.deepEqual(exportQuery("2027-06-12", "es"), { date: "2027-06-12", preset: "es" });
assert.ok(!/\/api\/v1/.test(cardPath("1") + exportPath));

// printParts keeps text and a few plain elements of <main> and drops the rest.
const text = (t) => ({ nodeType: 3, textContent: t });
const elem = (tagName, kids, cls) => ({ nodeType: 1, tagName, childNodes: kids, getAttribute: (n) => (n === "class" ? cls || null : null) });
const main = elem("MAIN", [
  elem("H1", [text("Registration card CA-1")]),
  elem("SCRIPT", [text("alert(1)")]),
  elem("DIV", [elem("P", [elem("STRONG", [text("Guest 1")]), text(" Marta")])], "guest"),
  elem("IMG", []),
]);
const parts = printParts({ querySelector: (sel) => (sel === "main" ? main : null) });
assert.deepEqual(parts, [
  { tag: "H1", kids: [{ tag: "#text", kids: "Registration card CA-1", cls: "" }], cls: "" },
  { tag: "DIV", kids: [{ tag: "P", kids: [{ tag: "STRONG", kids: [{ tag: "#text", kids: "Guest 1", cls: "" }], cls: "" }, { tag: "#text", kids: " Marta", cls: "" }], cls: "" }], cls: "guest" },
]);
assert.deepEqual(printParts({ querySelector: () => null }), []);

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
// The register notice names its day, and a day change clears the box and the print view.
assert.match(registerNotice("2027-06-12"), /^Register for 2027-06-12 ready\./);
const load = ui("checkin.js").split("const loadArrivals")[1].split("open = ")[0];
assert.ok(/#ck-csv"\)\.value = ""/.test(load) && /#ck-csv"\)\.hidden = true/.test(load) && /closePrint\(\)/.test(load));

// A failed reply shows the server's own message, else the status.
assert.equal(failText({ status: 413, body: '{"error":"too many guests for one file: choose another date"}' }), "too many guests for one file: choose another date");
assert.equal(failText({ status: 400, body: "not json" }), "HTTP 400");
assert.equal(failText({ status: 500, body: '{"error":42}' }), "HTTP 500");
assert.equal(failText({ status: 502 }), "HTTP 502");

// The admin frame is sandboxed without allow-modals: window.print() is a silent
// no-op there, so the page must not call it or promise a dialog.
assert.ok(!/window\.print\s*\(/.test(ui("checkin.js")));
assert.ok(/Printable card/.test(ui("index.html")));
assert.ok(!/dialog/i.test(ui("index.html")));
console.log("checkin_ui_test ok");
