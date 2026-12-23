"use strict";
// Appointments admin page: Desk, Clients, Day, Team, Rooms, Services, Status and Vouchers.
// It runs in a sandboxed iframe and reaches the plugin only through the
// hatamoto bridge. Text is set with textContent or value, never as markup.
const $ = (sel) => document.querySelector(sel);

const CONFIRM_MS = 4000;
const ARM_GUARD_MS = 400;
const DOT = " \u00b7 ";
const DEFAULT_RANGE = { start: "08:00", end: "20:00" };
const BASE = "/api/v1/p/service-booking";

const STRINGS = {
  grantDb: "Grant the Database permission on the Permissions tab to finish setup.",
  unavailable: "Unavailable right now.",
  today: "Today", booking: "+ Booking", blockTime: "Block time", timeOff: "Time off",
  newBooking: "New phone booking", newBlock: "Block time", newTimeOff: "Add time off",
  save: "Save", add: "Add", cancel: "Cancel", close: "Close", retire: "Retire", retireArmed: "Confirm retire",
  retireHint: "Click Confirm retire to take this out of use. Past bookings stay.",
  delete: "Delete", deleteArmed: "Confirm delete", deleteHint: "Click Confirm delete to remove it and free the time.",
  saved: "Saved.", booked: "Booked.", blocked: "Time blocked.", removed: "Removed.", added: "Added.",
  service: "Service", person: "Person", room: "Room", noRoom: "No room", date: "Date", start: "Start", from: "From", to: "To",
  note: "Note", name: "Name", email: "Email", phone: "Phone", firstDay: "First day", lastDay: "Last day",
  window: "Arrival window", mode: "Mode", video: "Video", inPerson: "In person", address: "Address", postcode: "Postcode", accessNotes: "Access notes",
  ref: "Reference", client: "Client", times: "Time", status: "Status",
  noStaff: "No people yet. Add a team-member page, or add a person on the Team tab.",
  noServices: "No services yet. Add a service page and it appears here.",
  hoursHead: "Working hours", addHours: "+ Add hours", noHours: "No hours set.", offDay: "off", offMark: "Off", editHours: "Edit hours",
  breakHint: "A break is two spans: 09:00-13:00 and 14:00-18:00.",
  timeOffHead: "Time off", noTimeOff: "No time off planned.",
  does: "Does", doesNone: "Nobody has chosen what this person does yet. Set it on the Services tab.",
  seeServices: "Services tab", addPerson: "Add a person without a page", bookable: "Bookable",
  videoLink: "Video link", videoSaved: "Saved", videoRemove: "Remove link",
  roomsHead: "Rooms and stations", roomsHint: "A service can need one of these rooms. Rooms are checked together with the person.",
  inactiveCol: "not bookable", kind: "Kind", order: "Order", active: "In use", noRooms: "No rooms yet.",
  servicesHint: "Name, length and price come from the service page.",
  needsRoom: "Needs room or station", whoDoes: "Who does it", buffer: "Buffer after (min)", payment: "Payment",
  payNone: "No payment online", payDeposit: "Deposit", payCard: "Card on file",
  depositPercent: "Deposit percent", depositAmount: "Or fixed deposit", noShowFee: "No-show fee", bookableOnline: "Bookable online",
  needsTest: "Needs a test visit", noTest: "No test visit", leadHours: "Test at least (hours) before", validDays: "Test valid (days)",
  minutes: "Minutes", price: "Price", sameAsPage: "as page",
  how: "Appointment", inPerson: "In person", byVideo: "Video", eitherWay: "Either, the client chooses",
  formToSend: "Form to send", formHint: "The form's address name from the forms plugin. Empty = none.",
  ifMissing: "If missing", offerIt: "Offer it with this booking", onlyAfter: "Only bookable after it",
  where: "Where", atBusiness: "At your place", atCustomer: "At the customer's address",
  arrivalWindows: "Arrival windows", windowLabel: "Label", windowFrom: "From", windowTo: "To", addWindow: "Add window", removeWindow: "Remove",
  statusHint: "Team and services come from your Team and Services pages.",
  payOnline: "Online payment: ", payTest: "Stripe test mode", payLive: "Stripe live mode", payOff: "not set up",
  upcoming: "Upcoming bookings", liveHolds: "Held slots", roomCount: "Rooms", linked: "has a page", unlinked: "no page",
  badMoney: "Enter an amount like 12.50.", badNumber: "Enter a whole number.",
  loading: "Loading...",
  deskNone: "No visits on this day.", firstVisit: "1st visit", unpaid: "not paid", paidHead: "Paid",
  arrived: "Arrived", done: "Done", paidBtn: "Paid", noShow: "No-show", move: "Move", cancelVisit: "Cancel visit", refund: "Refund",
  cancelArmed: "Confirm cancel", cancelHint: "Click Confirm cancel to cancel this visit and free the time.",
  refundArmed: "Confirm refund", refundHint: "Click Confirm refund to give back what was paid online.",
  noShowArmed: "Confirm no-show", noShowHint: "Click Confirm no-show to mark that the client did not come.",
  method: "Method", voucherCode: "Voucher code", amount: "Amount", cash: "Cash", card: "Card", voucher: "Voucher", record: "Record payment",
  chargeFee: "Charge", noFee: "No fee", moveTo: "Move to", testClearYes: "clear", testClearNo: "not clear",
  markedArrived: "Marked arrived.", markedDone: "Marked done.", markedPaid: "Payment recorded.", moved: "Moved.", cancelled: "Cancelled.",
  refunded: "Refund started.", exportBookings: "Export CSV",
  csvHint: "The frame cannot download. Select the address, copy it and open it in a new tab.",
  redeemVoucher: "Redeem a voucher", sellVoucher: "Sell a voucher",
  noPerson: "No person", clientsHint: "Search by name, email or phone. Notes are not searched.", search: "Search", noClients: "No clients found.",
  moreClients: "More results: refine the search.", backToList: "Back to the list", noShows: "no-shows",
  marketingYes: "Marketing emails: yes", marketingNo: "Marketing emails: no",
  notesHead: "Notes", noNotes: "No notes.", noteUnavailable: "Note unavailable", addNote: "Add a note",
  testsHead: "Test records", noTests: "No test records.", addTest: "Add a test record", productLine: "Product line",
  result: "Result", pass: "Clear", fail: "Not clear", notesLabel: "Notes", historyHead: "Visits", noHistory: "No visits yet.",
  exportClients: "Export clients CSV", lastVisit: "Last visit", never: "never",
  depositLabel: "Deposit", cardOnFile: "Card on file", feeLabel: "No-show fee", refundPending: " (refund pending)", refundedMark: " (refunded)",
  vouchersTab: "Vouchers", searchHint: "Code, name or email", noVouchers: "No vouchers found.",
  code: "Code", forName: "For", balance: "Balance", expires: "Valid until", redeem: "Redeem", redeemArmed: "Confirm redeem",
  redeemHint: "Click Confirm redeem to take this amount off the voucher.", redeemed: "Redeemed.",
  sell: "Sell", sold: "Sold. Code: ", printHint: "The frame cannot open links. Select the address, copy it and open it in a new tab to print.", buyer: "From", recipient: "To",
  buyerEmail: "Buyer email", recipientEmail: "Recipient email", message: "Message", sendOn: "Send on", payMethod: "Paid by",
  amountOnly: "Amount only", ledger: "History", showLedger: "History",
  statusActive: "active", statusUsed: "used", statusExpired: "expired", statusVoid: "void", statusPending: "unpaid",
  exportCsv: "Export vouchers (CSV)",
};

// Fixed texts for what chargeNoShow did; the amount is the booking's own.
const NO_SHOW_OUTCOMES = {
  charged: "Fee of {amount} charged.",
  link_sent: "The bank asked the client to confirm. A payment link was emailed.",
  declined: "The card was declined. No fee was charged.",
  already: "A fee for this visit is already in progress, paid or refunded.",
  not_allowed: "No agreed fee or card on file. Marked as no-show.",
  not_configured: "Online payment is not set up. Marked as no-show.",
  unavailable: "Stripe did not answer. Marked as no-show; try the charge again later.",
};

const TABS = ["desk", "clients", "day", "team", "rooms", "services", "status", "vouchers"];

// Every route string of the page lives here; ui_test.go checks each against plugin.json.
const ROUTES = {
  status: "GET /admin/status", me: "GET /admin/me", day: "GET /admin/day",
  staff: "GET /admin/staff", staffSave: "POST /admin/staff", hours: "POST /admin/hours",
  timeOffList: "GET /admin/time-off", timeOff: "POST /admin/time-off",
  resources: "GET /admin/resources", resourceSave: "POST /admin/resources",
  services: "GET /admin/services", serviceSave: "POST /admin/services",
  book: "POST /admin/bookings", booking: "GET /admin/bookings/{id}",
  block: "POST /admin/blocks", blockDelete: "POST /admin/blocks/{id}/delete",
  desk: "GET /admin/desk", move: "POST /admin/bookings/{id}/move", arrived: "POST /admin/bookings/{id}/arrived",
  done: "POST /admin/bookings/{id}/done", paid: "POST /admin/bookings/{id}/paid", noShow: "POST /admin/bookings/{id}/no-show",
  cancelBooking: "POST /admin/bookings/{id}/cancel", refund: "POST /admin/bookings/{id}/refund",
  clients: "GET /admin/clients", client: "GET /admin/clients/{id}",
  noteAdd: "POST /admin/clients/{id}/notes", testAdd: "POST /admin/clients/{id}/tests",
  exportClients: "GET /admin/exports/clients.csv", exportBookings: "GET /admin/exports/bookings.csv",
  vouchers: "GET /admin/vouchers", voucherSell: "POST /admin/vouchers", voucherRedeem: "POST /admin/vouchers/{id}/redeem",
  vouchersCsv: "GET /admin/exports/vouchers.csv",
};
// The routes only the owner may call (no roles key in plugin.json).
const OWNER_ROUTES = ["staffSave", "hours", "resourceSave", "serviceSave", "refund", "exportClients", "exportBookings", "vouchersCsv"];

const WEEKDAYS = ["Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"];

const state = { me: null, tab: "desk", date: "", deskDate: "", clientId: 0, clientQ: "", staff: [], rooms: [], services: [] };

// ---- Pure helpers

// routePath splits a route into method and path and fills the {name} parts.
function routePath(route, values) {
  const [method, path] = route.split(" ");
  const filled = path.replace(/\{(\w+)\}/g, (_, k) => encodeURIComponent(String(values && values[k])));
  return [method, filled];
}

function clockToMin(v) {
  const m = /^(\d{2}):(\d{2})$/.exec(v || "");
  return m ? Number(m[1]) * 60 + Number(m[2]) : NaN;
}

function minToClock(min) {
  return `${String(Math.floor(min / 60)).padStart(2, "0")}:${String(min % 60).padStart(2, "0")}`;
}

// gridRows is the CSS grid-row of a span, 5 minutes per row, counted from dayStart.
function gridRows(start, end, dayStart) {
  const from = clockToMin(dayStart);
  return `${(clockToMin(start) - from) / 5 + 1} / ${(clockToMin(end) - from) / 5 + 1}`;
}

// dayRange is the earliest hour start to the latest hour end over the working
// hours and the items of every column; 08:00 to 20:00 when there are none.
function dayRange(columns) {
  let lo = Infinity;
  let hi = -Infinity;
  for (const col of columns || []) {
    for (const h of col.hours || []) { lo = Math.min(lo, clockToMin(h.start)); hi = Math.max(hi, clockToMin(h.end)); }
    for (const it of col.items || []) { lo = Math.min(lo, clockToMin(it.start)); hi = Math.max(hi, clockToMin(it.end)); }
  }
  if (!Number.isFinite(lo) || !Number.isFinite(hi) || hi <= lo) return { ...DEFAULT_RANGE };
  return { start: minToClock(Math.floor(lo / 60) * 60), end: minToClock(Math.min(1440, Math.ceil(hi / 60) * 60)) };
}

function canWrite(role, key) {
  if (role === "owner") return true;
  return role === "editor" && !OWNER_ROUTES.includes(key);
}

// shiftDate moves a YYYY-MM-DD date by whole days without a time zone.
function shiftDate(iso, days) {
  const d = new Date(`${iso}T00:00:00Z`);
  d.setUTCDate(d.getUTCDate() + days);
  return d.toISOString().slice(0, 10);
}

// dateLabel is "Fri 11 Dec" for a YYYY-MM-DD date.
function dateLabel(iso) {
  const d = new Date(`${iso}T00:00:00Z`);
  return `${WEEKDAYS[(d.getUTCDay() + 6) % 7]} ${d.getUTCDate()} ${d.toLocaleString("en-GB", { month: "short", timeZone: "UTC" })}`;
}

function itemLabel(item) {
  switch (item.kind) {
    case "booking": return [item.label, item.window, item.postcode, item.detail, item.mode === "video" ? STRINGS.video : ""].filter(Boolean).join(DOT);
    case "block": return !item.label || item.label === "Blocked" ? "Blocked" : `Blocked: ${item.label}`;
    case "time_off": return "Off";
    default: return "Held";
  }
}

// travelBars is the stretches of travel kept free before and after a visit, as
// clock spans clipped to the day range; the one after starts behind the buffer.
function travelBars(it, range) {
  const travel = it.travel_minutes || 0;
  if (travel <= 0) return [];
  const lo = clockToMin(range.start);
  const hi = clockToMin(range.end);
  const start = clockToMin(it.start);
  const afterFrom = clockToMin(it.end) + (it.buffer_after_minutes || 0);
  const spans = [[Math.max(lo, start - travel), start], [afterFrom, Math.min(hi, afterFrom + travel)]];
  return spans.filter(([a, b]) => b > a).map(([a, b]) => ({ start: minToClock(a), end: minToClock(b) }));
}

// durationText is "45 min", "1 h" or "1 h 30".
function durationText(min) {
  if (min < 60) return `${min} min`;
  const rest = min % 60;
  return rest === 0 ? `${min / 60} h` : `${Math.floor(min / 60)} h ${String(rest).padStart(2, "0")}`;
}

// spansText is "09:00-18:00, break 13:00-13:30" for two spans, else the spans in a row.
function spansText(spans) {
  if (spans.length === 0) return STRINGS.offDay;
  if (spans.length === 2) return `${spans[0].start}-${spans[1].end}, break ${spans[0].end}-${spans[1].start}`;
  return spans.map((h) => `${h.start}-${h.end}`).join(", ");
}

// hoursSummary is "Mon off | Tue-Sat 09:00-18:00, break 13:00-13:30 | Sun off" for a
// week of spans: consecutive days with the same hours share one range.
function hoursSummary(hours) {
  const days = WEEKDAYS.map((_, i) => spansText((hours || []).filter((h) => h.weekday === i + 1).sort((a, b) => a.start.localeCompare(b.start))));
  const parts = [];
  for (let i = 0; i < days.length;) {
    let j = i;
    while (j + 1 < days.length && days[j + 1] === days[i]) j++;
    parts.push(`${j > i ? `${WEEKDAYS[i]}-${WEEKDAYS[j]}` : WEEKDAYS[i]} ${days[i]}`);
    i = j + 1;
  }
  return parts.join(" | ");
}

// doesText is "Root colour 1 h 30 (+15 min buffer)", plus "from 68.00" for a
// page price or "at 64.00" for the person's own price.
function doesText(s, exp = 2) {
  const buffer = s.buffer_after_minutes > 0 ? ` (+${s.buffer_after_minutes} min buffer)` : "";
  const price = s.price_cents === null || s.price_cents === undefined ? "" : ` ${s.price_is_own ? "at" : "from"} ${moneyText(s.price_cents, exp)}`;
  return `${s.name} ${durationText(s.duration_minutes)}${buffer}${price}`;
}

// columnHead is the name of a day column, marked when the person is not
// bookable or has no working hours that day (rooms carry no hours).
function columnHead(c) {
  const marks = [];
  if (c.inactive) marks.push(STRINGS.inactiveCol);
  if (!c.isRoom && (!c.hours || c.hours.length === 0)) marks.push(STRINGS.offMark);
  return marks.length ? `${c.name} (${marks.join(", ")})` : c.name;
}

// parseMoney turns "12.50" into 1250 minor units for a currency with exp
// decimals (0 for JPY, 3 for KWD); null for empty, NaN when invalid.
function parseMoney(text, exp = 2) {
  const t = String(text).trim();
  if (t === "") return null;
  const re = exp === 0 ? /^\d{1,7}$/ : new RegExp(`^\\d{1,7}([.,]\\d{1,${exp}})?$`);
  if (!re.test(t)) return NaN;
  const [whole, frac = ""] = t.replace(",", ".").split(".");
  return Number(whole) * 10 ** exp + (exp === 0 ? 0 : Number(frac.padEnd(exp, "0")));
}

// moneyText prints minor units with exp decimals: "68.00", "5000" for JPY.
function moneyText(minor, exp = 2) {
  if (minor === null || minor === undefined) return "";
  if (exp === 0) return String(minor);
  const unit = 10 ** exp;
  return `${Math.floor(minor / unit)}.${String(minor % unit).padStart(exp, "0")}`;
}

// moneyExp is the decimals of the site currency, as /admin/me reports it.
function moneyExp() {
  return state.me && Number.isInteger(state.me.currency_exp) ? state.me.currency_exp : 2;
}

// parseCount turns text into a whole number; null for empty, NaN when invalid.
function parseCount(text) {
  const t = String(text).trim();
  if (t === "") return null;
  return /^\d{1,7}$/.test(t) ? Number(t) : NaN;
}

// paidText summarises the payment rows of a visit: "Deposit 20.00, Cash 45.00".
// A card row is the card on file (no amount); a refund shows after its row.
function paidText(rows, exp = 2) {
  const parts = [];
  for (const p of rows || []) {
    let label;
    if (p.kind === "card") label = STRINGS.cardOnFile;
    else if (p.kind === "fee") label = `${STRINGS.feeLabel} ${moneyText(p.amount_cents, exp)}`;
    else if (p.kind === "desk") label = `${STRINGS[p.method] || STRINGS.paidBtn} ${moneyText(p.amount_cents, exp)}`;
    else label = `${p.kind === "deposit" ? STRINGS.depositLabel : p.kind} ${moneyText(p.amount_cents, exp)}`;
    if (p.status === "refund_due") label += STRINGS.refundPending;
    else if (p.status === "refunded") label += STRINGS.refundedMark;
    parts.push(label);
  }
  return parts.join(", ");
}

// deskActions lists the buttons of a visit, as keys: arrived, done, paid,
// noShow, chargeFee, move, cancel, refund. nowMs is the clock; a visit that has not
// started can only be arrived, paid, moved or cancelled. Test visits are marked
// like any visit but are moved, cancelled and paid with their treatment. Only
// the owner gets refund. A no-show whose agreed fee can still be charged (see
// noShowChoice) offers chargeFee, so a failed or skipped charge can be retried.
function deskActions(row, role, nowMs) {
  const started = Date.parse(row.starts_at) <= nowMs;
  const live = row.status === "confirmed" || row.status === "arrived";
  const out = [];
  if (row.status === "confirmed") out.push("arrived");
  if (live && started) out.push("done");
  if (!row.is_test && (live || row.status === "done")) out.push("paid");
  if (live && started) out.push("noShow");
  if (row.status === "no_show" && !row.is_test && noShowChoice(row).canCharge) out.push("chargeFee");
  if (!row.is_test && row.status === "confirmed" && !started) out.push("move", "cancel");
  if (!row.is_test && role === "owner" && row.refundable) out.push("refund");
  return out;
}

// noShowChoice says whether the no-show confirm offers the agreed fee: the
// list sends a fee only when the card, the agreement and the amount are there,
// and the screen hides a charge that is already live. The list says so in
// fee_chargeable, which applies the server's stale rule to fee_state.
function noShowChoice(row) {
  const busy = row.fee_chargeable !== undefined ? !row.fee_chargeable : ["paid", "pending", "requires_action", "refund_due", "refund_failed", "refunded"].includes(row.fee_state);
  return { fee: row.fee === null || row.fee === undefined ? null : row.fee, canCharge: Number(row.fee) > 0 && !busy };
}

// noShowLabel is "No-show", or "No-show (20.00 fee)" when the agreed fee can be charged.
function noShowLabel(row, exp = 2) {
  const choice = noShowChoice(row);
  return choice.canCharge ? `${STRINGS.noShow} (${moneyText(choice.fee, exp)} fee)` : STRINGS.noShow;
}

// noShowMessage is the fixed text for the outcome of a fee charge.
function noShowMessage(outcome, amount, exp = 2) {
  const t = NO_SHOW_OUTCOMES[outcome];
  return t ? t.replace("{amount}", moneyText(amount, exp)) : "Marked as no-show.";
}

// shortDate is "8 Dec" for a YYYY-MM-DD date; "8 Dec 2027" when the year is
// given and differs (year omitted: no year shown).
function shortDate(iso, year) {
  const d = new Date(`${iso}T00:00:00Z`);
  const day = `${d.getUTCDate()} ${d.toLocaleString("en-GB", { month: "short", timeZone: "UTC" })}`;
  return year === undefined || d.getUTCFullYear() === year ? day : `${day} ${d.getUTCFullYear()}`;
}

// recordLine is "3 visits \u00b7 1 no-show" for the head of a client record.
function recordLine(c) {
  const plural = (n, one, many) => `${n} ${n === 1 ? one : many}`;
  return `${plural(c.visits, "visit", "visits")}${DOT}${plural(c.no_show_count, "no-show", "no-shows")}`;
}

// testText is "Patch test 8 Dec, permanent colour line, clear, by Priya (valid
// until 9 Jun 2027)". The validity shows for a result that counts (clear). A
// date shows its year when it is not year (default: this year). The product
// line gets "line" unless it already ends with it.
function testText(t, year = new Date().getFullYear()) {
  const parts = [`${t.service} ${shortDate(t.tested_on, year)}`];
  const line = (t.product_line || "").trim();
  if (line) parts.push(/\bline$/i.test(line) ? line : `${line} line`);
  parts.push(t.result === "pass" ? STRINGS.testClearYes : STRINGS.testClearNo);
  if (t.by_staff) parts.push(`by ${t.by_staff}`);
  const until = t.result === "pass" && t.valid_until ? ` (valid until ${shortDate(t.valid_until, year)})` : "";
  return parts.join(", ") + until;
}

// bookingsCsvPath is the address of the bookings export for one day.
function bookingsCsvPath(day) {
  return `${BASE}/admin/exports/bookings.csv?from=${encodeURIComponent(day)}&to=${encodeURIComponent(day)}`;
}

// ---- Page plumbing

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

// call is the only place that talks to the host: one route of ROUTES.
async function call(key, values, body, query) {
  const [method, path] = routePath(ROUTES[key], values);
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

const save = (key, row) => call(key, null, { op: "save", row });
const remove = (key, row) => call(key, null, { op: "delete", row });

// run calls fn and shows a failure in the notice line.
async function run(fn) {
  try { return await fn(); } catch (e) { say(e.message || STRINGS.unavailable, true); return undefined; }
}

function isOwner() { return state.me !== null && state.me.role === "owner"; }

// ownerOnly marks a control that calls an owner-only route: hidden and
// disabled for editors (the server refuses them anyway).
function ownerOnly(node) {
  node.dataset.owner = "1";
  node.hidden = !isOwner();
  if ("disabled" in node) node.disabled = !isOwner();
  return node;
}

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

const text = (s, className = "") => el("p", { textContent: s, className });
const labelled = (label, control) => el("label", {}, `${label} `, control);

function select(options, value) {
  const s = el("select");
  for (const [v, label] of options) s.append(el("option", { value: String(v), textContent: label }));
  if (value !== undefined && value !== null) s.value = String(value);
  return s;
}

function showTab(name) {
  if (!TABS.includes(name)) name = "desk";
  state.tab = name;
  for (const t of TABS) {
    $(`#panel-${t}`).hidden = t !== name;
    $(`#tab-${t}`).classList.toggle("active", t === name);
  }
  say("");
  if (typeof location !== "undefined") location.hash = name;
  return OPENERS[name]();
}

// loadCatalogue refreshes the lists the forms pick from.
async function loadCatalogue() {
  const me = await call("me");
  state.me = { ...state.me, ...me };
  state.today = me.today;
  return me;
}

// ---- Desk

// copyField is a read-only field that selects its text on click.
function copyField(value) {
  const input = el("input", { type: "text", className: "copy", readOnly: true, value });
  input.addEventListener("click", () => {
    input.select();
    say("Selected. Press Ctrl+C to copy.");
  });
  return input;
}

async function openDesk() {
  const panel = $("#panel-desk");
  const me = await run(loadCatalogue);
  if (!me) return;
  if (!state.deskDate) state.deskDate = me.today;
  const data = await run(() => call("desk", null, null, { date: state.deskDate }));
  if (!data) return;

  const exp = moneyExp();
  const detail = el("div", { id: "desk-detail" });
  const reload = () => openDesk();
  const nav = el("div", { className: "row" },
    button("<", () => { state.deskDate = shiftDate(state.deskDate, -1); openDesk(); }),
    el("strong", { textContent: dateLabel(state.deskDate) }),
    button(">", () => { state.deskDate = shiftDate(state.deskDate, 1); openDesk(); }),
    button(STRINGS.today, () => { state.deskDate = me.today; openDesk(); }));

  const out = [nav];
  if (data.rows.length === 0) out.push(text(STRINGS.deskNone, "muted"));
  else {
    const table = el("table", { className: "desk" },
      el("thead", {}, el("tr", {}, ...[STRINGS.times, STRINGS.client, STRINGS.paidHead, STRINGS.status, ""].map((h) => el("th", { textContent: h })))));
    const body = el("tbody");
    for (const row of data.rows) body.append(deskRow(row, exp, detail, reload));
    table.append(body);
    out.push(table);
  }
  out.push(detail);
  const foot = el("div", { className: "row" }, ...voucherButtons());
  foot.append(ownerOnly(csvButton(bookingsCsvPath(state.deskDate), STRINGS.exportBookings)));
  out.push(foot);
  panel.replaceChildren(...out);
}

// voucherButtons are the two shortcuts to the Vouchers tab, kept on the desk
// and on a client's record: none while the page has no such tab.
function voucherButtons() {
  if (!TABS.includes("vouchers")) return [];
  return [button(STRINGS.redeemVoucher, () => showTab("vouchers")), button(STRINGS.sellVoucher, () => showTab("vouchers"))];
}

// csvButton shows the export address in a field: the sandboxed frame cannot download.
function csvButton(path, label) {
  const shown = el("span", { className: "row" });
  shown.append(button(label, () => {
    shown.replaceChildren(copyField(path), el("span", { className: "muted", textContent: STRINGS.csvHint }));
  }));
  return shown;
}

// deskRow is one visit: time, who and what, what was paid, status, buttons.
function deskRow(row, exp, detail, reload) {
  const name = row.client.id
    ? button(row.client.name, () => { state.clientId = row.client.id; showTab("clients"); }, { className: "link" })
    : el("strong", { textContent: row.client.name });
  const who = el("div", {}, name,
    ...(row.client.first_visit ? [el("span", { className: "muted", textContent: `${DOT}${STRINGS.firstVisit}` })] : []),
    el("div", { className: "muted", textContent: [row.services.join(" + "), row.staff].filter(Boolean).join(DOT) }));
  if (row.last_test) {
    who.append(el("div", { className: "muted", textContent: `${row.last_test.service} ${shortDate(row.last_test.tested_on)}: ${row.last_test.result === "pass" ? STRINGS.testClearYes : STRINGS.testClearNo}` }));
  }
  const paid = paidText(row.paid, exp);
  const paidCell = el("td", { textContent: paid || STRINGS.unpaid, className: paid ? "" : "muted" });
  const actions = el("td", { className: "actions" });
  const act = {
    arrived: () => mark("arrived", row, STRINGS.markedArrived, reload),
    done: () => mark("done", row, STRINGS.markedDone, reload),
    paid: () => detail.replaceChildren(paidForm(row, exp, detail, reload)),
    noShow: () => reveal(detail, noShowBox(row, exp, detail, reload)),
    chargeFee: () => reveal(detail, noShowBox(row, exp, detail, reload)),
    move: () => detail.replaceChildren(moveForm(row, detail, reload)),
  };
  const labels = { arrived: STRINGS.arrived, done: STRINGS.done, paid: STRINGS.paidBtn, noShow: noShowLabel(row, exp), chargeFee: STRINGS.chargeFee, move: STRINGS.move };
  for (const key of deskActions(row, state.me.role, Date.now())) {
    if (act[key]) actions.append(button(labels[key], act[key]));
    else if (key === "cancel") {
      actions.append(confirmButton(STRINGS.cancelVisit, STRINGS.cancelArmed, STRINGS.cancelHint, () => run(async () => {
        await call("cancelBooking", { id: row.id }, {});
        say(STRINGS.cancelled);
        reload();
      })));
    } else if (key === "refund") {
      actions.append(confirmButton(STRINGS.refund, STRINGS.refundArmed, STRINGS.refundHint, () => run(async () => {
        await call("refund", { id: row.id }, {});
        say(STRINGS.refunded);
        reload();
      })));
    }
  }
  return el("tr", {}, el("td", { textContent: `${row.start}-${row.end}` }), el("td", {}, who), paidCell,
    el("td", { textContent: row.status.replace("_", "-") }), actions);
}

function mark(key, row, message, reload) {
  return run(async () => {
    await call(key, { id: row.id }, {});
    say(message);
    reload();
  });
}

function paidForm(row, exp, detail, reload) {
  const method = select([["cash", STRINGS.cash], ["card", STRINGS.card], ["voucher", STRINGS.voucher]]);
  const amount = el("input", { type: "text", value: moneyText(Math.max(row.total_cents - row.paid_cents, 0), exp) });
  const code = el("input", { type: "text", maxLength: 40, autocomplete: "off" });
  const codeField = labelled(STRINGS.voucherCode, code);
  codeField.hidden = true;
  method.addEventListener("change", () => { codeField.hidden = method.value !== "voucher"; });
  const submit = button(STRINGS.record, () => run(async () => {
    const cents = parseMoney(amount.value, exp);
    if (cents === null || Number.isNaN(cents) || cents < 1) throw new Error(STRINGS.badMoney);
    const body = { method: method.value, amount_cents: cents, seen_paid_cents: row.paid_cents };
    if (method.value === "voucher") body.voucher_code = code.value;
    submit.disabled = true;
    try {
      await call("paid", { id: row.id }, body);
    } finally { submit.disabled = false; }
    say(STRINGS.markedPaid);
    reload();
  }), { className: "primary" });
  return el("form", { className: "box stack", onsubmit: (e) => e.preventDefault() }, el("h3", { textContent: `${STRINGS.paidBtn}: ${row.client.name}` }),
    labelled(STRINGS.method, method), codeField, labelled(STRINGS.amount, amount),
    el("div", { className: "row" }, submit, button(STRINGS.cancel, () => detail.replaceChildren())));
}

function moveForm(row, detail, reload) {
  const date = el("input", { type: "date", value: state.deskDate });
  const start = el("input", { type: "time", step: 300, value: row.start });
  return el("form", { className: "box stack", onsubmit: (e) => e.preventDefault() }, el("h3", { textContent: `${STRINGS.moveTo}: ${row.client.name}` }),
    labelled(STRINGS.date, date), labelled(STRINGS.start, start),
    el("div", { className: "row" },
      button(STRINGS.move, () => run(async () => {
        await call("move", { id: row.id }, { date: date.value, start: start.value });
        say(STRINGS.moved);
        reload();
      }), { className: "primary" }),
      button(STRINGS.cancel, () => detail.replaceChildren())));
}

// reveal shows box in detail, scrolls it into view (the panel sits below the
// table, often off screen) and focuses its first button.
function reveal(detail, box) {
  detail.replaceChildren(box);
  box.scrollIntoView({ block: "nearest" });
  const first = box.querySelector("button");
  if (first) first.focus();
}

// noShowBox is the no-show confirm. With an agreed fee on a saved card it asks
// whether to charge it; otherwise it only confirms the mark. The buttons are
// disabled while a call runs, so a double click cannot send it twice.
function noShowBox(row, exp, detail, reload) {
  const choice = noShowChoice(row);
  const buttons = [];
  const send = (charge) => run(async () => {
    for (const b of buttons) b.disabled = true;
    try {
      const res = await call("noShow", { id: row.id }, { charge });
      say(noShowMessage(res.fee ? res.fee.outcome : "", res.fee ? res.fee.amount_cents : 0, exp));
      reload();
    } finally { for (const b of buttons) b.disabled = false; }
  });
  const box = el("div", { className: "box" }, el("h3", { textContent: `${STRINGS.noShow}: ${row.client.name}` }));
  if (choice.canCharge) {
    box.append(text(`Charge the agreed ${moneyText(choice.fee, exp)} fee to the card on file?`));
    buttons.push(button(`${STRINGS.chargeFee} ${moneyText(choice.fee, exp)}`, () => send(true), { className: "primary" }));
    if (row.status !== "no_show") buttons.push(button(STRINGS.noFee, () => send(false))); // already marked: only the charge is left
    box.append(el("div", { className: "row" }, ...buttons, button(STRINGS.cancel, () => detail.replaceChildren())));
  } else {
    const confirm = confirmButton(STRINGS.noShow, STRINGS.noShowArmed, STRINGS.noShowHint, () => send(false));
    buttons.push(confirm);
    box.append(el("div", { className: "row" }, confirm, button(STRINGS.cancel, () => detail.replaceChildren())));
  }
  return box;
}

// ---- Clients

async function openClients() {
  if (state.clientId) return openClientRecord(state.clientId);
  const panel = $("#panel-clients");
  const q = el("input", { type: "text", value: state.clientQ, maxLength: 100 });
  const results = el("div");
  const find = () => run(async () => {
    state.clientQ = q.value.trim();
    const data = await call("clients", null, null, state.clientQ ? { q: state.clientQ } : undefined);
    const rows = data.clients.map((c) => el("tr", {},
      el("td", {}, button(c.name, () => { state.clientId = c.id; openClients(); }, { className: "link" })),
      el("td", { textContent: [c.email, c.phone].filter(Boolean).join(DOT) }),
      el("td", { textContent: `${STRINGS.lastVisit}: ${c.last_visit_date || STRINGS.never}` }),
      el("td", { textContent: c.no_show_count > 0 ? `${c.no_show_count} ${STRINGS.noShows}` : "" })));
    results.replaceChildren(rows.length === 0 ? text(STRINGS.noClients, "muted") : el("table", {}, el("tbody", {}, ...rows)),
      ...(data.more ? [text(STRINGS.moreClients, "muted")] : []));
  });
  const form = el("form", { className: "row", onsubmit: (e) => { e.preventDefault(); find(); } }, q,
    button(STRINGS.search, find, { className: "primary" }));
  const foot = ownerOnly(csvButton(`${BASE}/admin/exports/clients.csv`, STRINGS.exportClients));
  panel.replaceChildren(text(STRINGS.clientsHint, "muted"), form, results, foot);
  await find();
  return undefined;
}

// openClientRecord shows one client: counts, sealed notes and test notes (the
// server opens them for this view only), the forms to add them, and the visits.
async function openClientRecord(id) {
  const panel = $("#panel-clients");
  const data = await run(() => call("client", { id }));
  if (!data) { state.clientId = 0; return; }
  const c = data.client;
  const reload = () => openClientRecord(id);
  const back = button(STRINGS.backToList, () => { state.clientId = 0; openClients(); });

  const head = el("div", { className: "box" }, el("h2", { textContent: c.name }),
    text([c.email, c.phone].filter(Boolean).join(DOT), "muted"),
    text(recordLine(c)), text(c.marketing_opt_in ? STRINGS.marketingYes : STRINGS.marketingNo, "muted"),
    el("div", { className: "row" }, ...voucherButtons()));

  const notes = el("div", {}, el("h3", { textContent: STRINGS.notesHead }));
  if (data.notes.length === 0) notes.append(text(STRINGS.noNotes, "muted"));
  for (const n of data.notes) {
    notes.append(el("p", { className: "note", textContent: n.unavailable ? STRINGS.noteUnavailable : n.body }),
      text(`${n.date}${DOT}${n.by_role}`, "muted"));
  }
  const body = el("textarea", { rows: 3, maxLength: 2000 });
  notes.append(el("form", { className: "stack", onsubmit: (e) => e.preventDefault() }, labelled(STRINGS.addNote, body),
    button(STRINGS.save, () => run(async () => {
      await call("noteAdd", { id }, { body: body.value });
      say(STRINGS.saved);
      reload();
    }), { className: "primary" })));

  const tests = el("div", {}, el("h3", { textContent: STRINGS.testsHead }));
  if (data.tests.length === 0) tests.append(text(STRINGS.noTests, "muted"));
  for (const t of data.tests) {
    tests.append(text(testText(t)));
    if (t.unavailable) tests.append(text(STRINGS.noteUnavailable, "muted"));
    else if (t.notes) tests.append(el("p", { className: "note", textContent: t.notes }));
  }
  tests.append(testForm(id, reload));

  const history = el("div", {}, el("h3", { textContent: STRINGS.historyHead }));
  if (data.history.length === 0) history.append(text(STRINGS.noHistory, "muted"));
  else {
    history.append(el("table", {}, el("tbody", {}, ...data.history.map((h) => el("tr", {},
      el("td", { textContent: h.date }), el("td", { textContent: h.services.join(" + ") }), el("td", { textContent: h.staff }),
      el("td", { textContent: h.status.replace("_", "-") }), el("td", { textContent: moneyText(h.total_cents, currencyExpOf(h.currency)) }))))));
  }
  panel.replaceChildren(back, head, notes, tests, history);
}

// currencyExpOf is the decimals of a booking's own currency: the site's
// when it matches, else the usual rule for the zero- and three-decimal ones.
function currencyExpOf(cur) {
  if (state.me && cur === state.me.currency) return moneyExp();
  if (["BIF", "CLP", "DJF", "GNF", "JPY", "KMF", "KRW", "MGA", "PYG", "RWF", "UGX", "VND", "VUV", "XAF", "XOF", "XPF"].includes(cur)) return 0;
  return ["BHD", "JOD", "KWD", "OMR", "TND"].includes(cur) ? 3 : 2;
}

function testForm(id, reload) {
  const me = state.me;
  const service = select(me.services.map((s) => [s.service_id, s.name]));
  const day = el("input", { type: "date", value: me.today });
  const line = el("input", { type: "text", maxLength: 100 });
  const result = select([["pass", STRINGS.pass], ["fail", STRINGS.fail]]);
  const person = select([[0, STRINGS.noPerson], ...me.staff.map((p) => [p.id, p.name])]);
  const notes = el("textarea", { rows: 2, maxLength: 2000 });
  return el("form", { className: "box stack", onsubmit: (e) => e.preventDefault() }, el("h3", { textContent: STRINGS.addTest }),
    labelled(STRINGS.service, service), labelled(STRINGS.date, day), labelled(STRINGS.productLine, line),
    labelled(STRINGS.result, result), labelled(STRINGS.person, person), labelled(STRINGS.notesLabel, notes),
    button(STRINGS.save, () => run(async () => {
      await call("testAdd", { id }, { service_id: service.value, tested_on: day.value, product_line: line.value,
        result: result.value, by_staff_id: Number(person.value), notes: notes.value });
      say(STRINGS.saved);
      reload();
    }), { className: "primary" }));
}

// ---- Day

async function openDay() {
  const panel = $("#panel-day");
  const me = await run(loadCatalogue);
  if (!me) return;
  if (!state.date) state.date = me.today;
  const data = await run(() => call("day", null, null, { date: state.date }));
  if (!data) return;

  const form = el("div", { id: "day-form" });
  const detail = el("div", { id: "day-detail" });
  const reload = () => openDay();
  const open = (build) => { detail.replaceChildren(); form.replaceChildren(build(reload)); };
  const nav = el("div", { className: "row between" },
    el("div", { className: "row" },
      button("<", () => { state.date = shiftDate(state.date, -1); openDay(); }),
      el("strong", { textContent: dateLabel(state.date) }),
      button(">", () => { state.date = shiftDate(state.date, 1); openDay(); }),
      button(STRINGS.today, () => { state.date = me.today; openDay(); })),
    el("div", { className: "row" },
      button(STRINGS.booking, () => open(bookingForm), { className: "primary" }),
      button(STRINGS.blockTime, () => open(blockForm)),
      button(STRINGS.timeOff, () => open(timeOffForm))));

  const columns = [...data.staff, ...data.resources.map((r) => ({ ...r, isRoom: true }))];
  const body = [nav, form];
  if (data.staff.length === 0 && data.resources.length === 0) body.push(text(STRINGS.noStaff, "muted"));
  else body.push(dayGrid(columns, detail, reload));
  body.push(detail);
  panel.replaceChildren(...body);
}

// dayGrid draws one column per person, then per room, with the hours of the
// day on the left.
function dayGrid(columns, detail, reload) {
  const range = dayRange(columns);
  const rows = (clockToMin(range.end) - clockToMin(range.start)) / 5;
  const body = () => el("div", { className: "body", style: `grid-template-rows: repeat(${rows}, 8px)` });
  const place = (node, start, end) => { node.style.gridRow = gridRows(start, end, range.start); return node; };

  const times = el("div", { className: "times" }, el("div", { className: "head" }));
  const tb = body();
  for (let m = clockToMin(range.start); m < clockToMin(range.end); m += 60) {
    tb.append(place(el("div", { className: "tick", textContent: minToClock(m) }), minToClock(m), minToClock(m + 60)));
  }
  times.append(tb);

  const cols = [times];
  for (const c of columns) {
    const b = body();
    if (!c.hours || c.hours.length === 0) b.classList.add("noHours");
    for (const h of c.hours || []) b.append(place(el("div", { className: "hours" }), h.start, h.end));
    for (const it of c.items) {
      const label = itemLabel(it);
      const node = place(el("button", { type: "button", className: `item ${it.kind}`, textContent: label, title: `${it.start}-${it.end} ${label}` }), it.start, it.end);
      node.addEventListener("click", () => openItem(it, detail, reload));
      b.append(node);
      const bufferEnd = Math.min(1440, clockToMin(it.end) + (it.buffer_after_minutes || 0));
      if (bufferEnd > clockToMin(it.end) && bufferEnd <= clockToMin(range.end)) b.append(place(el("div", { className: "buffer" }, ""), it.end, minToClock(bufferEnd)));
      for (const t of travelBars(it, range)) b.append(place(el("div", { className: "travel" }, ""), t.start, t.end));
    }
    cols.push(el("div", { className: "col" }, el("div", { className: "head", textContent: columnHead(c) }), b));
  }
  return el("div", { className: "day-scroll" }, el("div", { className: "day" }, ...cols));
}

function openItem(it, detail, reload) {
  document.querySelector("#day-form").replaceChildren();
  if (it.kind === "booking") return run(() => showBooking(it.booking_id, detail));
  if (it.kind === "block") {
    detail.replaceChildren(el("div", { className: "box" }, text(`${itemLabel(it)} ${it.start}-${it.end}`),
      confirmButton(STRINGS.delete, STRINGS.deleteArmed, STRINGS.deleteHint, () => run(async () => {
        await call("blockDelete", { id: it.block_id }, null);
        say(STRINGS.removed);
        reload();
      }))));
  } else if (it.kind === "time_off") {
    detail.replaceChildren(el("div", { className: "box" }, text(`${STRINGS.timeOff} ${it.start}-${it.end}`),
      confirmButton(STRINGS.delete, STRINGS.deleteArmed, STRINGS.deleteHint, () => run(async () => {
        await remove("timeOff", { id: it.time_off_id });
        say(STRINGS.removed);
        reload();
      }))));
  } else {
    detail.replaceChildren(el("div", { className: "box" }, text(`${itemLabel(it)} ${it.start}-${it.end}`, "muted")));
  }
  return undefined;
}

async function showBooking(id, detail) {
  const data = await call("booking", { id });
  const b = data.booking;
  const dl = el("dl", { className: "fields" });
  const field = (k, v) => { dl.append(el("dt", { textContent: k }), el("dd", { textContent: v })); };
  field(STRINGS.ref, b.ref);
  field(STRINGS.times, `${b.date} ${b.start}-${b.end}`);
  field(STRINGS.status, `${b.status} (${b.source})`);
  field(STRINGS.mode, b.mode === "video" ? STRINGS.video : STRINGS.inPerson);
  if (b.window) field(STRINGS.window, b.window);
  if (b.location === "at_customer") {
    field(STRINGS.address, b.address);
    field(STRINGS.postcode, b.postcode);
    if (b.access_notes) field(STRINGS.accessNotes, b.access_notes);
  }
  for (const it of b.items) {
    field(STRINGS.service, `${it.service_name}, ${it.staff_name}${it.resource_name ? `${DOT}${it.resource_name}` : ""}`);
  }
  if (b.client) {
    field(STRINGS.client, b.client.name);
    if (b.client.email) field(STRINGS.email, b.client.email);
    if (b.client.phone) field(STRINGS.phone, b.client.phone);
  }
  detail.replaceChildren(el("div", { className: "box" }, el("h3", { textContent: STRINGS.ref + " " + b.ref }), dl,
    button(STRINGS.close, () => detail.replaceChildren())));
}

// Forms. Each builds a node and calls done() after a successful save.

function formBox(title, ...rest) {
  return el("form", { className: "box stack", onsubmit: (e) => e.preventDefault() }, el("h3", { textContent: title }), ...rest);
}

function submitRow(label, onSubmit) {
  return el("div", { className: "row" }, button(label, onSubmit, { className: "primary" }),
    button(STRINGS.cancel, () => $("#day-form").replaceChildren()));
}

function bookingForm(done) {
  const me = state.me;
  const date = el("input", { type: "date", value: state.date });
  const start = el("input", { type: "time", step: 300, value: "10:00" });
  const service = select(me.services.map((s) => [s.service_id, s.name]));
  const person = select([]);
  const room = select([]);
  const name = el("input", { type: "text" });
  const email = el("input", { type: "email" });
  const phone = el("input", { type: "text" });
  const fill = () => {
    const s = me.services.find((x) => x.service_id === service.value) || { staff_ids: [], resource_ids: [] };
    const who = me.staff.filter((p) => s.staff_ids.length === 0 || s.staff_ids.includes(p.id));
    person.replaceChildren(...who.map((p) => el("option", { value: String(p.id), textContent: p.name })));
    const rooms = me.resources.filter((r) => s.resource_ids.length === 0 || s.resource_ids.includes(r.id));
    room.replaceChildren(...(s.resource_ids.length === 0 ? [el("option", { value: "0", textContent: STRINGS.noRoom })] : []),
      ...rooms.map((r) => el("option", { value: String(r.id), textContent: r.name })));
  };
  service.addEventListener("change", fill);
  fill();
  return formBox(STRINGS.newBooking,
    labelled(STRINGS.date, date), labelled(STRINGS.start, start), labelled(STRINGS.service, service),
    labelled(STRINGS.person, person), labelled(STRINGS.room, room),
    labelled(STRINGS.name, name), labelled(STRINGS.email, email), labelled(STRINGS.phone, phone),
    submitRow(STRINGS.booking, () => run(async () => {
      await save("book", { date: date.value, start: start.value, service_id: service.value, staff_id: Number(person.value),
        resource_id: Number(room.value || 0), name: name.value, email: email.value, phone: phone.value });
      say(STRINGS.booked);
      done();
    })));
}

function blockForm(done) {
  const me = state.me;
  const owner = select([...me.staff.map((p) => [`staff:${p.id}`, p.name]), ...me.resources.map((r) => [`resource:${r.id}`, `${r.name} (${STRINGS.room.toLowerCase()})`])]);
  const date = el("input", { type: "date", value: state.date });
  const from = el("input", { type: "time", step: 300, value: "12:00" });
  const to = el("input", { type: "time", step: 300, value: "13:00" });
  const note = el("input", { type: "text" });
  return formBox(STRINGS.newBlock,
    labelled(STRINGS.person, owner), labelled(STRINGS.date, date), labelled(STRINGS.from, from), labelled(STRINGS.to, to),
    labelled(STRINGS.note, note),
    submitRow(STRINGS.blockTime, () => run(async () => {
      const [kind, id] = owner.value.split(":");
      await save("block", { owner_kind: kind, owner_id: Number(id), date: date.value, start: from.value, end: to.value, note: note.value });
      say(STRINGS.blocked);
      done();
    })));
}

function timeOffForm(done) {
  const person = select(state.me.staff.map((p) => [p.id, p.name]));
  const first = el("input", { type: "date", value: state.date });
  const last = el("input", { type: "date", value: state.date });
  const note = el("input", { type: "text" });
  return formBox(STRINGS.newTimeOff,
    labelled(STRINGS.person, person), labelled(STRINGS.firstDay, first), labelled(STRINGS.lastDay, last), labelled(STRINGS.note, note),
    submitRow(STRINGS.add, () => run(async () => {
      await save("timeOff", { staff_id: Number(person.value), first_day: first.value, last_day: last.value, note: note.value });
      say(STRINGS.added);
      done();
    })));
}

// ---- Team

async function openTeam() {
  const panel = $("#panel-team");
  const staff = await run(() => call("staff"));
  const off = await run(() => call("timeOffList"));
  if (!staff || !off) return;
  const out = [];
  if (staff.staff.length === 0) out.push(text(STRINGS.noStaff, "muted"));
  for (const p of staff.staff) out.push(personCard(p, off.time_off.filter((t) => t.staff_id === p.id)));
  out.push(ownerOnly(addPersonForm()));
  panel.replaceChildren(...out);
}

// staffRow is the body row of a person save: the video link is sent only when
// typed (a new value) or removed (""), never echoed back from the list.
function staffRow(p, email, bookable, link, remove) {
  const row = { id: p.id, email, bookable };
  if (remove) row.video_link = "";
  else if (link !== "") row.video_link = link;
  return row;
}

function personCard(p, timeOff) {
  const head = el("h2", { textContent: p.name + (p.linked ? "" : ` (${STRINGS.unlinked})`) + (p.active ? "" : " - off") });
  const works = el("div", {}, el("h3", { textContent: STRINGS.hoursHead }), text(hoursSummary(p.hours)));
  const editor = hoursEditor(p);
  editor.hidden = true;
  works.append(ownerOnly(el("div", {}, button(STRINGS.editHours, () => { editor.hidden = !editor.hidden; }), editor)));

  const does = el("div", {}, el("h3", { textContent: STRINGS.does }));
  if (p.services.length === 0) does.append(text(STRINGS.doesNone, "muted"));
  else does.append(text(p.services.map((s) => doesText(s, moneyExp())).join(DOT)));
  does.append(button(STRINGS.seeServices, () => showTab("services"), { className: "link" }));

  const off = el("div", {}, el("h3", { textContent: STRINGS.timeOffHead }));
  if (timeOff.length === 0) off.append(text(STRINGS.noTimeOff, "muted"));
  for (const t of timeOff) {
    off.append(el("div", { className: "row" }, el("span", { textContent: `${t.first_day} - ${t.last_day}${t.note ? `${DOT}${t.note}` : ""}` }),
      confirmButton(STRINGS.delete, STRINGS.deleteArmed, STRINGS.deleteHint, () => run(async () => {
        await remove("timeOff", { id: t.id });
        say(STRINGS.removed);
        openTeam();
      }))));
  }
  off.append(timeOffAdd(p));

  const settings = ownerOnly(el("div", { className: "row" }));
  const email = el("input", { type: "email", value: p.email, placeholder: STRINGS.email });
  const bookable = el("input", { type: "checkbox", checked: p.bookable });
  const video = el("input", { type: "password", value: "", autocomplete: "off", placeholder: p.has_video_link ? STRINGS.videoSaved : "" });
  const clear = el("input", { type: "checkbox", checked: false });
  settings.append(email, labelled(STRINGS.bookable, bookable), labelled(STRINGS.videoLink, video));
  if (p.has_video_link) settings.append(labelled(STRINGS.videoRemove, clear));
  settings.append(button(STRINGS.save, () => run(async () => {
    await save("staffSave", staffRow(p, email.value, bookable.checked, video.value.trim(), clear.checked));
    say(STRINGS.saved);
    if (video.value !== "" || clear.checked) openTeam();
  })));
  if (!p.linked) {
    settings.append(confirmButton(STRINGS.retire, STRINGS.retireArmed, STRINGS.retireHint, () => run(async () => {
      await remove("staffSave", { id: p.id });
      say(STRINGS.removed);
      openTeam();
    })));
  }
  return el("div", { className: "box" }, head, works, does, off, settings);
}

function timeOffAdd(p) {
  const first = el("input", { type: "date" });
  const last = el("input", { type: "date" });
  const note = el("input", { type: "text", placeholder: STRINGS.note });
  return el("div", { className: "row" }, first, last, note, button(`+ ${STRINGS.timeOff}`, () => run(async () => {
    await save("timeOff", { staff_id: p.id, first_day: first.value, last_day: last.value, note: note.value });
    say(STRINGS.added);
    openTeam();
  })));
}

// hoursEditor has one line per span; a break is two spans on the same day.
function hoursEditor(p) {
  const list = el("div");
  const addSpan = (weekday, start, end) => {
    const day = select(WEEKDAYS.map((n, i) => [i + 1, n]), weekday);
    const from = el("input", { type: "time", step: 300, value: start });
    const to = el("input", { type: "time", step: 300, value: end });
    const row = el("div", { className: "row span" }, day, from, to, button("x", () => row.remove()));
    row.read = () => ({ weekday: Number(day.value), start: from.value, end: to.value });
    list.append(row);
  };
  for (const h of p.hours) addSpan(h.weekday, h.start, h.end);
  return el("div", {}, list, text(STRINGS.breakHint, "muted"), el("div", { className: "row" },
    button(STRINGS.addHours, () => addSpan(1, "09:00", "17:00")),
    button(STRINGS.save, () => run(async () => {
      await save("hours", { staff_id: p.id, hours: [...list.children].map((r) => r.read()) });
      say(STRINGS.saved);
      openTeam();
    }))));
}

function addPersonForm() {
  const name = el("input", { type: "text", placeholder: STRINGS.name });
  const email = el("input", { type: "email", placeholder: STRINGS.email });
  return el("div", { className: "box" }, el("h3", { textContent: STRINGS.addPerson }), el("div", { className: "row" }, name, email,
    button(STRINGS.add, () => run(async () => {
      await save("staffSave", { id: 0, name: name.value, email: email.value });
      say(STRINGS.added);
      openTeam();
    }))));
}

// ---- Rooms

async function openRooms() {
  const data = await run(() => call("resources"));
  if (!data) return;
  const out = [el("h2", { textContent: STRINGS.roomsHead }), text(STRINGS.roomsHint, "muted")];
  if (data.resources.length === 0) out.push(text(STRINGS.noRooms, "muted"));
  for (const r of data.resources) out.push(roomRow(r));
  out.push(ownerOnly(roomRow({ id: 0, name: "", kind: "", sort: 0, active: true })));
  $("#panel-rooms").replaceChildren(...out);
}

function roomRow(r) {
  const name = el("input", { type: "text", value: r.name, placeholder: STRINGS.name, disabled: !isOwner() });
  const kind = el("input", { type: "text", value: r.kind, placeholder: STRINGS.kind, disabled: !isOwner() });
  const sort = el("input", { type: "number", value: String(r.sort), min: 0, title: STRINGS.order, disabled: !isOwner() });
  const active = el("input", { type: "checkbox", checked: r.active, disabled: !isOwner() });
  const row = el("div", { className: "row" }, name, kind, sort, labelled(STRINGS.active, active));
  row.append(ownerOnly(button(r.id === 0 ? STRINGS.add : STRINGS.save, () => run(async () => {
    await save("resourceSave", { id: r.id, name: name.value, kind: kind.value, sort: Number(sort.value) || 0, active: active.checked });
    say(STRINGS.saved);
    openRooms();
  }))));
  if (r.id !== 0 && r.active) {
    row.append(ownerOnly(confirmButton(STRINGS.retire, STRINGS.retireArmed, STRINGS.retireHint, () => run(async () => {
      await remove("resourceSave", { id: r.id });
      say(STRINGS.removed);
      openRooms();
    }))));
  }
  if (r.id === 0) row.hidden = !isOwner();
  return row;
}

// ---- Services

async function openServices() {
  const data = await run(() => call("services"));
  const rooms = await run(() => call("resources"));
  const team = await run(() => call("staff"));
  if (!data || !rooms || !team) return;
  const out = [text(STRINGS.servicesHint, "muted")];
  if (data.services.length === 0) out.push(text(STRINGS.noServices, "muted"));
  for (const s of data.services) out.push(serviceCard(s, data.services, rooms.resources.filter((r) => r.active), team.staff.filter((p) => p.active), data.defaults));
  $("#panel-services").replaceChildren(...out);
}

const MAX_WINDOWS = 6;

// visitRules is the where-part of a service save: the location, and for a
// visit at the customer's address its arrival windows (blank rows dropped).
function visitRules(location, windows) {
  if (location !== "at_customer") return { location: "at_business", arrival_windows: [] };
  const rows = windows.map((w) => ({ label: w.label.trim(), start: w.start.trim(), end: w.end.trim() }));
  return { location, arrival_windows: rows };
}

// windowEditor lists the windows of a service with add and remove; rows()
// reads them back.
function windowEditor(initial, dis) {
  const box = el("div", { className: "windows" });
  const rows = [];
  const add = (w) => {
    const row = {
      label: el("input", { type: "text", maxLength: 40, value: w.label, placeholder: STRINGS.windowLabel, disabled: dis }),
      start: el("input", { type: "text", value: w.start, size: 5, placeholder: "08:00", disabled: dis }),
      end: el("input", { type: "text", value: w.end, size: 5, placeholder: "12:00", disabled: dis }),
    };
    row.node = el("div", { className: "row" }, row.label, labelled(STRINGS.windowFrom, row.start), labelled(STRINGS.windowTo, row.end),
      dis ? "" : button(STRINGS.removeWindow, () => { rows.splice(rows.indexOf(row), 1); box.replaceChildren(...rows.map((r) => r.node), more); }));
    rows.push(row);
  };
  const more = dis ? "" : button(STRINGS.addWindow, () => {
    if (rows.length >= MAX_WINDOWS) return;
    add({ label: "", start: "", end: "" });
    box.replaceChildren(...rows.map((r) => r.node), more);
  });
  for (const w of initial) add(w);
  box.replaceChildren(...rows.map((r) => r.node), more);
  return { node: box, rows: () => rows.map((r) => ({ label: r.label.value, start: r.start.value, end: r.end.value })) };
}

// modeRules is the part of a service save that sets how it is held, the form
// to send and what a missing prerequisite does.
function modeRules(mode, form, ifMissing) {
  return { mode, intake_form: form.trim(), requires_mode: ifMissing };
}

function serviceCard(s, all, rooms, staff, defaults) {
  const dis = !isOwner();
  const roomBoxes = rooms.map((r) => ({ r, box: el("input", { type: "checkbox", checked: s.resource_ids.includes(r.id), disabled: dis }) }));
  const staffRows = staff.map((p) => {
    const own = s.staff.find((x) => x.staff_id === p.id);
    return {
      p,
      box: el("input", { type: "checkbox", checked: Boolean(own), disabled: dis }),
      minutes: el("input", { type: "number", min: 5, step: 5, value: own && own.duration_minutes ? String(own.duration_minutes) : "", placeholder: STRINGS.sameAsPage, disabled: dis }),
      price: el("input", { type: "text", value: own ? moneyText(own.price_cents, moneyExp()) : "", placeholder: STRINGS.sameAsPage, disabled: dis }),
    };
  });
  const buffer = el("input", { type: "number", min: 0, max: 240, step: 5, value: String(s.buffer_after_minutes), disabled: dis });
  const mode = select([["none", STRINGS.payNone], ["deposit", STRINGS.payDeposit], ["card", STRINGS.payCard]], s.payment_mode);
  mode.disabled = dis;
  const pct = el("input", { type: "number", min: 0, max: 100, value: s.deposit_percent === null ? "" : String(s.deposit_percent), placeholder: `${defaults.deposit_percent_default}`, disabled: dis });
  const fixed = el("input", { type: "text", value: moneyText(s.deposit_cents, moneyExp()), disabled: dis });
  const noShow = el("input", { type: "text", value: moneyText(s.noshow_fee_cents, moneyExp()), disabled: dis });
  const online = el("input", { type: "checkbox", checked: s.bookable_online, disabled: dis });
  const needs = select([["", STRINGS.noTest], ...all.filter((x) => x.service_id !== s.service_id).map((x) => [x.service_id, x.name])], s.requires_service_id || "");
  needs.disabled = dis;
  const lead = el("input", { type: "number", min: 0, max: 720, value: s.requires_lead_hours === null ? "" : String(s.requires_lead_hours), placeholder: `${defaults.test_lead_hours}`, disabled: dis });
  const valid = el("input", { type: "number", min: 1, max: 730, value: s.requires_valid_days === null ? "" : String(s.requires_valid_days), placeholder: `${defaults.test_valid_days}`, disabled: dis });

  const where = select([["at_business", STRINGS.atBusiness], ["at_customer", STRINGS.atCustomer]], s.location || "at_business");
  where.disabled = dis;
  const windows = windowEditor(s.arrival_windows || [], dis);
  const syncWhere = () => { windows.node.hidden = where.value !== "at_customer"; };
  where.addEventListener("change", syncWhere);
  syncWhere();
  const how = select([["in_person", STRINGS.inPerson], ["video", STRINGS.byVideo], ["either", STRINGS.eitherWay]], s.mode || "in_person");
  how.disabled = dis;
  const form = el("input", { type: "text", value: s.intake_form || "", maxlength: 63, placeholder: "first-visit", title: STRINGS.formHint, disabled: dis });
  const ifMissing = select([["offer", STRINGS.offerIt], ["only_after", STRINGS.onlyAfter]], s.requires_mode || "offer");
  ifMissing.disabled = dis;

  const line = (label, ...controls) => el("div", { className: "row" }, el("strong", { textContent: label }), ...controls);
  const submit = () => run(async () => {
    const fixedCents = parseMoney(fixed.value, moneyExp());
    const fee = parseMoney(noShow.value, moneyExp());
    if (Number.isNaN(fixedCents) || Number.isNaN(fee)) throw new Error(STRINGS.badMoney);
    const staffOut = [];
    for (const x of staffRows.filter((r) => r.box.checked)) {
      const price = parseMoney(x.price.value, moneyExp());
      const minutes = parseCount(x.minutes.value);
      if (Number.isNaN(price)) throw new Error(STRINGS.badMoney);
      if (Number.isNaN(minutes)) throw new Error(STRINGS.badNumber);
      staffOut.push({ staff_id: x.p.id, duration_minutes: minutes, price_cents: price });
    }
    const deposit = mode.value === "deposit";
    const counts = [pct.value, lead.value, valid.value, buffer.value].map(parseCount);
    if (counts.some(Number.isNaN)) throw new Error(STRINGS.badNumber);
    await save("serviceSave", {
      service_id: s.service_id, payment_mode: mode.value,
      deposit_percent: deposit ? parseCount(pct.value) : null, deposit_cents: deposit ? fixedCents : null,
      noshow_fee_cents: fee, buffer_after_minutes: Number(buffer.value) || 0, bookable_online: online.checked,
      requires_service_id: needs.value, requires_lead_hours: needs.value ? parseCount(lead.value) : null,
      requires_valid_days: needs.value ? parseCount(valid.value) : null,
      resource_ids: roomBoxes.filter((x) => x.box.checked).map((x) => x.r.id), staff: staffOut,
      ...visitRules(where.value, windows.rows()),
      ...modeRules(how.value, form.value, needs.value ? ifMissing.value : "offer"),
    });
    say(STRINGS.saved);
  });
  return el("div", { className: "box" },
    el("h2", { textContent: s.name }),
    text(`${durationText(s.duration_minutes)}${s.price_from_cents === null ? "" : `, from ${moneyText(s.price_from_cents, moneyExp())}`}${s.active ? "" : " (page removed)"}`, "muted"),
    line(STRINGS.where, where),
    line(STRINGS.how, how),
    line(STRINGS.formToSend, form, text(STRINGS.formHint, "muted")),
    windows.node,
    line(STRINGS.needsRoom, ...roomBoxes.map((x) => labelled(x.r.name, x.box))),
    line(STRINGS.whoDoes, ...staffRows.map((x) => el("span", { className: "row" }, labelled(x.p.name, x.box), x.minutes, x.price))),
    line(STRINGS.buffer, buffer),
    line(STRINGS.payment, mode, labelled(STRINGS.depositPercent, pct), labelled(STRINGS.depositAmount, fixed)),
    line(STRINGS.noShowFee, noShow),
    line(STRINGS.bookableOnline, online),
    line(STRINGS.needsTest, needs, labelled(STRINGS.leadHours, lead), labelled(STRINGS.validDays, valid), labelled(STRINGS.ifMissing, ifMissing)),
    ownerOnly(button(STRINGS.save, submit, { className: "primary" })));
}

// ---- Status

// paymentLine is the Status line about online payment. It reads the booleans
// the route sends, never a key.
function paymentLine(payments) {
  const p = payments || {};
  return STRINGS.payOnline + (p.stripe_ready ? (p.test_mode ? STRINGS.payTest : STRINGS.payLive) : STRINGS.payOff);
}

async function openStatus() {
  const data = await run(() => call("status"));
  if (!data) return;
  const list = (rows, label) => el("ul", {}, ...rows.map((r) => el("li", { textContent: label(r) })));
  $("#panel-status").replaceChildren(
    text(STRINGS.statusHint, "muted"),
    ...(data.warnings || []).map((w) => el("p", { className: "notice error", role: "status", textContent: w })),
    ...(data.areas && data.areas.warning ? [el("p", { className: "notice error", role: "status", textContent: data.areas.warning })] : []),
    text(paymentLine(data.payments), "muted"),
    el("p", { className: "kpi" },
      el("b", { textContent: String(data.upcoming_bookings) }), ` ${STRINGS.upcoming}  `,
      el("b", { textContent: String(data.live_holds) }), ` ${STRINGS.liveHolds}  `,
      el("b", { textContent: String(data.resources) }), ` ${STRINGS.roomCount}`),
    el("h2", { textContent: "Team" }),
    list(data.staff, (p) => `${p.name} (${p.linked ? STRINGS.linked : STRINGS.unlinked})${p.active && p.bookable ? "" : " - not bookable"}`),
    el("h2", { textContent: "Services" }),
    list(data.services, (s) => `${s.name}, ${durationText(s.duration_minutes)}${s.active ? "" : " (page removed)"}`));
}

// ---- Vouchers

// voucherStatus is the word for a voucher's state; today is the site's date.
function voucherStatus(v, today) {
  if (v.status === "pending") return STRINGS.statusPending;
  if (v.status === "void") return STRINGS.statusVoid;
  if (today && v.expires_on < today) return STRINGS.statusExpired;
  return v.balance > 0 ? STRINGS.statusActive : STRINGS.statusUsed;
}

// voucherCsvPath is the address of the owner's export (the frame cannot download).
function voucherCsvPath() {
  return BASE + routePath(ROUTES.vouchersCsv)[1];
}

// voucherCsvRow is the owner-only export control: hidden for an editor.
function voucherCsvRow() {
  const shown = el("div", { className: "row" });
  shown.append(button(STRINGS.exportCsv, () => {
    shown.replaceChildren(copyField(voucherCsvPath()), el("span", { className: "muted", textContent: STRINGS.csvHint }));
  }));
  return ownerOnly(shown);
}

// voucherRow is one table row; the Redeem control only shows while there is
// something to take off.
function voucherRow(v, reload, showLedger) {
  const exp = moneyExp();
  const cells = [
    el("td", {}, button(v.code, () => showLedger(v.id), { className: "link", title: STRINGS.showLedger })),
    el("td", { textContent: [v.to_name, v.service_name].filter(Boolean).join(DOT) }),
    el("td", { textContent: `${moneyText(v.balance, exp)} / ${moneyText(v.amount, exp)}` }),
    el("td", { textContent: v.expires_on }),
    el("td", { textContent: voucherStatus(v, state.today) }),
  ];
  const act = el("td");
  if (v.status === "active" && v.balance > 0) {
    const amount = el("input", { type: "text", placeholder: STRINGS.amount, title: STRINGS.amount });
    act.append(amount, confirmButton(STRINGS.redeem, STRINGS.redeemArmed, STRINGS.redeemHint, () => run(async () => {
      const cents = parseMoney(amount.value, exp);
      if (cents === null || Number.isNaN(cents) || cents <= 0) throw new Error(STRINGS.badMoney);
      await call("voucherRedeem", { id: v.id }, { op: "redeem", row: { cents } });
      say(STRINGS.redeemed);
      reload();
    })));
  }
  return el("tr", {}, ...cells, act);
}

// voucherTable is the list, or a note when it is empty.
function voucherTable(vouchers, reload, showLedger) {
  if (vouchers.length === 0) return text(STRINGS.noVouchers, "muted");
  const head = [STRINGS.code, STRINGS.forName, STRINGS.balance, STRINGS.expires, STRINGS.status, ""];
  return el("table", {}, el("thead", {}, el("tr", {}, ...head.map((h) => el("th", { textContent: h })))),
    el("tbody", {}, ...vouchers.map((v) => voucherRow(v, reload, showLedger))));
}

// voucherLedger lists the history of one voucher, newest first.
function voucherLedger(rows) {
  const exp = moneyExp();
  return el("div", { className: "box" }, el("h3", { textContent: STRINGS.ledger }),
    el("ul", {}, ...rows.map((r) => el("li", { textContent: [r.created_at.slice(0, 16).replace("T", " "), r.reason, moneyText(r.delta, exp), r.by_role].join(DOT) }))));
}

// sellResult shows the code of a voucher just sold and, when the server knows
// the site address, the printable address in a copy field (the frame cannot
// open links).
function sellResult(out) {
  const node = el("p", { className: "notice" }, STRINGS.sold, el("strong", { textContent: out.code }));
  if (typeof out.view_url === "string" && /^https?:\/\//.test(out.view_url)) {
    node.append(" ", copyField(out.view_url), " ", el("span", { className: "muted", textContent: STRINGS.printHint }));
  }
  return node;
}

function voucherSellForm(done, sold) {
  const exp = moneyExp();
  const amount = el("input", { type: "text" });
  const service = select([["", STRINGS.amountOnly], ...((state.me && state.me.services) || []).map((s) => [s.service_id, s.name])]);
  const buyer = el("input", { type: "text" });
  const buyerEmail = el("input", { type: "email" });
  const to = el("input", { type: "text" });
  const toEmail = el("input", { type: "email" });
  const message = el("textarea", { rows: 2, maxLength: 300 });
  const sendOn = el("input", { type: "date", value: state.today || "" });
  const method = select([["cash", STRINGS.cash], ["card", STRINGS.card]]);
  const result = el("div", {}, ...(sold ? [sellResult(sold)] : []));
  return el("form", { className: "box stack", onsubmit: (e) => e.preventDefault() }, el("h3", { textContent: STRINGS.sellVoucher }),
    labelled(STRINGS.amount, amount), labelled(STRINGS.service, service),
    labelled(STRINGS.buyer, buyer), labelled(STRINGS.buyerEmail, buyerEmail),
    labelled(STRINGS.recipient, to), labelled(STRINGS.recipientEmail, toEmail),
    labelled(STRINGS.message, message), labelled(STRINGS.sendOn, sendOn), labelled(STRINGS.payMethod, method),
    el("div", { className: "row" }, button(STRINGS.sell, () => run(async () => {
      const cents = parseMoney(amount.value, exp);
      if (cents === null || Number.isNaN(cents) || cents <= 0) throw new Error(STRINGS.badMoney);
      const out = await call("voucherSell", null, { op: "sell", row: {
        amount: cents, service_id: service.value, buyer_name: buyer.value, buyer_email: buyerEmail.value,
        to_name: to.value, to_email: toEmail.value, message: message.value, send_on: sendOn.value, method: method.value } });
      say("");
      done(out);
    }), { className: "primary" })), result);
}

async function openVouchers(q = "", id = 0, sold = null) {
  const panel = $("#panel-vouchers");
  const me = await run(loadCatalogue);
  if (!me) return;
  const query = {};
  if (q) query.q = q;
  if (id) query.id = String(id);
  const data = await run(() => call("vouchers", null, null, query));
  if (!data) return;
  const search = el("input", { type: "text", value: q, placeholder: STRINGS.searchHint });
  const go = () => openVouchers(search.value.trim());
  search.addEventListener("keydown", (e) => { if (e.key === "Enter") go(); });
  const reload = () => openVouchers(q, id);
  const form = voucherSellForm((out) => openVouchers(q, id, out), sold);
  const out = [el("div", { className: "row" }, search, button(STRINGS.search, go)),
    voucherTable(data.vouchers, reload, (vid) => openVouchers(q, vid))];
  if (id) out.push(voucherLedger(data.ledger));
  out.push(form, voucherCsvRow());
  panel.replaceChildren(...out);
}

// ---- Startup

const OPENERS = { desk: openDesk, clients: openClients, day: openDay, team: openTeam, rooms: openRooms, services: openServices, status: openStatus, vouchers: openVouchers };

if (typeof module !== "undefined") {
  module.exports = {
    TABS, ROUTES, OWNER_ROUTES, routePath, clockToMin, minToClock, gridRows, dayRange, canWrite, shiftDate, dateLabel,
    itemLabel, travelBars, hoursSummary, durationText, doesText, columnHead, parseMoney, moneyText, parseCount, paymentLine,
    paidText, paidForm, voucherButtons, deskActions, noShowChoice, noShowLabel, reveal, noShowMessage, bookingsCsvPath, recordLine, testText,
    state, voucherStatus, voucherTable, voucherLedger, voucherCsvRow, voucherCsvPath, sellResult, visitRules, staffRow, modeRules,
  };
}

if (typeof hatamoto !== "undefined") {
  for (const tab of TABS) $(`#tab-${tab}`).addEventListener("click", () => showTab(tab));
  hatamoto.ready.then(async () => {
    try {
      state.me = await call("me");
    } catch (e) {
      // A refused call (for example a missing capability) is reported like a 503.
      say(e.status === undefined || e.status === 503 ? STRINGS.grantDb : e.message || STRINGS.unavailable, true);
      for (const tab of TABS) $(`#tab-${tab}`).hidden = true;
      return;
    }
    const want = typeof location !== "undefined" ? location.hash.slice(1) : "";
    await showTab(TABS.includes(want) ? want : "desk");
  });
}
