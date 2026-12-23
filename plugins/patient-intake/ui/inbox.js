"use strict";
// Inbox tab: the forms of one day, opening one (logged by the plugin), mark reviewed.
// Text only via textContent. Uses el, call, run, say, text, button and STRINGS helpers
// from app.js and askAccessButton, whoLabel from readers.js (classic scripts share names).
const INBOX_STRINGS = {
  count: (n) => `${n} ${n === 1 ? "appointment" : "appointments"} with a form`, none: "No forms for this day.",
  time: "Time", person: "Person", form: "Form", status: "Status", open: "Open", noAppt: "no appointment", under: (n) => `(under ${n})`,
  done: "done", started: "started", reviewed: "reviewed", noChanges: "no changes", flags: (n) => `${n} ${n === 1 ? "flag" : "flags"}`,
  markReviewed: "Mark reviewed", reviewedBy: (who, when) => `Reviewed by ${who} ${when}`, born: "born", booking: "booking",
  opened: (who, at) => `Opened by ${who} at ${at}. Every open is logged; the log never holds answers.`, unreadable: "Some answers could not be opened.",
  print: "Print layout", printHint: "Print this page from the browser menu.", exportPerson: "Export person",
  exportHint: "Copy it (Ctrl+C). Nothing is downloaded or sent.", erasePerson: "Erase person", eraseArmed: "Confirm erase",
  eraseTick: "I have checked our own duty to keep records for this person. The plugin cannot judge it.",
  eraseHint: "Click Confirm erase to erase this person and their answers. This cannot be undone.",
  erased: "Erased. The access log keeps that it happened, not what was kept.",
  prev: "Previous day", next: "Next day", consents: "Consents",
};

const WEEKDAYS = ["Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"];
const MONTHS = ["January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"];

// inboxDay is the day the tab shows, YYYY-MM-DD; "" is today (the plugin knows the zone).
let inboxDay = "";

// utcDate parses YYYY-MM-DD as that date at UTC midnight.
function utcDate(day) {
  const [y, m, d] = day.split("-").map(Number);
  return new Date(Date.UTC(y, m - 1, d));
}

// dayShift returns YYYY-MM-DD n days from day (UTC date arithmetic on the string).
function dayShift(day, n) {
  const d = utcDate(day);
  d.setUTCDate(d.getUTCDate() + n);
  return d.toISOString().slice(0, 10);
}

// dayTitle: "Thursday 14 January" for "2027-01-14".
function dayTitle(day) {
  const d = utcDate(day);
  return `${WEEKDAYS[d.getUTCDay()]} ${d.getUTCDate()} ${MONTHS[d.getUTCMonth()]}`;
}

// statusText: kind unchanged -> "no changes"; started -> "started"; flags > 0 (key present) -> "2 flags"; reviewed -> "reviewed"; else "done".
function statusText(row) {
  if (row.kind === "unchanged") return INBOX_STRINGS.noChanges;
  if (row.status === "started") return INBOX_STRINGS.started;
  if (typeof row.flags === "number" && row.flags > 0) return INBOX_STRINGS.flags(row.flags);
  if (row.status === "reviewed") return INBOX_STRINGS.reviewed;
  return INBOX_STRINGS.done;
}

// bornText: "1988-03-04" -> "04/03/1988" (the mock's order); "" stays "".
function bornText(iso) {
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(iso || "");
  return m ? `${m[3]}/${m[2]}/${m[1]}` : "";
}

// openInbox shows the forms of one day (today when day is omitted).
// Times come from the plugin in the site zone; the page never formats zones itself.
async function openInbox(day) {
  closePrint();
  if (day !== undefined) inboxDay = day;
  const panel = $("#panel-inbox");
  const res = await run(() => call("GET", "/admin/inbox", null, inboxDay ? { day: inboxDay } : {}));
  if (!res) return;
  inboxDay = res.day;
  const rows = res.responses || [];
  const head = el("div", { className: "row between" },
    button("<", () => openInbox(dayShift(res.day, -1)), { title: INBOX_STRINGS.prev }),
    el("h2", { textContent: dayTitle(res.day) }),
    button(">", () => openInbox(dayShift(res.day, 1)), { title: INBOX_STRINGS.next }));
  const detail = el("div", { id: "inbox-detail", className: "stack" });
  const body = [head];
  if (!rows.length) {
    body.push(text(INBOX_STRINGS.none, "muted"));
  } else {
    body.push(text(INBOX_STRINGS.count(rows.length), "muted"));
    const table = el("table", { className: "table" },
      el("tr", {}, ...[INBOX_STRINGS.time, INBOX_STRINGS.person, INBOX_STRINGS.form, INBOX_STRINGS.status, ""].map((h) => el("th", { textContent: h }))));
    for (const row of rows) {
      const who = row.guardian ? `${row.name} ${INBOX_STRINGS.under(res.guardian_age)}` : row.name;
      const when = row.no_appointment ? `${row.time} (${INBOX_STRINGS.noAppt})` : row.time;
      const cells = [when, who, row.form, statusText(row)].map((v) => el("td", { textContent: v }));
      const act = el("td");
      if (row.status !== "started") act.append(button(INBOX_STRINGS.open, () => run(() => openResponse(row.id, detail))));
      table.append(el("tr", {}, ...cells, act));
    }
    body.push(table);
  }
  body.push(detail);
  panel.replaceChildren(...body);
}

// printParts picks what the print view shows out of the page the plugin sends:
// the elements of its <main>, as plain elements without scripts, styles,
// links or attributes other than a class, so nothing in it can run.
function printParts(doc) {
  const keep = new Set(["H1", "H2", "P", "DIV", "STRONG", "SPAN"]);
  const walk = (node, make) => {
    const out = [];
    for (const n of node.childNodes) {
      if (n.nodeType === 3) out.push(make("#text", n.textContent, ""));
      else if (n.nodeType === 1 && keep.has(n.tagName)) out.push(make(n.tagName, walk(n, make), n.getAttribute("class") || ""));
    }
    return out;
  };
  const main = doc.querySelector("main");
  return main ? walk(main, (tag, kids, cls) => ({ tag, kids, cls })) : [];
}

// exportBoxes returns the two texts of the export box: the readable text, then the JSON.
function exportBoxes(res) {
  return [res.text, JSON.stringify(res.export, null, 2)];
}

// toNode builds a DOM node from a printParts entry.
function toNode(p) {
  return p.tag === "#text" ? document.createTextNode(p.kids)
    : el(p.tag.toLowerCase(), p.cls ? { className: p.cls } : {}, ...p.kids.map(toNode));
}

// closePrint hides the print view and empties it, so it never holds an answer longer than needed.
function closePrint() {
  $("#pti-printbody").replaceChildren();
  $("#pti-printview").hidden = true;
  document.body.classList.remove("printing");
}

// showPrint fetches the print page through the bridge and shows it in the page.
// The frame is sandboxed without allow-modals, so the owner prints from the browser menu.
async function showPrint(id) {
  const r = await hatamoto.route("GET", `/admin/responses/${encodeURIComponent(id)}/print`);
  if (r.status >= 400) throw new Error(`HTTP ${r.status}`);
  const parts = printParts(new DOMParser().parseFromString(r.body || "", "text/html"));
  $("#pti-printbody").replaceChildren(...parts.map(toNode));
  $("#pti-printview").hidden = false;
  document.body.classList.add("printing");
  $("#pti-printview").scrollIntoView();
}

// showExport fetches everything kept about a person into two boxes to copy.
async function showExport(person, out) {
  const res = await call("GET", `/admin/people/${encodeURIComponent(person)}/export`);
  const boxes = exportBoxes(res).map((v) => el("textarea", { className: "wide copybox", readOnly: true, value: v }));
  out.replaceChildren(text(INBOX_STRINGS.exportHint, "muted"), ...boxes);
}

// eraseControls is the tick and the guarded erase button for a person.
function eraseControls(person) {
  const tick = el("input", { type: "checkbox" });
  const erase = confirmButton(INBOX_STRINGS.erasePerson, INBOX_STRINGS.eraseArmed, INBOX_STRINGS.eraseHint, () => run(async () => {
    if (!tick.checked) return;
    await call("POST", `/admin/people/${encodeURIComponent(person)}/erase`, { duty_checked: true });
    say(INBOX_STRINGS.erased);
    await openInbox();
  }));
  erase.disabled = true;
  tick.addEventListener("change", () => { erase.disabled = !tick.checked; });
  return [el("label", {}, tick, ` ${INBOX_STRINGS.eraseTick}`), erase];
}

// reviewedLine is the line under the answers about who reviewed the form.
function reviewedLine(by, at) {
  return by ? INBOX_STRINGS.reviewedBy(by, String(at || "").slice(0, 10)) : "";
}

// openResponse opens one response into the detail box: logged by the plugin, nothing kept after the tab changes.
async function openResponse(id, detail) {
  closePrint();
  let res;
  try {
    res = await call("GET", `/admin/responses/${encodeURIComponent(id)}`);
  } catch (e) {
    if (e.status === 403 && e.data && e.data.ask) {
      detail.replaceChildren(el("div", { className: "box stack" }, text(READER_STRINGS.notReader), el("div", { className: "row" }, askAccessButton())));
      return;
    }
    throw e;
  }
  const born = bornText(res.birth_date);
  const headParts = [res.name, born ? `${INBOX_STRINGS.born} ${born}` : "", res.appointment_text, res.booking_ref ? `${INBOX_STRINGS.booking} ${res.booking_ref}` : ""].filter(Boolean);
  const box = el("div", { className: "box stack" }, el("h3", { textContent: headParts.join(DOT) }));
  if (res.unreadable) box.append(text(INBOX_STRINGS.unreadable, "warn"));
  for (const step of res.steps || []) {
    box.append(el("h4", { textContent: step.title }));
    const dl = el("dl", { className: "fields" });
    for (const a of step.answers || []) {
      const cls = a.flagged ? "flag" : "";
      dl.append(el("dt", { textContent: a.label, className: cls }), el("dd", { textContent: a.value, className: cls }));
    }
    box.append(dl);
  }
  if ((res.consents || []).length) {
    box.append(text(`${INBOX_STRINGS.consents}: ${res.consents.map((c) => c.title).join(", ")}`));
  }
  const reviewed = text(reviewedLine(res.reviewed_by, res.reviewed_at), "muted");
  const actions = el("div", { id: "inbox-actions", className: "row" });
  const mark = button(INBOX_STRINGS.markReviewed, () => run(async () => {
    const r = await call("POST", `/admin/responses/${encodeURIComponent(id)}/reviewed`);
    reviewed.textContent = reviewedLine(r.reviewed_by, r.reviewed_at);
  }));
  actions.append(mark, button(INBOX_STRINGS.print, () => run(() => showPrint(id))));
  const out = el("div", { className: "stack" });
  if (canWrite(state.status)) {
    actions.append(button(INBOX_STRINGS.exportPerson, () => run(() => showExport(res.person, out))));
    box.append(el("div", { className: "row" }, ...eraseControls(res.person)));
  }
  box.append(actions, out, reviewed, text(INBOX_STRINGS.opened(whoLabel(res.user_id, res.user_id), res.opened_text), "muted"));
  detail.replaceChildren(box);
}

if (typeof module !== "undefined") module.exports = { closePrint, openResponse, printParts, exportBoxes, dayShift, dayTitle, statusText, bornText, INBOX_STRINGS };
