// Calendar tab: months x resources, with hold, extend, release, close, reopen
// and queue, the private calendar links and the refund of a payment for a lost
// date. The pure helpers at the top are tested in calendar_test.js; the screen
// below uses the helpers of app.js (el, api, run, say, button, ...) when called.
// Text is set with textContent or value, never as markup.

const CAL = {
  tab: "Calendar", prev: "Previous month", next: "Next month", today: "This month",
  ending: (n) => (n === 1 ? "1 hold ends this week" : `${n} holds end this week`),
  free: "free", covered: "covered", booked: "booked", closed: "closed", held: "held",
  waiting: (n) => `+${n} waiting`, daysShort: (d) => `${d}d`,
  coversLine: (names) => `Covers: ${names.length ? names.join(", ") : "none"}`,
  coversHint: "Change in Settings (covers).",
  day: "Day", noResources: "No resources yet. Publish an entry of the resource type first.",
  picked: (res, day) => `${res} on ${day}`,
  request: "Request", pickRequest: "Pick a request", noRequests: "No open requests to hold a date for.",
  hold: "Hold this date", close: "Close this date", reopen: "Reopen", release: "Release", releaseArmed: "Confirm release",
  releaseHint: "Click Confirm release to free this date.", extend: "Extend", extendDays: "Days", queueAdd: "Add to queue",
  queueRemove: "Remove", queueTitle: "Waiting", heldBy: (name, ref) => [name, ref].filter(Boolean).join(" · "),
  coveredBy: "Held through another resource.", label: "Label (not stored)",
  done: "Done.", taken: "That date is not free any more.",
  feeds: "Calendar links", feedAll: "All resources", newLink: "New link", replaceLink: "Replace link",
  feedNote: "The link shows customer names. Anyone with it can read the calendar. A new link stops the old one.",
  linkOnce: "Copy this link now. It is not shown again.", copyLink: "Copy link", copied: "Copied.", selected: "Selected. Press Ctrl+C to copy.",
  lost: "Paid for a date that was not free", refund: "Refund", refundArmed: "Confirm refund",
  refundHint: "Click Confirm refund to return the whole deposit through Stripe.", refunded: "refunded", refundDone: "Refunded.",
};

const MONTH_RE = /^(\d{4})-(\d{2})$/;

// monthDays lists the days of "YYYY-MM" as "YYYY-MM-DD".
function monthDays(month) {
  const m = MONTH_RE.exec(month || "");
  if (!m) return [];
  const y = Number(m[1]);
  const mo = Number(m[2]);
  if (mo < 1 || mo > 12) return [];
  const n = new Date(Date.UTC(y, mo, 0)).getUTCDate();
  return Array.from({ length: n }, (_, i) => `${m[1]}-${m[2]}-${String(i + 1).padStart(2, "0")}`);
}

// shiftMonth moves "YYYY-MM" by delta months.
function shiftMonth(month, delta) {
  const m = MONTH_RE.exec(month || "");
  if (!m) return month;
  const d = new Date(Date.UTC(Number(m[1]), Number(m[2]) - 1 + delta, 1));
  return `${d.getUTCFullYear()}-${String(d.getUTCMonth() + 1).padStart(2, "0")}`;
}

// daysLeft is the whole days until an ISO time, rounded up, never below 0.
function daysLeft(iso, nowMs = Date.now()) {
  const t = new Date(iso).getTime();
  if (Number.isNaN(t)) return 0;
  return Math.max(0, Math.ceil((t - nowMs) / 86400000));
}

// cellLabel is the text of one calendar cell: a name with the days left of a
// hold and the people waiting, "booked", "closed" or "covered"; "" when free.
function cellLabel(cell) {
  if (!cell) return "";
  const waiting = cell.queue > 0 ? ` ${CAL.waiting(cell.queue)}` : "";
  switch (cell.state) {
    case "held": {
      const left = cell.days_left === null || cell.days_left === undefined ? "" : ` ${CAL.daysShort(cell.days_left)}`;
      return `${cell.name || CAL.held}${left}${waiting}`;
    }
    case "booked": return `${cell.name || CAL.booked} (${CAL.booked})${waiting}`;
    case "closed": return CAL.closed;
    case "covered": return CAL.covered;
    default: return "";
  }
}

// cellIndex maps "resource|date" to the cell.
function cellIndex(cells) {
  const out = new Map();
  for (const c of cells || []) out.set(`${c.resource}|${c.date}`, c);
  return out;
}

// queueFor lists the queue entries of one resource and day.
function queueFor(queue, resource, date) {
  return (queue || []).filter((q) => q.resource === resource && q.date === date);
}

// holdBody, closeBody and queueBody are the request bodies of the routes.
function holdBody(resource, date, requestId) { return { resource, date, request_id: Number(requestId) }; }
function closeBody(resource, date, label) { return { resource, date, label: label || "" }; }

// ---- Screen

const cal = { month: "", data: null, pick: null, requests: null, link: null };

async function openCalendar() {
  show("calendar");
  const data = await run(() => api("GET", "/admin/calendar", null, cal.month ? { month: cal.month } : undefined));
  if (!data) return;
  cal.data = data;
  cal.month = data.month;
  renderCalendar();
}

function calReload() {
  say("");
  return openCalendar();
}

// calAct posts, shows the failure or the done note, and redraws.
async function calAct(path, body, doneText) {
  try {
    await api("POST", path, body);
    say(doneText || CAL.done);
  } catch (e) {
    say(e.status === 409 ? CAL.taken : e.message, true);
  }
  const keep = cal.pick;
  await openCalendar();
  cal.pick = keep;
  renderCalendar();
}

function renderCalendar() {
  const d = cal.data;
  const root = $("#panel-calendar");
  const out = [];
  out.push(el("div", { className: "row between" },
    el("div", { className: "row" },
      button(CAL.prev, () => { cal.month = shiftMonth(cal.month, -1); cal.pick = null; calReload(); }),
      el("b", { textContent: cal.month }),
      button(CAL.next, () => { cal.month = shiftMonth(cal.month, 1); cal.pick = null; calReload(); })),
    p(CAL.ending(d.ending_this_week), "muted")));
  if (d.resources.length === 0) {
    out.push(p(CAL.noResources, "muted"));
  } else {
    out.push(calGrid(d));
    out.push(...d.resources.map((r) => p(`${r.name}. ${CAL.coversLine(r.covers)} ${CAL.coversHint}`, "muted small")));
    if (cal.pick) out.push(calPanel(d));
  }
  out.push(...calLost(d), calFeeds(d));
  root.replaceChildren(...out);
}

function calGrid(d) {
  const index = cellIndex(d.cells);
  const head = el("tr", {}, th(CAL.day), ...d.resources.map((r) => th(r.name)));
  const rows = monthDays(d.month).map((day) => el("tr", {}, td(day.slice(8)),
    ...d.resources.map((r) => {
      const c = index.get(`${r.slug}|${day}`);
      const cell = td(cellLabel(c), `cal-cell cal-${c ? c.state : "free"}`);
      const picked = cal.pick && cal.pick.resource === r.slug && cal.pick.date === day;
      cell.classList.toggle("picked", Boolean(picked));
      cell.addEventListener("click", () => { cal.pick = { resource: r.slug, date: day }; renderCalendar(); });
      return cell;
    })));
  return el("div", { className: "table-scroll" }, el("table", { className: "cal" }, el("thead", {}, head), el("tbody", {}, ...rows)));
}

// calPanel is the form under the grid for the picked resource and day.
function calPanel(d) {
  const { resource, date } = cal.pick;
  const cell = cellIndex(d.cells).get(`${resource}|${date}`);
  const res = d.resources.find((r) => r.slug === resource);
  const box = el("div", { className: "panel-box" }, el("b", { textContent: CAL.picked(res ? res.name : resource, date) }));
  if (!cell) {
    box.append(...calFreeForm(resource, date));
  } else if (cell.state === "held") {
    box.append(p(CAL.heldBy(cell.name, cell.ref), "muted"), ...calHeldForm(cell));
  } else if (cell.state === "booked") {
    box.append(p(CAL.heldBy(cell.name, cell.ref), "muted"));
  } else if (cell.state === "closed") {
    box.append(button(CAL.reopen, () => calAct(`/admin/dates/${cell.id}/reopen`, {})));
  } else {
    box.append(p(CAL.coveredBy, "muted"));
  }
  box.append(...calQueue(d, resource, date));
  return box;
}

async function calRequests() {
  if (cal.requests) return cal.requests;
  const lists = await Promise.all(["new", "quoted", "accepted"].map((s) => api("GET", "/admin/inbox", null, { status: s }).then((x) => x.items).catch(() => [])));
  cal.requests = lists.flat();
  return cal.requests;
}

// requestPicker is a select that fills itself with the open requests.
function requestPicker() {
  const sel = el("select", {}, el("option", { value: "", textContent: CAL.pickRequest }));
  calRequests().then((items) => {
    for (const r of items) sel.append(el("option", { value: String(r.id), textContent: `${who(r.name)} · ${r.service || ""}`.replace(/ · $/, "") }));
    if (items.length === 0) sel.title = CAL.noRequests;
  });
  return sel;
}

function calFreeForm(resource, date) {
  const sel = requestPicker();
  const label = el("input", { type: "text", maxLength: 80, placeholder: CAL.label });
  return [
    el("div", { className: "row" }, labelled(CAL.request, sel),
      button(CAL.hold, () => { if (sel.value) calAct("/admin/dates/hold", holdBody(resource, date, sel.value)); else say(CAL.pickRequest, true); })),
    el("div", { className: "row" }, label, button(CAL.close, () => calAct("/admin/dates/close", closeBody(resource, date, label.value)))),
  ];
}

function calHeldForm(cell) {
  const days = el("input", { type: "number", min: 1, max: 90, className: "short", value: "7" });
  return [el("div", { className: "row" },
    labelled(CAL.extendDays, days),
    button(CAL.extend, () => calAct(`/admin/dates/${cell.id}/extend`, { days: Number(days.value) })),
    confirmButton(CAL.release, CAL.releaseArmed, CAL.releaseHint, () => calAct(`/admin/dates/${cell.id}/release`, {})))];
}

function calQueue(d, resource, date) {
  const rows = queueFor(d.queue, resource, date);
  const out = [];
  if (rows.length) {
    out.push(el("b", { textContent: CAL.queueTitle }));
    out.push(el("ul", { className: "notes" }, ...rows.map((q) => el("li", {},
      `${q.position}. ${CAL.heldBy(q.name, q.ref)} `, button(CAL.queueRemove, () => calAct(`/admin/queue/${q.id}/remove`, {}))))));
  }
  const sel = requestPicker();
  out.push(el("div", { className: "row" }, labelled(CAL.request, sel),
    button(CAL.queueAdd, () => { if (sel.value) calAct("/admin/queue", holdBody(resource, date, sel.value)); else say(CAL.pickRequest, true); })));
  return out;
}

function calLost(d) {
  if (!d.lost_dates || d.lost_dates.length === 0) return [];
  return [el("h3", { textContent: CAL.lost }), ...d.lost_dates.map((l) => {
    const row = el("div", { className: "row" }, `${l.ref} · ${who(l.name)} · ${formatMoney(l.amount_minor, l.currency)}`);
    if (l.refunded) row.append(el("span", { className: "muted", textContent: CAL.refunded }));
    else row.append(confirmButton(CAL.refund, CAL.refundArmed, CAL.refundHint, () => calAct(`/admin/payments/${l.id}/refund`, {}, CAL.refundDone)));
    return row;
  })];
}

function calFeeds(d) {
  const box = el("div", { className: "panel-box" }, el("b", { textContent: CAL.feeds }), p(CAL.feedNote, "muted small"));
  const names = new Map(d.resources.map((r) => [r.slug, r.name]));
  for (const f of d.feeds) {
    const row = el("div", { className: "row" }, el("span", { textContent: f.resource ? names.get(f.resource) || f.resource : CAL.feedAll }));
    row.append(button(f.has_token ? CAL.replaceLink : CAL.newLink, () => calRotate(f.resource)));
    box.append(row);
    if (cal.link && cal.link.resource === f.resource) {
      const field = copyField(cal.link.url);
      box.append(p(CAL.linkOnce, "muted small"), el("div", { className: "row" }, field, button(CAL.copyLink, () => calCopy(cal.link.url, field))));
    }
  }
  return box;
}

async function calRotate(resource) {
  const r = await run(() => api("POST", "/admin/cal/rotate", { resource }));
  if (!r) return;
  cal.link = { resource, url: r.url };
  await openCalendar();
}

async function calCopy(text, field) {
  try {
    await navigator.clipboard.writeText(text);
    say(CAL.copied);
  } catch {
    field.select();
    say(CAL.selected);
  }
}

if (typeof module !== "undefined") {
  module.exports = { CAL, monthDays, shiftMonth, daysLeft, cellLabel, cellIndex, queueFor, holdBody, closeBody };
}
