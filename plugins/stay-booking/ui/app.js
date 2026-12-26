// Stay booking admin page: Today, Calendar, Bookings, Rooms and rates, Stay info, Extras, Channels, Check-in and Emails.
// It runs in a sandboxed iframe and reaches the plugin only through the
// hatamoto bridge. Text is set with textContent or value, never as markup.
// The frame cannot download, so the CSV address is shown in a field that
// selects on click.
const $ = (sel) => document.querySelector(sel);

const BASE = "/api/v1/p/stay-booking";
const CONFIRM_MS = 4000;
const ARM_GUARD_MS = 400;

const STRINGS = {
  grantDb: "Grant the Database permission on the Permissions tab to finish setup.",
  unavailable: "Status unavailable right now.",
  sourceDirect: "Direct", sourceManual: "Phone", sourceIcal: "Channel",
  today: "Today", phoneBooking: "+ Phone booking", blockDates: "Block dates", newPhone: "New phone booking",
  arriving: "arriving", checkedIn: "checked in", leaving: "leaving", inHouse: "in house", occupancy: "occupancy tonight",
  arrivingH: "Arriving", leavingH: "Leaving", inHouseH: "In house", nothing: "Nobody.",
  fixIt: "Fix it -> Bookings", markArrived: "Mark arrived", markDeparted: "Mark departed", atOta: "at OTA",
  earlier: "< Earlier", later: "Later >", moreRooms: "More rooms", firstRooms: "First rooms",
  legend: "Blue direct | Purple channel (iCal) | Hatched blocked | ! clash with a channel booking | faded: held while the guest pays",
  clickNight: "Click or press Enter on an empty night to book it by phone or block it. Esc closes a form.",
  calendarRegion: "Calendar", openBooking: "Open booking", openBlockBar: "Blocked",
  removeBlock: "Remove block", removeBlockArmed: "Confirm remove", blockHint: "Click Confirm remove to open these nights again.",
  balanceDue: "Balance due", anyBalance: "Any balance",
  statusFilter: "Status", sourceFilter: "Source", balanceFilter: "Balance", searchBookings: "Search bookings",
  unitPick: "Room", typePick: "Room type",
  balanceBanner: (n, amount) => `Balance due: ${n} booking${n === 1 ? "" : "s"}, ${amount}`,
  search: "Search", searchHint: "Reference, name or email", anyStatus: "Any status", anySource: "Any source",
  arriveFrom: "Arrive from", arriveTo: "to", more: "More", noBookings: "No bookings match.",
  exportCsv: "Export CSV", csvHint: "The frame cannot download. Select the address, copy it and open it in a new tab.",
  back: "Back to bookings", notes: "Notes (visible to staff only)", addNote: "Add note", noteSaved: "Note added.",
  moveRoom: "Move room", moved: "Moved.", cancelBooking: "Cancel booking", cancelArmed: "Confirm cancel",
  cancelHint: "Click Confirm cancel to cancel this booking without a refund.",
  refund: "Refund", refundArmed: "Confirm refund",
  refundHint: "Click Confirm refund to cancel and refund under the rate plan's rule.",
  cancelled: "Booking cancelled.", refunded: "Booking cancelled and refunded.",
  printCard: "Print registration card",
  checkinHint: "opens the card on the Check-in tab",
  bookAnyway: "Book anyway (breaks the changeover or turnover rule)", checkAvail: "Check availability", createBooking: "Create booking", cancel: "Cancel", block: "Block",
  availableRooms: "Available", totalIncl: "Total", unit: "Room",
  payDesk: "Paid at the desk", payHotel: "Pay at hotel", noRoomsFree: "Not available",
  created: "Booking created.", blocked: "Dates blocked.", unblocked: "Block removed.",
  scopeUnit: "one room", scopeType: "a room type", scopeHotel: "the whole hotel",
  readOnlyRooms: "Room types and their descriptions are edited in Content > Rooms. Only the turnover nights are edited here.",
  childrenFree: "Children are free under age", save: "Save", delete: "Delete", add: "Add", saved: "Saved.", deleted: "Deleted.",
  deleteArmed: "Confirm delete", deleteHint: "Click Confirm delete to remove this row.",
  badMoney: "Enter an amount like 12.50.", badNumber: "Enter a whole number.",
  channelsHead: "Syncs every 15 minutes. Not a channel manager: a booking made on a channel can clash inside that window; Today shows a warning row.",
  neverSynced: "Not synced yet", keepLast: "(we keep the last good data)", syncNow: "Sync now", synced: "Synced.",
  removeFeed: "Remove", removeFeedArmed: "Confirm remove", removeFeedHint: "Click Confirm remove to stop importing this feed.",
  feedUrl: "Paste the calendar address from the channel", feedSaved: "Feed saved.", feedRemoved: "Feed removed.",
  exportLink: "Export", newLink: "New link", newLinkArmed: "Confirm new link",
  newLinkHint: "Click Confirm new link: the old link stops working at once.",
  copyNow: "Copy it now; we only keep a fingerprint.", exportHint: "It shows nights taken, no guest names.",
  linkHidden: "Link hidden. Press New link to get a new address (the old one stops working).",
  noOrigin: "Set your site address (Settings > General) to get the full link.",
  emailPlaceholders: "You can use", emailBody: "Opening text (the booking details, prices and links are always added)",
  emailSubject: "Subject", reset: "Reset to default", resetArmed: "Confirm reset", resetHint: "Click Confirm reset to go back to the default text.",
  preArrivalNote: "Sent by online check-in.", ownerMailNote: "Sent to the contact email, not to the guest.", emailReset: "Back to the default text.",
  loading: "Loading...", choose: "Choose...",
  checkin: "Check-in", notStarted: "Not started",
  onlineCheckin: "Online check-in", copyLink: "Copy check-in link", openLink: "Open",
  linkCopied: "Check-in link copied.", copyByHand: "Press Ctrl+C or \u2318C to copy the selected link.",
  stayInfoHead: (n) => `Shown to guests ${n} days before arrival`, stayInfoTitle: "Stay info",
  stayInfoNone: "No whole homes yet. Set a room's stay kind to Entire place in Content.",
  stayAddress: "Address", stayWindow: "Arrival window", stayDirections: "Directions", stayCode: "Access code",
  stayWifiName: "Wifi name", stayWifiPassword: "Wifi password", home: "Home",
  sealedHint: "(sealed, write-only)", keepSecret: "Leave empty to keep", clearSecret: "Remove",
  stayTimes: (from, by) => `Check-in from ${from}   Check-out by ${by}`,
  stayTimesNote: "Check-in and check-out times are edited in the home's entry.",
  openHint: "The admin page cannot open a new tab: paste this link into a new browser tab.",
};

const STATUS_LABELS = {
  held: "Held", confirmed: "Confirmed", cancelled: "Cancelled", expired: "Expired", failed: "Failed",
  attention: "Needs attention", no_show: "No show", arrived: "Arrived", departed: "Departed",
};
const SOURCE_LABELS = { direct: STRINGS.sourceDirect, manual: STRINGS.sourceManual, ical: STRINGS.sourceIcal };
const EXTRA_UNITS = { stay: "per stay", night: "per night", guest: "per guest", guest_night: "per guest per night" };
const PAYMENT_MODES = { full: "Pay in full", deposit: "Deposit", pay_at_hotel: "Pay at hotel" };
const FEE_KINDS = { per_stay: "per stay", per_night: "per night", per_person_night: "per person per night" };
const CHANNELS = { booking: "Booking.com", airbnb: "Airbnb", expedia: "Expedia", vrbo: "Vrbo", google: "Google", outlook: "Outlook", icloud: "iCloud", other: "Other" };
const EMAIL_KINDS = { confirmation: "Confirmation", cancellation: "Cancellation", pre_arrival: "Pre-arrival",
  guide_ready: "House guide",
  balance_due: "Balance due", balance_reminder: "Balance reminder", balance_paid: "Balance paid",
  owner_balance_unpaid: "Balance unpaid (to you)",
  owner_feed_broken: "Calendar feed failing (to you)", owner_feed_recovered: "Calendar feed working again (to you)" };
const TABS = ["today", "calendar", "bookings", "rates", "stayinfo", "extras", "channels", "checkin", "emails"];
const OWNER_TABS = ["rates", "stayinfo", "extras", "channels", "emails"];

const state = {
  me: null, tab: "", cal: { from: null, days: 14, after: 0 },
  filter: { q: "", status: "", source: "", from: "", to: "", balance: "" }, emailKind: "confirmation", prev: "today",
};

function el(tag, props = {}, ...kids) {
  const node = Object.assign(document.createElement(tag), props);
  for (const kid of kids) node.append(kid);
  return node;
}

function say(msg, isError) {
  const n = $("#notice");
  n.textContent = msg;
  n.classList.toggle("error", Boolean(isError));
  n.hidden = !msg;
}

async function api(method, path, body, query) {
  const res = await hatamoto.route(method, path, body ?? null, query);
  let data = {};
  try { data = JSON.parse(res.body || "{}"); } catch { /* not JSON */ }
  if (res.status >= 400) {
    const err = new Error(data.error || `HTTP ${res.status}`);
    err.status = res.status;
    throw err;
  }
  return data;
}

// run calls fn and shows a failure in the notice line.
async function run(fn) {
  try { return await fn(); } catch (e) { say(e.message, true); return undefined; }
}

function cell(...kids) { return el("td", {}, ...kids); }
function th(text, className = "") { return el("th", { textContent: text, className }); }
function scrolling(table) { return el("div", { className: "table-scroll" }, table); }
function p(text, className = "") { return el("p", { textContent: text, className }); }

function button(text, onClick, props = {}) {
  const b = el("button", { type: "button", textContent: text, ...props });
  b.addEventListener("click", onClick);
  return b;
}

// confirmButton arms on the first click and acts on the second: the
// sandboxed page has no modal dialogs.
function confirmButton(label, armedLabel, hint, act) {
  const b = button(label, async () => {
    if (b.textContent !== armedLabel) {
      b.textContent = armedLabel;
      b.armedAt = Date.now();
      say(hint);
      setTimeout(() => { b.textContent = label; }, CONFIRM_MS);
      return;
    }
    if (Date.now() - b.armedAt < ARM_GUARD_MS) return;
    b.textContent = label;
    await act();
  });
  return b;
}

// copyField is a read-only field that selects its text on click.
function copyField(value) {
  const input = el("input", { type: "text", className: "copy", readOnly: true, value });
  input.addEventListener("click", () => {
    input.select();
    say("Selected. Press Ctrl+C to copy.");
  });
  return input;
}

function labelled(text, control) { return el("label", {}, `${text} `, control); }

// named gives a control its accessible name when no visible label wraps it.
// The attribute is set, not a property: aria-label props do not reflect everywhere.
function named(control, text) {
  control.setAttribute("aria-label", text);
  return control;
}

// ---- Formatting

function isOwner() { return state.me !== null && state.me.role === "owner"; }

// money formats minor units in the given (or the hotel's) currency.
function money(minor, cur) {
  const code = cur || (state.me && state.me.currency) || "EUR";
  try {
    const f = new Intl.NumberFormat(undefined, { style: "currency", currency: code });
    return f.format(Number(minor) / 10 ** f.resolvedOptions().maximumFractionDigits);
  } catch {
    return `${code} ${(Number(minor) / 100).toFixed(2)}`;
  }
}

function fractionDigits(cur) {
  try {
    return new Intl.NumberFormat(undefined, { style: "currency", currency: cur || "EUR" }).resolvedOptions().maximumFractionDigits;
  } catch { return 2; }
}

// plainMoney is minor units as an editable number: 1250 -> "12.50".
function plainMoney(minor, cur) {
  const d = fractionDigits(cur);
  return (Number(minor || 0) / 10 ** d).toFixed(d);
}

// parseMoney turns "12.50" into minor units; NaN when it is not an amount.
function parseMoney(text, cur) {
  const d = fractionDigits(cur);
  const t = String(text).trim().replace(",", ".");
  if (!new RegExp(`^\\d+(\\.\\d{0,${d}})?$`).test(t)) return NaN;
  return Math.round(Number(t) * 10 ** d);
}

function dayMs(iso) {
  const [y, m, d] = String(iso).slice(0, 10).split("-").map(Number);
  return Date.UTC(y, m - 1, d);
}

function addDays(iso, n) {
  return new Date(dayMs(iso) + n * 86400000).toISOString().slice(0, 10);
}

function daysBetween(a, b) { return Math.round((dayMs(b) - dayMs(a)) / 86400000); }

// niceDay renders "Fri 12 Mar".
function niceDay(iso) {
  return new Date(dayMs(iso)).toLocaleDateString("en-GB", { weekday: "short", day: "numeric", month: "short", timeZone: "UTC" });
}

function shortDay(iso) {
  return new Date(dayMs(iso)).toLocaleDateString("en-GB", { day: "numeric", month: "short", timeZone: "UTC" });
}

function dayTime(iso) {
  return iso ? `${String(iso).slice(0, 10)} ${String(iso).slice(11, 16)} UTC` : "";
}

function sourceLabel(s) { return SOURCE_LABELS[s] || s; }
function statusLabel(s) { return STATUS_LABELS[s] || s; }

function select(options, value) {
  const s = el("select");
  for (const [v, text] of options) s.append(el("option", { value: v, textContent: text }));
  if (options.length) s.value = String(options[0][0]);
  if (value !== undefined && value !== null && options.some((o) => String(o[0]) === String(value))) s.value = String(value);
  return s;
}

function catalogue() { return (state.me && state.me.catalogue) || { room_types: [], rate_plans: [] }; }

function roomTypeOptions() { return catalogue().room_types.map((r) => [r.id, r.name]); }

function unitsOfRoomType(id) {
  const rt = catalogue().room_types.find((r) => r.id === id);
  return rt ? rt.units.filter((u) => u.active) : [];
}

function roomTypeOfUnit(unitID) {
  return catalogue().room_types.find((r) => r.units.some((u) => u.id === unitID));
}

function unitLabel(unitID) {
  for (const r of catalogue().room_types) {
    const u = r.units.find((x) => x.id === unitID);
    if (u) return u.label;
  }
  return "";
}

// ---- Views

const VIEWS = [...TABS, "detail", "phone", "block"];

function showView(name) {
  for (const v of VIEWS) $(`#panel-${v}`).hidden = v !== name;
  // The detail belongs to Bookings; the phone and block forms keep the tab the user came from.
  const tab = TABS.includes(name) ? name : name === "detail" ? "bookings" : state.prev;
  for (const t of TABS) $(`#tab-${t}`).classList.toggle("active", t === tab);
}

function showTab(name) {
  if (!TABS.includes(name) || (OWNER_TABS.includes(name) && !isOwner())) name = "today";
  state.tab = name;
  state.prev = name;
  showView(name);
  say("");
  if (typeof location !== "undefined") location.hash = name;
  return OPENERS[name]();
}

// ---- Today

async function openToday() {
  const panel = $("#panel-today");
  const data = await run(() => api("GET", "/admin/today"));
  if (!data) return;
  const head = el("div", { className: "row between" },
    el("h2", { textContent: `${STRINGS.today}, ${niceDay(data.date)}` }),
    button(STRINGS.phoneBooking, () => openPhone({}), { className: "primary" }));
  const kpi = el("p", { className: "kpi" });
  for (const [n, label] of [[data.arriving, STRINGS.arriving], [data.checked_in, STRINGS.checkedIn], [data.leaving, STRINGS.leaving],
    [data.in_house, STRINGS.inHouse], [`${data.occupancy_pct}%`, STRINGS.occupancy]]) {
    kpi.append(el("b", { textContent: String(n) }), `${label}   `);
  }
  const out = [head, kpi];
  for (const c of data.clashes || []) {
    out.push(el("div", { className: "conflict row" }, el("span", { textContent: c.text }), button(STRINGS.fixIt, () => showTab("bookings"), { className: "link" })));
  }
  out.push(el("h2", { textContent: STRINGS.arrivingH }), todayTable(data.arrivals, "arrive"));
  out.push(el("h2", { textContent: STRINGS.leavingH }), todayTable(data.departures, "leave"));
  out.push(el("h2", { textContent: STRINGS.inHouseH }), todayTable(data.staying, "stay"));
  panel.replaceChildren(...out);
}

// todayTable lists one group. An imported arrival is a channel row: the
// channel's name and "at OTA", no guest.
const CHECKIN_STATES = { done: "Done", half_done: "Half done", not_started: "Not started" };

// checkinLink is the "Online check-in: <state>" line of a booking with Copy
// and Open. The sandboxed page can neither open a tab nor always reach the
// clipboard, so Open shows the link selected in a read-only field, and Copy
// falls back to that field when the clipboard API is refused.
function checkinLink(url, state) {
  const box = el("input", { type: "text", readOnly: true, value: url, className: "linkbox", hidden: true });
  const hint = el("span", { className: "muted", hidden: true });
  const reveal = (text) => {
    box.hidden = false;
    hint.hidden = !text;
    hint.textContent = text || "";
    box.focus();
    box.select();
  };
  const copy = button(STRINGS.copyLink, async () => {
    try {
      if (!navigator.clipboard || !navigator.clipboard.writeText) throw new Error("no clipboard");
      await navigator.clipboard.writeText(url);
      say(STRINGS.linkCopied);
      return;
    } catch { /* sandboxed frame: fall back to the selected field */ }
    reveal("");
    let ok = false;
    try { ok = document.execCommand("copy"); } catch { /* not allowed either */ }
    if (ok) say(STRINGS.linkCopied); else reveal(STRINGS.copyByHand);
  });
  const open = button(STRINGS.openLink, () => reveal(STRINGS.openHint));
  return el("div", { className: "checkin-link" },
    el("span", { textContent: `${STRINGS.onlineCheckin}: ${state}` }), copy, open, box, hint);
}

function todayTable(rows, kind) {
  if (!rows || rows.length === 0) return p(STRINGS.nothing, "muted");
  const heads = kind === "stay" ? ["Guest", "Ref", "Room", "Until"]
    : ["Guest", "Ref", "Room", "Nights", "ETA", ...(kind === "arrive" ? ["Check-in"] : []), "Balance", ""];
  const table = el("table", {}, el("thead", {}, el("tr", {}, ...heads.map((h) => th(h)))));
  const body = el("tbody");
  for (const r of rows) {
    const ota = !r.id;
    const guest = ota ? el("span", { textContent: r.channel }) : button(r.guest, () => openDetail(r.id), { className: "link" });
    const tr = el("tr");
    if (kind === "stay") {
      tr.append(cell(guest), cell(r.code), cell(r.room), cell(r.check_out));
    } else {
      const actions = el("td", { className: "actions" });
      if (!ota && kind === "arrive" && r.status === "confirmed") actions.append(button(STRINGS.markArrived, () => markStay(r.id, "arrived")));
      if (!ota && kind === "leave" && r.status !== "departed") actions.append(button(STRINGS.markDeparted, () => markStay(r.id, "departed")));
      tr.append(cell(guest), cell(r.code), cell(r.room), cell(String(r.nights)), cell(r.arrival_time || "-"));
      if (kind === "arrive") {
        tr.append(cell(r.checkin_url ? checkinLink(r.checkin_url, CHECKIN_STATES[r.checkin] || STRINGS.notStarted) : CHECKIN_STATES[r.checkin] || "-"));
      }
      tr.append(el("td", { className: "num", textContent: ota ? STRINGS.atOta : money(r.balance_cents, r.currency) }), actions);
    }
    body.append(tr);
  }
  table.append(body);
  return scrolling(table);
}

async function markStay(id, to) {
  const ok = await run(() => api("POST", `/admin/bookings/${id}/${to}`, {}));
  if (ok) openToday();
}

// ---- Calendar

async function openCalendar() {
  const panel = $("#panel-calendar");
  const query = { days: state.cal.days };
  if (state.cal.from) query.from = state.cal.from;
  if (state.cal.after) query.unit_after = state.cal.after;
  const data = await run(() => api("GET", "/admin/calendar", null, query));
  if (!data) return;
  const nav = el("div", { className: "row" },
    button(STRINGS.earlier, () => moveCalendar(addDays(data.from, -state.cal.days))),
    button(STRINGS.today, () => moveCalendar(null)),
    button(STRINGS.later, () => moveCalendar(addDays(data.from, state.cal.days))),
    button(STRINGS.blockDates, () => openBlock({})));
  if (state.cal.after) nav.append(button(STRINGS.firstRooms, () => { state.cal.after = 0; openCalendar(); }));
  if (data.next_unit) nav.append(button(STRINGS.moreRooms, () => { state.cal.after = data.next_unit; openCalendar(); }));
  const chooser = el("div", { className: "row" });
  // Escape clears the chooser and returns focus to the control that opened it.
  chooser.addEventListener("keydown", (e) => {
    if (e.key !== "Escape") return;
    e.preventDefault();
    const back = chooser.back;
    chooser.replaceChildren();
    if (back) back.focus();
  });
  const scroll = named(el("div", { className: "cal-scroll", tabIndex: 0 }, calendarGrid(data, chooser)), STRINGS.calendarRegion);
  scroll.setAttribute("role", "region");
  const banner = [];
  if (data.balance_due) {
    const sum = data.balance_due;
    banner.push(el("div", { className: "row" }, button(STRINGS.balanceBanner(sum.count, money(sum.cents, sum.currency)), () => {
      state.filter = { q: "", status: "", source: "", from: "", to: "", balance: "due" };
      return showTab("bookings");
    })));
  }
  panel.replaceChildren(...banner, nav, scroll, chooser, p(STRINGS.legend, "legend muted"), p(STRINGS.clickNight, "muted"));
}

function moveCalendar(from) {
  state.cal.from = from;
  state.cal.after = 0;
  return openCalendar();
}

function calendarGrid(data, chooser) {
  const head = el("tr", {}, th("Room", "room"));
  for (let i = 0; i < data.days; i++) {
    const d = addDays(data.from, i);
    head.append(th(new Date(dayMs(d)).toLocaleDateString("en-GB", { weekday: "short", day: "numeric", timeZone: "UTC" })));
  }
  const table = el("table", { className: "cal" }, el("thead", {}, head));
  const body = el("tbody");
  for (const u of data.units) body.append(calendarRow(u, data, chooser));
  table.append(body);
  return table;
}

function calendarRow(u, data, chooser) {
  const tr = el("tr", {}, el("td", { className: "room", textContent: `${u.label} ${u.room_type}` }));
  const bars = u.bars.slice().sort((a, b) => (a.first < b.first ? -1 : 1));
  let i = 0;
  while (i < data.days) {
    const d = addDays(data.from, i);
    const bar = bars.find((b) => b.first <= d && d < b.end);
    if (!bar) {
      const night = button("", () => nightChooser(chooser, u, d, night), { className: "night" });
      night.setAttribute("aria-label", `${u.label} ${u.room_type}, ${niceDay(d)}`);
      tr.append(el("td", { className: "empty", title: niceDay(d) }, night));
      i++;
      continue;
    }
    const span = Math.max(1, Math.min(data.days - i, daysBetween(d, bar.end)));
    tr.append(barCell(bar, span, u, chooser));
    i += span;
  }
  return tr;
}

function barCell(bar, span, u, chooser) {
  const className = `bar bar-${bar.source}${bar.held ? " held" : ""}`;
  const td = el("td", { className, colSpan: span });
  if (bar.booking_id || bar.block_id) {
    const b = button(bar.label, () => (bar.booking_id ? openDetail(bar.booking_id) : blockChooser(chooser, bar, b)), { className: "bar-open" });
    b.setAttribute("aria-label", `${bar.booking_id ? STRINGS.openBooking : STRINGS.openBlockBar}: ${bar.label}, ${shortDay(bar.first)} - ${shortDay(addDays(bar.end, -1))}`);
    td.append(b);
  } else {
    td.textContent = bar.label;
  }
  if (bar.clash) td.append(el("span", { className: "clash", textContent: "!" }));
  return td;
}

function nightChooser(chooser, u, night, from) {
  const first = button(STRINGS.phoneBooking, () => openPhone({ unitID: u.id, checkIn: night }));
  chooser.replaceChildren(
    el("span", { textContent: `${u.label} ${u.room_type}, ${niceDay(night)}:` }),
    first,
    button(STRINGS.blockDates, () => openBlock({ unitID: u.id, first: night })));
  chooser.back = from || null;
  first.focus();
}

function blockChooser(chooser, bar, from) {
  const remove = confirmButton(STRINGS.removeBlock, STRINGS.removeBlockArmed, STRINGS.blockHint, async () => {
    const ok = await run(() => api("POST", `/admin/blocks/${bar.block_id}/delete`, {}));
    if (ok) { say(STRINGS.unblocked); openCalendar(); }
  });
  chooser.replaceChildren(
    el("span", { textContent: `${bar.label}, ${shortDay(bar.first)} - ${shortDay(addDays(bar.end, -1))}:` }),
    remove);
  chooser.back = from || null;
  remove.focus();
}

// ---- Bookings

async function openBookings(cursor) {
  const panel = $("#panel-bookings");
  const f = state.filter;
  const inputs = {
    q: named(el("input", { type: "text", maxLength: 100, value: f.q, placeholder: STRINGS.searchHint }), STRINGS.searchBookings),
    status: named(select([["", STRINGS.anyStatus], ...Object.entries(STATUS_LABELS)], f.status), STRINGS.statusFilter),
    source: named(select([["", STRINGS.anySource], ["direct", STRINGS.sourceDirect], ["manual", STRINGS.sourceManual]], f.source), STRINGS.sourceFilter),
    from: el("input", { type: "date", value: f.from }),
    to: el("input", { type: "date", value: f.to }),
    balance: named(select([["", STRINGS.anyBalance], ["due", STRINGS.balanceDue]], f.balance), STRINGS.balanceFilter),
  };
  const go = () => {
    for (const k of Object.keys(inputs)) state.filter[k] = inputs[k].value;
    return openBookings();
  };
  const bar = el("div", { className: "row" }, inputs.q, inputs.status, inputs.source, inputs.balance,
    labelled(STRINGS.arriveFrom, inputs.from), labelled(STRINGS.arriveTo, inputs.to), button(STRINGS.search, go));
  const query = csvQuery(f);
  if (cursor) query.cursor = cursor;
  const data = await run(() => api("GET", "/admin/bookings", null, query));
  if (!data) return;
  const out = [bar];
  if (isOwner()) out.push(csvRow(f));
  out.push(bookingTable(data.rows));
  if (data.next_cursor) out.push(button(STRINGS.more, () => openBookings(data.next_cursor)));
  panel.replaceChildren(...out);
}

// csvQuery is the filter as a query object without empty values.
function csvQuery(f) {
  const query = {};
  for (const [k, v] of Object.entries(f)) if (v) query[k] = v;
  return query;
}

function csvPath(f) {
  const qs = Object.entries(csvQuery(f)).map(([k, v]) => `${k}=${encodeURIComponent(v)}`).join("&");
  return `${BASE}/admin/exports/bookings.csv${qs ? `?${qs}` : ""}`;
}

function csvRow(f) {
  const shown = el("div", { className: "row" });
  shown.append(button(STRINGS.exportCsv, () => {
    shown.replaceChildren(copyField(csvPath(f)), el("span", { className: "muted", textContent: STRINGS.csvHint }));
  }));
  return shown;
}

function bookingTable(rows) {
  if (!rows.length) return p(STRINGS.noBookings, "muted");
  const table = el("table", {}, el("thead", {}, el("tr", {}, ...["Ref", "Guest", "Room", "In", "Out", "Status", "Paid", "Source"].map((h) => th(h)))));
  const body = el("tbody");
  for (const r of rows) {
    const paid = r.paid_cents > 0 && r.balance_cents === 0 ? "Paid" : r.balance_cents > 0 ? `Balance ${money(r.balance_cents, r.currency)}` : "-";
    body.append(el("tr", {}, cell(button(r.code, () => openDetail(r.id), { className: "link" })), cell(r.guest_name), cell(r.unit_label),
      cell(shortDay(r.check_in)), cell(shortDay(r.check_out)), cell(statusLabel(r.status)), cell(paid), cell(sourceLabel(r.source))));
  }
  table.append(body);
  return scrolling(table);
}

// ---- Booking detail

async function openDetail(id) {
  const data = await run(() => api("GET", `/admin/bookings/${encodeURIComponent(id)}`));
  if (!data) return;
  showView("detail");
  say("");
  renderDetail(data.booking, data.booking.can_refund);
}

function plural(n, one, many) { return `${n} ${n === 1 ? one : many}`; }

function field(dl, name, value) {
  dl.append(el("dt", { textContent: name }), el("dd", { textContent: value }));
}

// priceText is "3 nights EUR 360.00 + room tax EUR 36.00 = EUR 405.00".
function priceText(b) {
  const lines = (Array.isArray(b.quote) ? b.quote : (b.quote && b.quote.lines) || []).map((l) => `${l.label} ${money(l.cents, b.currency)}`);
  return `${lines.join(" + ")}${lines.length ? " = " : ""}${money(b.total_cents, b.currency)}`;
}

function renderDetail(b, canRefund) {
  const panel = $("#panel-detail");
  const dl = el("dl", { className: "fields" });
  field(dl, "Guest", [b.guest_name, b.guest_email, b.guest_phone].filter(Boolean).join("   "));
  field(dl, "Room", `${b.unit.label} ${b.room_type}`.trim());
  field(dl, "Stay", `${shortDay(b.check_in)} -> ${shortDay(b.check_out)} (${plural(b.nights, "night", "nights")}), ${plural(b.adults, "adult", "adults")} ${plural(b.children, "child", "children")}, ${b.rate_plan_name}`);
  field(dl, "Status", `${statusLabel(b.status)}   Source: ${sourceLabel(b.source)}${b.arrival_time ? `   Arrival time: ${b.arrival_time}` : ""}`);
  field(dl, STRINGS.checkin, CHECKIN_STATES[b.checkin] || STRINGS.notStarted);
  field(dl, "Price", priceText(b));
  if (b.city_tax_cents > 0) field(dl, "City tax at hotel", money(b.city_tax_cents, b.currency));
  field(dl, "Paid", `${money(b.paid_cents, b.currency)}   Balance ${money(b.balance_cents, b.currency)}${b.refunded_cents > 0 ? `   Refunded ${money(b.refunded_cents, b.currency)}` : ""}`);
  if (b.cancel_deadline) field(dl, "Free cancellation until", String(b.cancel_deadline).slice(0, 10));

  const notes = el("ul", { className: "notes" });
  for (const n of b.notes) notes.append(el("li", {}, el("span", { className: "muted", textContent: `${dayTime(n.created_at)} ` }), el("span", { textContent: n.body })));
  const text = el("textarea", { rows: 3, maxLength: 2000 });
  const addNote = button(STRINGS.addNote, async () => {
    const ok = await run(() => api("POST", `/admin/bookings/${b.id}/notes`, { body: text.value }));
    if (ok) { say(STRINGS.noteSaved); openDetail(b.id); }
  });

  const actions = el("div", { className: "row" });
  const rt = roomTypeOfUnit(b.unit.id);
  if ((b.status === "confirmed" || b.status === "arrived") && rt) {
    const room = select(rt.units.filter((u) => u.active).map((u) => [String(u.id), u.label]), String(b.unit.id));
    actions.append(room, button(STRINGS.moveRoom, async () => {
      const ok = await run(() => api("POST", `/admin/bookings/${b.id}/move`, { unit_id: Number(room.value) }));
      if (ok) { say(STRINGS.moved); openDetail(b.id); }
    }));
  }
  if (isOwner() && b.status === "confirmed") {
    actions.append(confirmButton(STRINGS.cancelBooking, STRINGS.cancelArmed, STRINGS.cancelHint, async () => {
      const ok = await run(() => api("POST", `/admin/bookings/${b.id}/refund`, { refund: false }));
      if (ok) { say(STRINGS.cancelled); openDetail(b.id); }
    }));
  }
  if (isOwner() && canRefund) {
    actions.append(confirmButton(STRINGS.refund, STRINGS.refundArmed, STRINGS.refundHint, async () => {
      const ok = await run(() => api("POST", `/admin/bookings/${b.id}/refund`, { refund: true }));
      if (ok) { say(STRINGS.refunded); openDetail(b.id); }
    }));
  }
  if (b.checkin_url) actions.append(checkinLink(b.checkin_url, CHECKIN_STATES[b.checkin] || STRINGS.notStarted));
  actions.append(button(STRINGS.printCard, async () => {
    await showTab("checkin");
    CheckinTab.open(b.id);
  }), el("span", { className: "muted", textContent: STRINGS.checkinHint }));

  panel.replaceChildren(
    button(STRINGS.back, () => showTab("bookings"), { className: "link" }),
    el("h2", { textContent: `${b.code}  ${b.guest_name}` }), dl,
    el("h2", { textContent: STRINGS.notes }), notes, text, el("div", { className: "row" }, addNote), actions);
}

// ---- Phone booking

function openPhone(pre) {
  const panel = $("#panel-phone");
  showView("phone");
  say("");
  const cat = catalogue();
  const rt = (pre.unitID && roomTypeOfUnit(pre.unitID)) || cat.room_types[0];
  const checkIn = pre.checkIn || (state.me && state.me.today) || "";
  const f = {
    in: el("input", { type: "date", value: checkIn }),
    out: el("input", { type: "date", value: checkIn ? addDays(checkIn, 1) : "" }),
    adults: el("input", { type: "number", min: 1, max: 20, value: "2" }),
    children: el("input", { type: "number", min: 0, max: 20, value: "0" }),
    room: select(roomTypeOptions(), rt ? rt.id : ""),
    plan: select(cat.rate_plans.filter((x) => x.active).map((x) => [String(x.id), x.name]), ""),
    name: el("input", { type: "text", maxLength: 200 }),
    email: el("input", { type: "email", maxLength: 200 }),
    phone: el("input", { type: "text", maxLength: 40 }),
    note: el("input", { type: "text", maxLength: 2000 }),
    pay: select([["paid_desk", STRINGS.payDesk], ["pay_at_hotel", STRINGS.payHotel]], "paid_desk"),
  };
  const result = el("div");
  const guest = el("div", { hidden: true });
  const stay = () => ({
    check_in: f.in.value, check_out: f.out.value, adults: Number(f.adults.value), children: Number(f.children.value),
    room_type_id: f.room.value, rate_plan_id: Number(f.plan.value), ...(override ? { override: true } : {}),
  });
  let unit = null;
  let override = false; // book against the changeover and turnover rules
  const check = async () => {
    guest.hidden = true;
    const data = await run(() => api("POST", "/admin/bookings", { ...stay(), quote_only: true }));
    if (!data) return;
    if (!data.available) {
      const kids = [p(`${STRINGS.noRoomsFree}: ${data.message}`, "notice error")];
      if (data.overridable) {
        const box = el("input", { type: "checkbox", checked: override });
        box.addEventListener("change", () => { override = box.checked; check(); });
        kids.push(el("label", {}, box, STRINGS.bookAnyway));
      }
      result.replaceChildren(...kids);
      return;
    }
    unit = select(data.available_units.map((u) => [String(u.id), u.label]), String(pre.unitID || data.available_units[0].id));
    result.replaceChildren(el("div", { className: "row" }, el("span", { textContent: `${STRINGS.availableRooms}: ${data.available_units.map((u) => u.label).join(", ")}` }),
      el("span", { textContent: `${STRINGS.totalIncl} ${money(data.total_cents, data.currency)}` }), labelled(STRINGS.unit, unit)));
    if (data.warning) result.append(p(data.warning, "notice error"));
    guest.hidden = false;
  };
  const create = async () => {
    const body = {
      ...stay(), guest_name: f.name.value, email: f.email.value, phone: f.phone.value, note: f.note.value, payment: f.pay.value,
    };
    if (unit) body.unit_id = Number(unit.value);
    const data = await run(() => api("POST", "/admin/bookings", body));
    if (!data) return;
    if (data.moved === false) say(data.message || STRINGS.created);
    else say(data.warning ? `${STRINGS.created} ${data.warning}` : STRINGS.created);
    openDetail(data.id);
  };
  guest.append(
    el("div", { className: "row" }, labelled("Guest name", f.name), labelled("Email", f.email), labelled("Phone", f.phone), labelled("Note", f.note)),
    el("div", { className: "row" }, labelled("Payment", f.pay), button(STRINGS.cancel, () => showTab(state.prev)), button(STRINGS.createBooking, create, { className: "primary" })));
  panel.replaceChildren(el("h2", { textContent: STRINGS.newPhone }),
    el("div", { className: "row" }, labelled("Check-in", f.in), labelled("Check-out", f.out), labelled("Adults", f.adults), labelled("Children", f.children)),
    el("div", { className: "row" }, labelled("Room type", f.room), labelled("Rate plan", f.plan), button(STRINGS.checkAvail, () => { override = false; return check(); })),
    result, guest);
}

// ---- Block dates

function openBlock(pre) {
  const panel = $("#panel-block");
  showView("block");
  say("");
  const cat = catalogue();
  const units = cat.room_types.flatMap((r) => r.units.filter((u) => u.active).map((u) => [String(u.id), `${u.label} ${r.name}`]));
  const first = pre.first || (state.me && state.me.today) || "";
  const f = {
    scope: select([["unit", STRINGS.scopeUnit], ["room_type", STRINGS.scopeType], ["hotel", STRINGS.scopeHotel]], pre.unitID ? "unit" : "hotel"),
    unit: named(select(units, String(pre.unitID || "")), STRINGS.unitPick),
    type: named(select(roomTypeOptions(), ""), STRINGS.typePick),
    first: el("input", { type: "date", value: first }),
    last: el("input", { type: "date", value: first }),
    note: el("input", { type: "text", maxLength: 200 }),
  };
  const sync = () => {
    f.unit.hidden = f.scope.value !== "unit";
    f.type.hidden = f.scope.value !== "room_type";
  };
  f.scope.addEventListener("change", sync);
  sync();
  const submit = async () => {
    const body = { scope: f.scope.value, first_night: f.first.value, last_night: f.last.value, note: f.note.value };
    if (body.scope === "unit") body.unit_id = Number(f.unit.value);
    if (body.scope === "room_type") body.room_type_id = f.type.value;
    const data = await run(() => api("POST", "/admin/blocks", body));
    if (!data) return;
    say(STRINGS.blocked);
    showTab("calendar");
  };
  panel.replaceChildren(el("h2", { textContent: STRINGS.blockDates }),
    el("div", { className: "row" }, labelled("Applies to", f.scope), f.unit, f.type),
    el("div", { className: "row" }, labelled("From", f.first), labelled("To (last night)", f.last), labelled("Reason (staff only)", f.note)),
    el("div", { className: "row" }, button(STRINGS.cancel, () => showTab(state.prev)), button(STRINGS.block, submit, { className: "primary" })));
}

// ---- Check-in

// openCheckin is the desk in ui/checkin.js (CheckinTab).
function openCheckin() { return CheckinTab.open(); }

// ---- Owner tables

const DAY_NAMES = ["Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"];

// fieldInput builds the control of one column and how to read it back.
// Types: text, int, money, date, bool, select, days (weekday mask), show (read only), keep (carried, not shown).
function fieldInput(f, value, cur) {
  switch (f.type) {
    case "bool": {
      const node = el("input", { type: "checkbox", checked: Boolean(value) });
      return { node, get: () => Boolean(node.checked) };
    }
    case "select": {
      const node = select(f.options, value === null || value === undefined ? "" : String(value));
      return { node, get: () => (node.value === "" && f.nullable ? null : f.num ? Number(node.value) : node.value) };
    }
    case "int": {
      const node = el("input", { type: "number", value: value === null || value === undefined ? "" : String(value), placeholder: f.placeholder || "" });
      return {
        node,
        get: () => {
          if (node.value === "") return f.nullable ? null : 0;
          const n = Number(node.value);
          if (!Number.isInteger(n)) throw new Error(STRINGS.badNumber);
          return n;
        },
      };
    }
    case "money": {
      const node = el("input", { type: "text", className: "money", value: plainMoney(value, cur) });
      return {
        node,
        get: () => {
          const n = parseMoney(node.value, cur);
          if (Number.isNaN(n)) throw new Error(STRINGS.badMoney);
          return n;
        },
      };
    }
    case "days": {
      // Seven weekday boxes, Mon=1 ... Sun=64; all or none is "every day" (null).
      const boxes = DAY_NAMES.map((name, i) => {
        const box = el("input", { type: "checkbox", checked: value != null && (value & (1 << i)) !== 0 });
        return { box, label: el("label", { className: "day" }, box, name) };
      });
      const node = el("div", { className: "days" }, ...boxes.map((b) => b.label));
      return {
        node,
        get: () => {
          const mask = boxes.reduce((m, b, i) => (b.box.checked ? m | (1 << i) : m), 0);
          return mask === 0 || mask === 127 ? null : mask;
        },
      };
    }
    case "date": {
      const node = el("input", { type: "date", value: value || "" });
      return { node, get: () => node.value };
    }
    case "show": // read-only text, never sent back
      return { node: el("span", { textContent: f.format ? f.format(value) : String(value ?? "") }), get: () => undefined };
    case "keep":
      return { node: null, get: () => value ?? "" };
    default: {
      const node = el("input", { type: "text", value: value ?? "" });
      return { node, get: () => node.value };
    }
  }
}

// editTable renders rows of editable columns with Save and Delete, and a
// blank row to add. post(op, row) sends one change; reload re-reads the tab.
// fixed hides Add and Delete: the rows exist and only their fields are edited.
function editTable(fields, rows, { post, reload, cur, noID, fixed }) {
  const table = el("table", { className: "edit" }, el("thead", {}, el("tr", {}, ...fields.filter((f) => f.type !== "keep").map((f) => th(f.label)), th(""))));
  const body = el("tbody");
  const addRow = (row, isNew) => {
    const inputs = fields.map((f) => fieldInput(f, row[f.key] ?? f.default, cur));
    const save = button(isNew ? STRINGS.add : STRINGS.save, async () => {
      let out;
      try {
        out = {};
        if (!isNew && !noID) out.id = row.id;
        fields.forEach((f, i) => { if (f.type !== "show") out[f.key] = inputs[i].get(); });
      } catch (e) { say(e.message, true); return; }
      const ok = await run(() => post("save", out));
      if (ok) { say(STRINGS.saved); await reload(); }
    });
    const actions = el("td", { className: "actions" }, save);
    if (!isNew && !fixed) {
      actions.append(confirmButton(STRINGS.delete, STRINGS.deleteArmed, STRINGS.deleteHint, async () => {
        const ok = await run(() => post("delete", { id: row.id }));
        if (ok) { say(STRINGS.deleted); await reload(); }
      }));
    }
    body.append(el("tr", {}, ...inputs.filter((i) => i.node).map((i) => cell(i.node)), actions));
  };
  for (const r of rows) addRow(r, false);
  if (!fixed) addRow({}, true);
  table.append(body);
  return scrolling(table);
}

const yes = { type: "bool" };

async function openRates() {
  const panel = $("#panel-rates");
  const data = await run(() => api("GET", "/admin/rates"));
  if (!data) return;
  const cur = state.me && state.me.currency;
  const reload = openRates;
  const post = (kind) => (op, row) => api("POST", "/admin/rates", { kind, op, row });
  const typeOpts = data.room_types.map((r) => [r.id, r.name]);
  const planOpts = data.rate_plans.map((x) => [x.id, x.name]);
  const planAny = [["", "Every plan"], ...planOpts];
  const planNum = (opts) => ({ type: "select", options: opts, num: true });
  const out = [p(STRINGS.readOnlyRooms, "muted"), p(`${STRINGS.childrenFree} ${data.child_free_under_age}.`, "muted")];
  const section = (title, fields, rows, kind, extra = {}) => {
    out.push(el("h2", { textContent: title }), editTable(fields, rows, { post: post(kind), reload, cur, ...extra }));
  };
  section("Room types", [
    { key: "name", label: "Name", type: "show" },
    { key: "stay_kind", label: "Kind", type: "show", format: (k) => (k === "entire_place" ? "Whole home" : "Room") },
    { key: "turnover_nights", label: "Turnover nights", type: "int" },
  ], data.room_types, "room_type", { fixed: true });
  section("Rooms", [
    { key: "room_type_id", label: "Room type", type: "select", options: typeOpts },
    { key: "label", label: "Room number", type: "text" }, { key: "active", label: "Active", ...yes, default: true },
  ], data.units, "unit");
  section("Rate plans", [
    { key: "code", label: "Code", type: "text" }, { key: "name", label: "Name", type: "text" },
    { key: "payment_mode", label: "Payment", type: "select", options: Object.entries(PAYMENT_MODES), default: "full" },
    { key: "deposit_percent", label: "Deposit %", type: "int" },
    { key: "child_supplement_cents", label: "Child supplement", type: "money" }, { key: "extra_adult_cents", label: "Extra adult", type: "money" },
    { key: "cancel_days_before", label: "Free cancellation days", type: "int", nullable: true, placeholder: "non-refundable" },
    { key: "weekly_discount_percent", label: "Weekly discount %", type: "int" },
    { key: "monthly_discount_percent", label: "Monthly discount % (28+ nights)", type: "int" },
    { key: "cancellation_key", type: "keep" }, { key: "active", label: "Active", ...yes, default: true },
  ], data.rate_plans, "rate_plan");
  section("Seasons", [
    { key: "rate_plan_id", label: "Plan", type: "select", options: planAny, nullable: true, num: true },
    { key: "name", label: "Name", type: "text" }, { key: "first_night", label: "First night", type: "date" },
    { key: "last_night", label: "Last night", type: "date" }, { key: "priority", label: "Priority", type: "int" },
  ], data.seasons, "season");
  const seasonOpts = [["", "Base price"], ...data.seasons.map((s) => [s.id, s.name])];
  section("Prices by adults", [
    { key: "rate_plan_id", label: "Plan", ...planNum(planOpts) },
    { key: "room_type_id", label: "Room type", type: "select", options: typeOpts },
    { key: "season_id", label: "Season", type: "select", options: seasonOpts, nullable: true, num: true },
    { key: "adults", label: "Adults", type: "int" }, { key: "cents", label: "Price per night", type: "money" },
  ], data.prices, "price", { noID: true });
  section("Restrictions", [
    { key: "rate_plan_id", label: "Plan", type: "select", options: planAny, nullable: true, num: true },
    { key: "room_type_id", label: "Room type", type: "select", options: [["", "Every room type"], ...typeOpts], nullable: true },
    { key: "first_night", label: "First night", type: "date" }, { key: "last_night", label: "Last night", type: "date" },
    { key: "min_stay", label: "Min stay", type: "int", nullable: true }, { key: "closed_arrival", label: "No arrival", ...yes },
    { key: "closed_departure", label: "No departure", ...yes },
    { key: "arrival_days", label: "Arrivals on", type: "days" }, { key: "departure_days", label: "Departures on", type: "days" },
  ], data.restrictions, "restriction");
  section("Fees", [
    { key: "name", label: "Name", type: "text" }, { key: "kind", label: "Charged", type: "select", options: Object.entries(FEE_KINDS), default: "per_stay" },
    { key: "cents", label: "Amount", type: "money" }, { key: "taxable", label: "Taxable", ...yes }, { key: "active", label: "Active", ...yes, default: true },
  ], data.fees, "fee");
  panel.replaceChildren(...out);
}

// ---- Extras

async function openExtras() {
  const panel = $("#panel-extras");
  const data = await run(() => api("GET", "/admin/extras"));
  if (!data) return;
  const fields = [
    { key: "code", label: "Code", type: "text" }, { key: "name", label: "Name", type: "text" },
    { key: "unit", label: "Charged", type: "select", options: Object.entries(EXTRA_UNITS), default: "stay" },
    { key: "price_cents", label: "Price", type: "money" },
    { key: "cap_per_night", label: "Cap per night", type: "int", nullable: true, placeholder: "none" },
    { key: "active", label: "Active", ...yes, default: true }, { key: "sort", label: "Order", type: "int" },
  ];
  panel.replaceChildren(editTable(fields, data.extras, {
    post: (op, row) => api("POST", "/admin/extras", { op, row }), reload: openExtras, cur: state.me && state.me.currency,
  }));
}

// ---- Channels

// feedMask is "host…tail": enough to tell feeds apart, never the address.
function feedMask(f) { return `${f.host}…${f.tail}`; }

function feedStatus(f) {
  if (f.fail_count >= 3) return `Last read ${f.last_ok_at ? dayTime(f.last_ok_at) : STRINGS.neverSynced.toLowerCase()}, failing: "${f.last_error}" ${STRINGS.keepLast}`;
  if (f.last_error) return `Last sync failed: "${f.last_error}" ${STRINGS.keepLast}`;
  if (f.last_ok_at) return `Last sync ${dayTime(f.last_ok_at)} OK, ${f.last_count} reservations`;
  return STRINGS.neverSynced;
}

async function openChannels() {
  const panel = $("#panel-channels");
  const data = await run(() => api("GET", "/admin/channels"));
  if (!data) return;
  const out = [el("h2", { textContent: "Channels (iCal)" }), p(STRINGS.channelsHead, "muted")];
  for (const room of data.room_types) out.push(channelRoom(room, data.site_origin));
  panel.replaceChildren(...out);
}

function channelRoom(room, origin) {
  const box = el("div", { className: "panel-box" }, el("h2", { textContent: `${room.name} (${room.units} units)` }));
  for (const f of room.feeds) {
    const row = el("div", { className: "row" }, el("b", { textContent: CHANNELS[f.channel] || f.channel }), el("span", { textContent: feedMask(f) }),
      button(STRINGS.syncNow, async () => {
        const ok = await run(() => api("POST", "/admin/channels", { action: "sync_feed", feed_id: f.id }));
        if (ok) { say(STRINGS.synced); openChannels(); }
      }),
      confirmButton(STRINGS.removeFeed, STRINGS.removeFeedArmed, STRINGS.removeFeedHint, async () => {
        const ok = await run(() => api("POST", "/admin/channels", { action: "remove_feed", feed_id: f.id }));
        if (ok) { say(STRINGS.feedRemoved); openChannels(); }
      }));
    box.append(row, p(feedStatus(f), "muted"));
  }
  const free = Object.keys(CHANNELS).find((c) => !room.feeds.some((f) => f.channel === c));
  const channel = select([["", STRINGS.choose], ...Object.entries(CHANNELS)], free || "");
  const url = el("input", { type: "url", className: "wide", placeholder: STRINGS.feedUrl, autocomplete: "off" });
  box.append(el("div", { className: "row" }, channel, url, button(STRINGS.save, async () => {
    const body = { action: "save_feed", room_type_id: room.id, channel: channel.value, url: url.value };
    url.value = "";
    const ok = await run(() => api("POST", "/admin/channels", body));
    if (ok) { say(STRINGS.feedSaved); openChannels(); }
  })));
  const exportBox = el("div", { className: "row" }, el("b", { textContent: STRINGS.exportLink }));
  // The stored link is a fingerprint: the address without its token never works,
  // so only the New link reply shows an address.
  exportBox.append(el("span", { className: "muted", textContent: STRINGS.linkHidden }));
  exportBox.append(confirmButton(STRINGS.newLink, STRINGS.newLinkArmed, STRINGS.newLinkHint, async () => {
    const data = await run(() => api("POST", "/admin/channels", { action: "new_export_link", room_type_id: room.id }));
    if (data) {
      exportBox.replaceChildren(el("b", { textContent: STRINGS.exportLink }), copyField(data.url), el("span", { className: "muted", textContent: origin ? STRINGS.copyNow : `${STRINGS.copyNow} ${STRINGS.noOrigin}` }));
    }
  }));
  box.append(exportBox, p(STRINGS.exportHint, "muted"));
  return box;
}

// ---- Stay info

// homesOf is the whole homes of the catalogue (entire_place room types).
function homesOf(me) {
  return ((me && me.catalogue && me.catalogue.room_types) || []).filter((r) => r.kind === "entire_place");
}

// openStayInfo shows the stay info form of one home (the first, or the one
// picked). Secret fields start empty and show only the hint the route sends.
async function openStayInfo(id) {
  const panel = $("#panel-stayinfo");
  const homes = homesOf(state.me);
  if (!homes.length) {
    panel.replaceChildren(el("h2", { textContent: STRINGS.stayInfoTitle }), p(STRINGS.stayInfoNone, "muted"));
    return;
  }
  const home = homes.find((h) => h.id === id) || homes[0];
  const data = await run(() => api("GET", `/admin/stayinfo/${encodeURIComponent(home.id)}`));
  if (!data) return;
  const info = data.stay_info;
  const pick = select(homes.map((h) => [h.id, h.name]), home.id);
  pick.addEventListener("change", () => openStayInfo(pick.value));
  const text = (value, max) => el("input", { type: "text", className: "wide", maxLength: max, value });
  const secret = (hint) => el("input", { type: "password", className: "wide", autocomplete: "new-password", value: "",
    placeholder: hint ? `${hint} ${STRINGS.sealedHint}` : STRINGS.keepSecret });
  const address = text(info.address, 300), window_ = text(info.arrival_window, 60);
  const directions = el("textarea", { rows: 5, maxLength: 2000, value: info.directions });
  const code = secret(info.access_code_hint), wifiName = text(info.wifi_name, 64), wifi = secret(info.wifi_password_hint);
  let clearCode = false, clearWifi = false;
  const clearBox = (label, set) => {
    const box = el("input", { type: "checkbox" });
    box.addEventListener("change", () => set(Boolean(box.checked)));
    return el("label", { className: "stack check" }, box, ` ${label}`);
  };
  const stacked = (text, control) => el("label", { className: "stack" }, el("span", { className: "label-text", textContent: text }), control);
  const save = button(STRINGS.save, async () => {
    const body = { address: address.value, arrival_window: window_.value, directions: directions.value, wifi_name: wifiName.value };
    if (code.value) body.access_code = code.value;
    if (wifi.value) body.wifi_password = wifi.value;
    if (clearCode) body.clear_access_code = true;
    if (clearWifi) body.clear_wifi_password = true;
    code.value = "";
    wifi.value = "";
    const ok = await run(() => api("POST", `/admin/stayinfo/${encodeURIComponent(home.id)}`, body));
    if (ok) { say(STRINGS.saved); openStayInfo(home.id); }
  }, { className: "primary" });
  const out = [el("h2", { textContent: `${STRINGS.stayInfoTitle} \u203a ${home.name}` }), p(STRINGS.stayInfoHead(info.guide_days_before), "muted")];
  if (homes.length > 1) out.push(stacked(STRINGS.home, pick));
  out.push(stacked(STRINGS.stayAddress, address), stacked(STRINGS.stayWindow, window_),
    stacked(STRINGS.stayDirections, directions),
    stacked(STRINGS.stayCode, code), info.has_access_code ? clearBox(STRINGS.clearSecret, (v) => { clearCode = v; }) : "",
    stacked(STRINGS.stayWifiName, wifiName),
    stacked(STRINGS.stayWifiPassword, wifi), info.has_wifi_password ? clearBox(STRINGS.clearSecret, (v) => { clearWifi = v; }) : "",
    p(STRINGS.stayTimes(info.check_in_from, info.check_out_by)), p(STRINGS.stayTimesNote, "muted"), save);
  panel.replaceChildren(...out.filter((n) => n !== ""));
}

// ---- Emails

async function openEmails() {
  const panel = $("#panel-emails");
  const data = await run(() => api("GET", "/admin/emails"));
  if (!data) return;
  const tabs = el("div", { className: "row" });
  const draw = (kind) => {
    state.emailKind = kind;
    panel.replaceChildren(tabs, emailForm(data.emails.find((e) => e.kind === kind) || data.emails[0]));
    for (const b of tabs.children) b.classList.toggle("active", b.kind === kind);
  };
  for (const [kind, label] of Object.entries(EMAIL_KINDS)) {
    const b = button(label, () => draw(kind));
    b.kind = kind;
    tabs.append(b);
  }
  draw(state.emailKind);
}

function emailForm(e) {
  const subject = el("input", { type: "text", className: "wide", maxLength: 200, value: e.subject });
  const body = el("textarea", { rows: 10, maxLength: 8000, value: e.body });
  const actions = el("div", { className: "row" },
    button(STRINGS.save, async () => {
      const ok = await run(() => api("POST", "/admin/emails", { kind: e.kind, op: "save", subject: subject.value, body: body.value }));
      if (ok) { say(STRINGS.saved); openEmails(); }
    }, { className: "primary" }),
    confirmButton(STRINGS.reset, STRINGS.resetArmed, STRINGS.resetHint, async () => {
      const ok = await run(() => api("POST", "/admin/emails", { kind: e.kind, op: "reset" }));
      if (ok) { say(STRINGS.emailReset); openEmails(); }
    }));
  const out = [labelled(STRINGS.emailSubject, subject), p(STRINGS.emailBody), body,
    p(`${STRINGS.emailPlaceholders}: ${e.placeholders.join(" ")}`, "muted"), actions];
  if (e.kind === "pre_arrival") out.push(p(STRINGS.preArrivalNote, "muted"));
  if (e.kind.startsWith("owner_")) out.push(p(STRINGS.ownerMailNote, "muted"));
  return el("div", {}, ...out);
}

// ---- Startup

const OPENERS = {
  today: openToday, calendar: openCalendar, bookings: () => openBookings(), rates: openRates, stayinfo: () => openStayInfo(), extras: openExtras,
  channels: openChannels, checkin: openCheckin, emails: openEmails,
};

for (const tab of TABS) $(`#tab-${tab}`).addEventListener("click", () => showTab(tab));

// Escape leaves the phone booking and block forms for the tab they came from.
for (const v of ["phone", "block"]) {
  $(`#panel-${v}`).addEventListener("keydown", (e) => {
    if (e.key !== "Escape") return;
    e.preventDefault();
    showTab(state.prev);
  });
}

const started = hatamoto.ready.then(async () => {
  try {
    state.me = await api("GET", "/admin/me");
  } catch (e) {
    // A refused call (for example a missing capability) is reported like a 503.
    say(e.status === undefined || e.status === 503 ? STRINGS.grantDb : e.message || STRINGS.unavailable, true);
    for (const tab of TABS) $(`#tab-${tab}`).hidden = true;
    return;
  }
  for (const tab of OWNER_TABS) $(`#tab-${tab}`).hidden = !isOwner();
  $("#tab-stayinfo").hidden = !isOwner() || homesOf(state.me).length === 0;
  const want = typeof location !== "undefined" ? location.hash.slice(1) : "";
  await showTab(want || "today");
});

if (typeof module !== "undefined") {
  module.exports = {
    state, started, money, parseMoney, plainMoney, csvPath, priceText, feedMask, feedStatus, EXTRA_UNITS, STRINGS,
    showTab, openCalendar, openChannels, openStayInfo, homesOf, openEmails, openDetail, openToday, confirmButton, sourceLabel,
  };
}
