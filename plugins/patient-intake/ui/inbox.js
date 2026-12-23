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

// reviewedLine is the line under the answers about who reviewed the form.
function reviewedLine(by, at) {
  return by ? INBOX_STRINGS.reviewedBy(by, String(at || "").slice(0, 10)) : "";
}

// openResponse opens one response into the detail box: logged by the plugin, nothing kept after the tab changes.
async function openResponse(id, detail) {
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
  actions.append(mark);
  box.append(actions, reviewed, text(INBOX_STRINGS.opened(whoLabel(res.user_id, res.user_id), res.opened_text), "muted"));
  detail.replaceChildren(box);
}

if (typeof module !== "undefined") module.exports = { dayShift, dayTitle, statusText, bornText, INBOX_STRINGS };
