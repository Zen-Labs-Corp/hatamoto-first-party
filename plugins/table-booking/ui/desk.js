// Today and Guests: the front-of-house screen. Loaded after app.js, which owns
// the shared helpers ($, el, say, api, button, confirmButton, state, moneyText,
// showTab); every name added here starts with desk or DESK, except openToday
// and openGuests. Text is set with textContent or value, never as markup, and
// there are no inline styles or scripts.
const DESK = {
  today: "Today", guests: "Guests", dateLabel: "Date", noService: "No sitting on this day.", closed: "Closed",
  kpi: (s) => [`${s.covers} covers booked`, `${s.bookings} bookings`, `${s.walkin_seats} walk-in seats held`,
    `${s.notes} notes to read`, `${s.spaces_held} ${s.spaces_held === 1 ? "space" : "spaces"} held`].join(" | "),
  pace: (n) => (n > 0 ? `Covers per 15 minutes (pacing limit ${n})` : "Covers per 15 minutes"),
  tableCol: "Table", heldBar: (space) => `Held: ${space}`, blockBar: (reason) => `Blocked${reason ? ": " + reason : ""}`,
  allHeld: (space) => `Every area is held for a private booking (${space}). Release it in Private dining.`,
  phone: "+ Phone booking", walkin: "+ Walk-in", closeService: "Close a service", block: "Block tables", print: "Print the list",
  giftcard: "Gift card", printHint: "Press Ctrl+P (Cmd+P on a Mac) to print. One page per sitting.", printBack: "Back to Today",
  colTime: "Time", colGuest: "Guest", colCovers: "Covers", colTable: "Table", colNotes: "Notes", colStatus: "Status",
  empty: "No bookings in this sitting.", more: "Only the first 300 bookings of the day are shown.",
  noName: "Guest", ordinal: (n) => `${n}${[, "st", "nd", "rd"][n % 10 > 3 || Math.floor(n / 10) === 1 ? 0 : n % 10] || "th"} visit`,
  noShows: (n) => `${n} no-show${n === 1 ? "" : "s"}`, cardSaved: "card saved",
  status: { confirmed: "Booked", seated: "Seated", left: "Left", no_show: "No-show" },
  seated: "Seated", left: "Left", noShow: "No-show", noShowArmed: "Confirm no-show",
  noShowHint: "Click Confirm no-show to mark the guest as not arrived.",
  charge: (fee) => `Charge ${fee}?`, chargeArmed: "Charge now", chargeHint: "Click Charge now to take the no-show fee from the saved card.",
  note: "Note", staffNote: "Staff note", dietNote: "Dietary note", dietError: "Dietary note cannot be shown", save: "Save", saved: "Saved.",
  moved: { seated: "Marked as seated.", left: "Marked as left." },
  outcome: { marked: "Marked as a no-show.", charged: "The fee was charged.", link_sent: "The bank asked for confirmation: the guest was emailed a payment link.",
    declined: "The card was declined.", already: "A fee was charged already or is in progress.", not_allowed: "This booking cannot be charged.",
    not_configured: "The Stripe keys are missing.", unavailable: "Stripe did not answer. Try again later." },
  form: { date: "Date", time: "Time", service: "Sitting", party: "Covers", table: "Table", anyTable: "Any table", name: "Name", phone: "Phone",
    email: "Email", occasion: "Occasion", notes: "Dietary note", staff: "Staff note", news: "Agreed to receive news", add: "Add booking",
    cancel: "Cancel", reason: "Reason", allServices: "Every sitting", closeDo: "Close", from: "From", to: "To", blockDo: "Block" },
  occasions: [["", "None"], ["birthday", "Birthday"], ["anniversary", "Anniversary"], ["business", "Business"], ["other", "Other"]],
  added: (ref) => `Booking added${ref ? " " + ref : ""}.`, closedDone: "Service closed for the day.", blocked: "Tables blocked.",
  errors: {
    area_held: "This area is held for a private booking. Release it in Private dining first.",
    unavailable: "No table is free for that time and party.", "bad request": "Check the fields and try again.",
    booked: "Some of those tables are booked in that time.", "unknown table": "Unknown table.", "not allowed": "Not allowed.",
    "Setup is unavailable right now.": "The desk is unavailable right now. Try again.",
  },
  guestSearch: "Find a guest by email or name", find: "Find", noGuests: "No guests found.", visits: "Visits", noShowsLabel: "No-shows",
  lastVisit: "Last visit", optIn: "Marketing opt-in", optInNone: "No", optInYes: (date, text) => `Yes, ${date}: ${text}`,
  guestNote: "Note about this guest", noteError: "The note cannot be shown.", history: "Bookings", back: "Back", queryShort: "Type at least 2 characters.",
  csvTitle: "Export bookings", csvFrom: "From", csvTo: "To", csvGo: "Export CSV", csvCopy: "Copy the text below into a file named bookings.csv.",
  csvTooLarge: "Too many bookings for one file. Narrow the dates.", csvBadDates: "Use dates in the form YYYY-MM-DD.",
};

const desk = { date: "", data: null, print: false, form: "", guests: { q: "", rows: null, detail: null }, csv: "" };

const deskOwner = () => Boolean(state.status && state.status.role === "owner");

// deskRun runs an action and shows a refusal with the fixed text of its code.
async function deskRun(fn) {
  try { return await fn(); } catch (e) { say(DESK.errors[e.message] || e.message, true); return undefined; }
}

// deskKpiText is the strip above a sitting.
function deskKpiText(svc) { return DESK.kpi(svc); }

// deskCsvPath is the route and query of the owner's export, null for dates
// that are not YYYY-MM-DD.
function deskCsvPath(from, to) {
  const ok = (d) => /^\d{4}-\d{2}-\d{2}$/.test(d);
  return ok(from) && ok(to) ? { path: "/admin/exports/bookings.csv", query: { from, to } } : null;
}

const deskMinutes = (t) => Number(t.slice(0, 2)) * 60 + Number(t.slice(3, 5));
const deskClock = (m) => `${String(Math.floor(m / 60) % 24).padStart(2, "0")}:${String(m % 60).padStart(2, "0")}`;

// deskHeldFor is the private-space hold that covers a timeline row: by the
// area of its first table, or an all-areas hold.
function deskHeldFor(data, label) {
  const first = String(label).split("+")[0];
  const t = (data.tables || []).find((x) => x.label === first);
  const hold = (data.held || []).find((h) => h.area_id === 0 || (t && h.area === t.area));
  return hold ? hold.space_name : (data.held && data.held[0] ? data.held[0].space_name : "");
}

// deskPickableTables are the tables the phone and walk-in form may offer: a
// table of a held area is never one of them.
function deskPickableTables(data) { return (data.tables || []).filter((t) => !t.held); }

// deskTimelineRows turns the rows of one sitting into table rows of 15 minute
// columns: {times, rows: [{label, seats, segments: [{kind, span, text, id}]}]}.
// A segment is a gap, a booking, a block or the one bar of a held area. A
// combination row keeps its joined label (T2+T3).
function deskTimelineRows(svc, data) {
  const spans = [];
  for (const r of svc.rows) {
    for (const b of r.bookings) spans.push([deskMinutes(b.from), deskMinutes(b.to)]);
    for (const b of r.blocks) spans.push([deskMinutes(b.from), deskMinutes(b.to)]);
  }
  for (const c of svc.cells) spans.push([deskMinutes(c.time), deskMinutes(c.time) + 15]);
  if (!spans.length) spans.push([deskMinutes(svc.first), deskMinutes(svc.first) + 60]);
  const start = Math.floor(Math.min(...spans.map((s) => s[0])) / 15) * 15;
  const end = Math.max(Math.ceil(Math.max(...spans.map((s) => s[1])) / 15) * 15, start + 15);
  const cols = (end - start) / 15;
  const times = [];
  for (let m = start; m < end; m += 15) times.push(deskClock(m));
  const rows = svc.rows.map((r) => {
    if (r.held) return { label: r.label, seats: r.seats, segments: [{ kind: "held", span: cols, text: DESK.heldBar(deskHeldFor(data, r.label)) }] };
    const bars = [
      ...r.bookings.map((b) => ({ kind: "booking", id: b.id, from: deskMinutes(b.from), to: deskMinutes(b.to), text: deskBarText(b) })),
      ...r.blocks.map((b) => ({ kind: "block", id: b.id, from: deskMinutes(b.from), to: deskMinutes(b.to), text: DESK.blockBar(b.reason) })),
    ].sort((a, b) => a.from - b.from);
    const segments = [];
    let at = start;
    for (const b of bars) {
      const from = Math.max(b.from, at);
      const to = Math.min(b.to, end);
      if (to <= from) continue;
      if (from > at) segments.push({ kind: "gap", span: (from - at) / 15 });
      segments.push({ kind: b.kind, id: b.id, span: Math.ceil((to - from) / 15), text: b.text });
      at = from + Math.ceil((to - from) / 15) * 15;
    }
    if (at < end) segments.push({ kind: "gap", span: (end - at) / 15 });
    return { label: r.label, seats: r.seats, segments };
  });
  return { times, rows };
}

function deskBarText(b) {
  const flags = (b.flags || []).map((f) => ({ occasion: "\u2605", diet: "\u26a0", note: "\u270e" }[f] || "")).join("");
  return `${b.name || DESK.noName} ${b.party}${flags ? " " + flags : ""}`;
}

function deskTimeline(svc, data) {
  const t = deskTimelineRows(svc, data);
  const head = el("tr", {}, el("th", { textContent: DESK.tableCol }), ...t.times.map((x) => el("th", { textContent: x })));
  const body = t.rows.map((r) => el("tr", {},
    el("th", { textContent: `${r.label} \u00b7 ${r.seats}` }),
    ...r.segments.map((s) => el("td", { colSpan: s.span, className: `tb-seg tb-${s.kind}`, textContent: s.text || "" }))));
  const box = el("div", { className: "tb-timeline", role: "region", tabIndex: 0 }, el("table", { className: "tb-grid" }, head, ...body));
  if (box.setAttribute) box.setAttribute("role", "region");
  return box;
}

function deskPace(svc) {
  const bars = svc.cells.map((c) => el("span", {
    className: svc.pace > 0 && c.arrivals > svc.pace ? "tb-cell over" : "tb-cell",
    textContent: `${c.time} ${c.arrivals}`,
  }));
  return el("div", { className: "tb-pace" }, el("p", { className: "muted", textContent: DESK.pace(svc.pace) }), el("div", { className: "tb-cells" }, ...bars));
}

function deskBookingNotes(b) {
  const parts = [];
  if (b.occasion) parts.push(`\u2605 ${b.occasion}`);
  if (b.diet) parts.push(`\u26a0 ${b.diet}`);
  else if (b.diet_error) parts.push(`\u26a0 ${DESK.dietError}`);
  if (b.staff_note) parts.push(b.staff_note);
  return parts.join(", ");
}

function deskStatusText(b) {
  const parts = [DESK.status[b.status] || b.status];
  if (b.status === "confirmed" && b.card_saved) parts.push(DESK.cardSaved);
  return parts.join(" \u00b7 ");
}

// deskActions are the buttons of one booking. Only an owner or an editor is
// here at all; the server decides what is allowed.
function deskActions(b, d) {
  const buttons = [];
  const lock = (on) => buttons.forEach((x) => { x.disabled = on; });
  const act = (path, body, text) => async () => {
    lock(true);
    try {
      const res = await deskRun(() => api("POST", path, body));
      if (res) {
        await deskRun(() => openToday(d.date));
        say(DESK.outcome[res.status] || text || "");
      }
    } finally { lock(false); }
  };
  if (b.status === "confirmed" || b.status === "no_show") buttons.push(button(DESK.seated, act(`/admin/bookings/${b.id}/seated`, null, DESK.moved.seated)));
  if (b.status === "seated") buttons.push(button(DESK.left, act(`/admin/bookings/${b.id}/left`, null, DESK.moved.left)));
  if (b.status === "confirmed") {
    buttons.push(confirmButton(DESK.noShow, DESK.noShowArmed, DESK.noShowHint, act(`/admin/bookings/${b.id}/no-show`, { charge: false })));
  }
  if (b.chargeable) {
    const fee = moneyText(b.fee_cents, d.currency, d.currency_exp);
    buttons.push(confirmButton(DESK.charge(fee), DESK.chargeArmed, DESK.chargeHint, act(`/admin/bookings/${b.id}/no-show`, { charge: true })));
  }
  if (b.status === "confirmed" || b.status === "seated") buttons.push(button(DESK.note, () => deskNoteForm(b, d)));
  return buttons;
}

// deskNoteForm edits the staff note and the dietary note of one booking in the
// notice-free box under its row. The dietary note is sent only when changed.
function deskNoteForm(b, d) {
  const staff = el("textarea", { name: "staff_note", maxLength: 300, value: b.staff_note || "" });
  const diet = el("textarea", { name: "notes", maxLength: 500, value: b.diet || "" });
  const box = el("div", { className: "tb-note-form", id: `desk-note-${b.id}` },
    el("label", {}, DESK.staffNote, staff), el("label", {}, DESK.dietNote, diet),
    button(DESK.save, async () => {
      const body = { staff_note: staff.value };
      if (diet.value !== (b.diet || "")) body.notes = diet.value;
      if (await deskRun(() => api("POST", `/admin/bookings/${b.id}/note`, body))) {
        await deskRun(() => openToday(d.date));
        say(DESK.saved);
      }
    }));
  const host = $(`#desk-slot-${b.id}`);
  if (host) host.replaceChildren(box);
}

function deskBookingCard(b, d) {
  const who = `${b.name || DESK.noName}${b.visits >= 2 ? " \u00b7 " + DESK.ordinal(b.visits + (b.status === "confirmed" ? 1 : 0)) : ""}${b.no_shows > 0 ? " \u00b7 " + DESK.noShows(b.no_shows) : ""}`;
  return el("li", { className: "tb-booking", id: `desk-row-${b.id}` },
    el("span", { className: "tb-time", textContent: b.time }),
    el("span", { className: "tb-guest", textContent: who }),
    el("span", { className: "tb-covers", textContent: String(b.party) }),
    el("span", { className: "tb-tables", textContent: (b.tables || []).join("+") || "-" }),
    el("span", { className: "tb-notes", textContent: deskBookingNotes(b) || "-" }),
    el("span", { className: "tb-status", textContent: deskStatusText(b) }),
    el("span", { className: "tb-actions" }, ...deskActions(b, d)),
    el("div", { className: "tb-slot", id: `desk-slot-${b.id}` }));
}

function deskSitting(svc, d) {
  const kids = [el("h2", { textContent: `${svc.name}${svc.closed ? ` (${DESK.closed}${svc.closed_reason ? ": " + svc.closed_reason : ""})` : ` ${svc.first}\u2013${svc.last}`}` })];
  kids.push(el("p", { className: "tb-kpis", textContent: deskKpiText(svc) }));
  if (!svc.closed) {
    kids.push(deskPace(svc), deskTimeline(svc, d));
  }
  kids.push(svc.list.length
    ? el("ul", { className: "tb-list" }, ...svc.list.map((b) => deskBookingCard(b, d)))
    : el("p", { className: "muted", textContent: DESK.empty }));
  return el("section", { className: "tb-sitting" }, ...kids);
}

function deskToolbar(d) {
  const bar = [
    button(DESK.phone, () => deskOpenForm("phone"), { id: "desk-phone" }),
    button(DESK.walkin, () => deskOpenForm("walk_in"), { id: "desk-walkin" }),
    button(DESK.closeService, () => deskOpenForm("close"), { id: "desk-close" }),
    button(DESK.block, () => deskOpenForm("block"), { id: "desk-block" }),
    button(DESK.print, () => deskPrint(true), { id: "desk-print" }),
    button(DESK.giftcard, () => showTab("giftcards"), { id: "desk-gift" }),
  ];
  return el("div", { className: "tb-toolbar" }, ...bar);
}

// deskPrint switches the page to the list-only view the browser prints. The
// admin frame may not open the print dialog, so the hint says how.
function deskPrint(on) {
  desk.print = on;
  $("body").classList.toggle("tb-print-view", on);
  renderDeskToday();
  if (!on) return;
  say(DESK.printHint);
  try { window.print(); } catch { /* the sandbox may refuse: the hint covers it */ }
}

function renderDeskToday() {
  const d = desk.data;
  if (!d) return;
  const day = el("input", { type: "date", name: "date", value: d.date });
  day.addEventListener("change", () => deskRun(() => openToday(day.value)));
  const kids = [];
  if (desk.print) kids.push(el("div", { className: "tb-print-bar" }, button(DESK.printBack, () => deskPrint(false), { id: "desk-print-back" }), el("p", { textContent: DESK.printHint })));
  kids.push(el("label", { className: "tb-datebar" }, DESK.dateLabel + " ", day), deskToolbar(d));
  const all = (d.held || []).find((h) => h.area_id === 0);
  if (all) kids.push(el("p", { className: "notice tb-banner", id: "desk-banner", textContent: DESK.allHeld(all.space_name) }));
  if (desk.form) kids.push(deskForm(d));
  if (!d.services.length) kids.push(el("p", { className: "muted", textContent: DESK.noService }));
  kids.push(...d.services.map((s) => deskSitting(s, d)));
  if (d.truncated) kids.push(el("p", { className: "muted", textContent: DESK.more }));
  $("#panel-today").replaceChildren(...kids);
}

function deskOpenForm(kind) {
  desk.form = desk.form === kind ? "" : kind;
  renderDeskToday();
}

const deskField = (label, node) => el("label", {}, label + " ", node);

// deskForm is the form of the open toolbar button: a phone or walk-in entry, a
// closure of one sitting for a day, or a block of tables.
function deskForm(d) {
  const kind = desk.form;
  const F = DESK.form;
  const date = el("input", { type: "date", name: "date", value: d.date });
  const services = d.services.map((s) => [s.id, s.name]);
  const service = select(services, services[0] && services[0][0]);
  service.name = "service_id";
  const done = async (text) => { desk.form = ""; await deskRun(() => openToday(date.value)); say(text); };
  const cancel = button(F.cancel, () => deskOpenForm(kind));
  if (kind === "close") {
    const which = select([["", F.allServices], ...services], "");
    which.name = "service_id";
    const reason = el("input", { type: "text", name: "reason", maxLength: 100 });
    return el("div", { className: "tb-form", id: "desk-form" }, deskField(F.date, date), deskField(F.service, which), deskField(F.reason, reason),
      button(F.closeDo, async () => {
        const sid = which.value === "" ? null : Number(which.value);
        if (await deskRun(() => api("POST", "/admin/setup/closures", { id: 0, first_day: date.value, last_day: date.value, service_id: sid, reason: reason.value }))) await done(DESK.closedDone);
      }), cancel);
  }
  if (kind === "block") {
    const checks = d.tables.map((t) => {
      const box = el("input", { type: "checkbox", name: `table-${t.id}` });
      return { id: t.id, box, label: el("label", { className: "check" }, box, ` ${t.label}`) };
    });
    const from = el("input", { type: "time", name: "from", value: "18:00" });
    const to = el("input", { type: "time", name: "to", value: "22:00" });
    const reason = el("input", { type: "text", name: "reason", maxLength: 80 });
    return el("div", { className: "tb-form", id: "desk-form" }, deskField(F.date, date), deskField(F.from, from), deskField(F.to, to), deskField(F.reason, reason),
      el("div", { className: "tb-checks" }, ...checks.map((c) => c.label)),
      button(F.blockDo, async () => {
        const ids = checks.filter((c) => c.box.checked).map((c) => c.id);
        const body = { table_ids: ids, date: date.value, from: from.value, to: to.value, reason: reason.value };
        try {
          await api("POST", "/admin/blocks", body);
          await done(DESK.blocked);
        } catch (e) {
          say(DESK.errors[e.message] || e.message, true);
        }
      }), cancel);
  }
  // phone or walk-in
  const walk = kind === "walk_in";
  if (walk) date.disabled = true;
  const time = el("input", { type: "time", name: "time", value: walk ? "" : "19:00" });
  const party = el("input", { type: "number", name: "party", min: 1, max: 50, value: "2" });
  const table = select([["", F.anyTable], ...deskPickableTables(d).map((t) => [t.id, `${t.label} \u00b7 ${t.seats}`])], "");
  table.name = "table";
  const name = el("input", { type: "text", name: "name", maxLength: 100 });
  const phone = el("input", { type: "tel", name: "phone", maxLength: 40 });
  const email = el("input", { type: "email", name: "email", maxLength: 200 });
  const occasion = select(DESK.occasions, "");
  occasion.name = "occasion";
  const notes = el("textarea", { name: "notes", maxLength: 500 });
  const staff = el("textarea", { name: "staff_note", maxLength: 300 });
  const news = el("input", { type: "checkbox", name: "news" });
  const kids = [deskField(F.date, date), deskField(F.time, time), deskField(F.service, service), deskField(F.party, party), deskField(F.table, table),
    deskField(F.name, name), deskField(F.phone, phone), deskField(F.email, email), deskField(F.occasion, occasion),
    deskField(F.notes, notes), deskField(F.staff, staff), el("label", { className: "check" }, news, " " + F.news)];
  const add = button(F.add, async () => {
    const body = { kind, date: walk ? "" : date.value, time: time.value, service_id: Number(service.value), party: Number(party.value),
      name: name.value, phone: phone.value, email: email.value, occasion: occasion.value, notes: notes.value, staff_note: staff.value, news: news.checked };
    if (table.value) body.tables = [Number(table.value)];
    const res = await deskRun(() => api("POST", "/admin/desk/bookings", body));
    if (res) await done(DESK.added(res.ref));
  });
  return el("div", { className: "tb-form", id: "desk-form" }, ...kids, add, cancel);
}

async function openToday(date) {
  const query = date || desk.date ? { date: date || desk.date } : undefined;
  const data = await deskRun(() => api("GET", "/admin/desk", null, query));
  if (!data) return;
  desk.date = data.date;
  desk.data = {
    date: data.date, currency: data.currency || "EUR", currency_exp: Number.isInteger(data.currency_exp) ? data.currency_exp : 2,
    services: Array.isArray(data.services) ? data.services : [], tables: Array.isArray(data.tables) ? data.tables : [],
    held: Array.isArray(data.held) ? data.held : [], truncated: Boolean(data.truncated),
  };
  renderDeskToday();
}

// Guests

function deskOptIn(g) { return g.news_opt_in ? DESK.optInYes(g.news_consent_at, g.news_consent_text) : DESK.optInNone; }

function renderDeskGuests() {
  const g = desk.guests;
  const q = el("input", { type: "search", name: "q", value: g.q, placeholder: DESK.guestSearch, maxLength: 80 });
  const go = async () => {
    const text = q.value.trim();
    if (text !== "" && text.length < 2) { say(DESK.queryShort, true); return; }
    g.q = text;
    await openGuests();
  };
  q.addEventListener("keydown", (e) => { if (e && e.key === "Enter") go(); });
  const kids = [el("div", { className: "tb-guest-search" }, q, button(DESK.find, go, { id: "desk-find" }))];
  if (g.detail) kids.push(deskGuestDetail(g.detail));
  else if (g.rows) {
    kids.push(g.rows.length ? el("ul", { className: "tb-guests" }, ...g.rows.map((r) => el("li", { id: `desk-guest-${r.id}` },
      button(`${r.name || r.email}`, () => deskRun(() => deskOpenGuest(r.id))),
      el("span", { className: "muted", textContent: ` ${r.email} \u00b7 ${DESK.visits} ${r.visits}${r.no_shows ? " \u00b7 " + DESK.noShows(r.no_shows) : ""}${r.last_visit ? " \u00b7 " + r.last_visit : ""}` }))))
      : el("p", { className: "muted", textContent: DESK.noGuests }));
  }
  if (deskOwner()) kids.push(deskCsvPanel());
  $("#panel-guests").replaceChildren(...kids);
}

function deskGuestDetail(d) {
  const g = d.guest;
  const note = el("textarea", { name: "note", maxLength: 500, value: g.note || "" });
  const lines = [
    `${g.name || g.email} \u00b7 ${g.email}${g.phone ? " \u00b7 " + g.phone : ""}`,
    `${DESK.visits}: ${g.visits} \u00b7 ${DESK.noShowsLabel}: ${g.no_shows}`,
    `${DESK.optIn}: ${deskOptIn(g)}`,
  ];
  const kids = [button(DESK.back, () => { desk.guests.detail = null; renderDeskGuests(); }), ...lines.map((t) => el("p", { textContent: t }))];
  if (g.note_error) kids.push(el("p", { className: "muted", textContent: DESK.noteError }));
  kids.push(deskField(DESK.guestNote, note), button(DESK.save, async () => {
    if (await deskRun(() => api("POST", `/admin/guests/${g.id}/note`, { note: note.value }))) {
      await deskRun(() => deskOpenGuest(g.id));
      say(DESK.saved);
    }
  }));
  kids.push(el("h3", { textContent: DESK.history }), el("ul", { className: "tb-history" }, ...d.bookings.map((b) =>
    el("li", { textContent: `${b.ref} \u00b7 ${b.date} ${b.time} \u00b7 ${b.party} \u00b7 ${DESK.status[b.status] || b.status} \u00b7 ${b.source}` }))));
  return el("div", { className: "tb-guest-detail", id: "desk-guest-detail" }, ...kids);
}

async function deskOpenGuest(id) {
  const data = await api("GET", `/admin/guests/${id}`);
  desk.guests.detail = { guest: data.guest, bookings: Array.isArray(data.bookings) ? data.bookings : [] };
  renderDeskGuests();
}

// deskCsvPanel is the owner's export. With hatamoto.download the browser saves
// the file; without it the text is shown to copy.
function deskCsvPanel() {
  const to = new Date(Date.now()).toISOString().slice(0, 10);
  const from = new Date(Date.now() - 29 * 86400000).toISOString().slice(0, 10);
  const fromIn = el("input", { type: "date", name: "csv-from", value: from });
  const toIn = el("input", { type: "date", name: "csv-to", value: to });
  const out = el("div", { className: "tb-csv-out" });
  const go = button(DESK.csvGo, async () => {
    const target = deskCsvPath(fromIn.value, toIn.value);
    if (!target) { say(DESK.csvBadDates, true); return; }
    if (typeof hatamoto.download === "function") {
      await deskRun(async () => { await hatamoto.download(target); });
      return;
    }
    const res = await hatamoto.route("GET", target.path, null, target.query);
    if (!res || res.status === 413) { say(DESK.csvTooLarge, true); return; }
    if (res.status !== 200) { say(DESK.errors.unavailable, true); return; }
    out.replaceChildren(el("p", { className: "muted", textContent: DESK.csvCopy }),
      el("textarea", { readOnly: true, name: "csv-text", value: res.body || "" }));
  }, { id: "desk-csv" });
  return el("div", { className: "tb-csv", id: "desk-csv-panel" }, el("h3", { textContent: DESK.csvTitle }),
    deskField(DESK.csvFrom, fromIn), deskField(DESK.csvTo, toIn), go, out);
}

async function openGuests() {
  const g = desk.guests;
  g.detail = null;
  const data = await deskRun(() => api("GET", "/admin/guests", null, g.q ? { q: g.q } : undefined));
  if (!data) return;
  g.rows = Array.isArray(data.guests) ? data.guests : [];
  renderDeskGuests();
}

if (typeof module !== "undefined") module.exports = { openToday, openGuests, renderDeskToday, deskTimelineRows, deskKpiText, deskCsvPath, deskPickableTables, desk, DESK };
