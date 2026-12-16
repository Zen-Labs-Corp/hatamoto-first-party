// Table booking admin page: Setup (services, areas, tables, combinations,
// closed dates, payment rules, experiences), Bookings (a day's list with the
// money row: no-show, charge, refund), Menus (QR code posters), Private
// dining (enquiries.js), Gift cards (giftcards.js) and Today and Guests
// (desk.js). It runs in a
// sandboxed iframe and reaches the plugin only
// through hatamoto.route. Text is set with textContent or value, never as
// markup.
const $ = (sel) => document.querySelector(sel);

const CONFIRM_MS = 4000;
const ARM_GUARD_MS = 400;

const STRINGS = {
  grantDb: "Grant the Database permission on the Permissions tab to finish setup.",
  unavailable: "Setup is unavailable right now.",
  grantEntities: "Grant Entities read on the Permissions tab to show menus.",
  noAddress: "Set the site address in Settings > General to print QR codes.",
  noMenus: "No published menus yet.",
  allMenus: "All menus", showPoster: "Show poster", back: "Back", tablePosters: "Table poster",
  tableCaption: "Table ",
  posterHint: "Print with your browser (Ctrl+P or Cmd+P), or right-click the code to save it.",
  menusHint: "Each code opens the menu page. A table poster uses the same code and prints the table label as a caption.",
  saved: "Saved.", deleted: "Deleted.", save: "Save", add: "Add", delete: "Delete",
  deleteArmed: "Confirm delete", deleteHint: "Click Confirm delete to remove this row.",
  badNumber: "Enter a whole number.", pickDays: "Pick at least one day.",
  badAmount: "Enter an amount such as 15 or 15.50.", badTimes: "Times are HH:MM, separated by commas.",
  anyService: "Any service", anyArea: "Any area", everyDay: "Every day if none is ticked",
  kindDeposit: "Deposit per guest", kindGuarantee: "Card guarantee per guest",
  ownerOnly: "Only the owner can change payment rules.",
  payNoKeys: "Payments are set up but the Stripe keys are missing: guests who need to pay are asked to call.",
  testMode: "Test mode",
  newRow: "New", wholeDay: "Whole day", chooseArea: "Choose an area",
  truncated: "More rows exist than are listed. Delete rows you no longer need.",
  noBookings: "No bookings this day.", noName: "Guest", bookingsMore: "More bookings exist than are listed.",
  noShow: "No-show", noShowArmed: "Confirm no-show", noShowHint: "Click Confirm no-show to mark the guest as not arrived.",
  refund: "Refund", refundArmed: "Confirm refund", refundHint: "Click Confirm refund to give back what the guest paid.",
  chargeArmed: "Charge now", chargeHint: "Click Charge now to take the no-show fee from the saved card.",
  dateLabel: "Day", statusNoShow: "no-show", statusCancelled: "cancelled",
  cardSaved: "Card saved, ", feeSuffix: " no-show fee", feeCharged: "No-show fee charged: ", feeLink: "Payment link sent for the no-show fee: ",
  depositPaid: "Deposit ", takeOff: " paid: take off the bill", paid: "Paid ", refunded: "Refunded ",
  outcome: {
    marked: "Marked as a no-show.", charged: "The fee was charged.",
    link_sent: "The bank asked for confirmation: the guest was emailed a payment link.",
    declined: "The card was declined.", already: "A fee was charged already or is in progress.",
    not_allowed: "This booking cannot be charged.", not_configured: "The Stripe keys are missing.",
    unavailable: "Stripe did not answer. Try again later.",
    refunded: "Refunded.", queued: "The refund is queued and will be retried.", nothing: "Nothing to refund.",
  },
  noneYet: "Nothing here yet.", needAreas: "Add an area first.", needTables: "Add tables first.",
  modeTables: "Tables", modeCovers: "Covers only",
  hint: {
    services: "A service is a set of seatings on chosen days. Tables mode seats parties at tables; covers mode only counts guests up to a cap.",
    areas: "Areas group tables, such as Inside or Terrace. Guests can pick an online area.",
    tables: "Each table has a label, an area and the party sizes it takes.",
    combos: "A combination is a set of tables that can be pushed together for larger parties.",
    closures: "Closed dates stop bookings for a whole day or for one service.",
    rules: "A rule asks a deposit or a card guarantee per guest when a booking matches it. The lowest priority number that matches wins. Leave days empty for every day.",
    experiences: "An experience is booked and paid in full at its own start times. Price, guests and duration come from the experience page with the same code.",
  },
};

const KINDS = ["services", "areas", "tables", "combos", "closures", "rules", "experiences"];
const TITLES = {
  services: "Services", areas: "Areas", tables: "Tables", combos: "Combinations", closures: "Closed dates",
  rules: "Payment rules", experiences: "Experiences",
};
const DAYS = [[1, "Mon"], [2, "Tue"], [3, "Wed"], [4, "Thu"], [5, "Fri"], [6, "Sat"], [7, "Sun"]];
const MODES = [["tables", STRINGS.modeTables], ["covers", STRINGS.modeCovers]];

const FIELDS = {
  services: [
    { k: "name", t: "text", label: "Name" },
    { k: "weekdays", t: "weekdays", label: "Days" },
    { k: "first_seating", t: "time", label: "First seating" },
    { k: "last_seating", t: "time", label: "Last seating" },
    { k: "turn_1_2", t: "int", label: "Turn 1-2 (min)" },
    { k: "turn_3_4", t: "int", label: "Turn 3-4 (min)" },
    { k: "turn_5_6", t: "int", label: "Turn 5-6 (min)" },
    { k: "turn_7_plus", t: "int", label: "Turn 7+ (min)" },
    { k: "pacing_covers", t: "int", label: "Pace per 15 min" },
    { k: "mode", t: "mode", label: "Mode" },
    { k: "covers_cap", t: "int", label: "Covers cap per 15 min", nullable: true },
    { k: "walkin_pct", t: "int", label: "Walk-ins held % (empty = default)", nullable: true, placeholder: "default" },
    { k: "confirm_text", t: "text", label: "Guest must tick (optional)" },
  ],
  areas: [
    { k: "name", t: "text", label: "Name" },
    { k: "code", t: "text", label: "Code" },
    { k: "online", t: "bool", label: "Online" },
  ],
  tables: [
    { k: "label", t: "text", label: "Label" },
    { k: "area_id", t: "area", label: "Area" },
    { k: "min_seats", t: "int", label: "Min seats" },
    { k: "max_seats", t: "int", label: "Max seats" },
    { k: "online", t: "bool", label: "Online" },
  ],
  combos: [
    { k: "table_ids", t: "tables", label: "Tables" },
    { k: "min_seats", t: "int", label: "Min seats" },
    { k: "max_seats", t: "int", label: "Max seats" },
  ],
  closures: [
    { k: "first_day", t: "date", label: "First day" },
    { k: "last_day", t: "date", label: "Last day" },
    { k: "service_id", t: "service", label: "Applies to" },
    { k: "reason", t: "text", label: "Reason" },
  ],
};

const RULE_KINDS = [["deposit", STRINGS.kindDeposit], ["guarantee", STRINGS.kindGuarantee]];

FIELDS.rules = [
  { k: "name", t: "text", label: "Name" },
  { k: "priority", t: "int", label: "Priority (lowest first)" },
  { k: "party_min", t: "int", label: "Party from" },
  { k: "party_max", t: "int", label: "Party to (empty = no limit)", nullable: true, placeholder: "no limit" },
  { k: "service_id", t: "service", label: "Service", any: STRINGS.anyService },
  { k: "weekdays", t: "weekdays", label: "Days", optional: true },
  { k: "first_day", t: "date", label: "First day (optional)", nullable: true },
  { k: "last_day", t: "date", label: "Last day (optional)", nullable: true },
  { k: "kind", t: "select", label: "Kind", options: RULE_KINDS },
  { k: "per_guest_cents", t: "money", label: "Amount per guest" },
  { k: "cancel_hours", t: "int", label: "Free cancellation (hours, empty = default)", nullable: true, placeholder: "default" },
  { k: "online", t: "bool", label: "Online" },
];

FIELDS.experiences = [
  { k: "code", t: "text", label: "Code" },
  { k: "name", t: "text", label: "Name" },
  { k: "service_id", t: "service", label: "Service", required: true },
  { k: "area_id", t: "area", label: "Area", any: STRINGS.anyArea },
  { k: "weekdays", t: "weekdays", label: "Days" },
  { k: "times", t: "times", label: "Start times (HH:MM, comma separated)" },
  { k: "online", t: "bool", label: "Online" },
];

const state = { status: null, rows: {}, truncated: {}, menus: null, tableLabels: [], bookings: null };

// Only a PNG data: URI is ever set as an image source: nothing is fetched.
const QR_PREFIX = /^data:image\/png;base64,[A-Za-z0-9+/=]+$/;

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
  // A refusal by the bridge itself (expired session, rate limit) has no HTTP
  // status of the plugin's answer: it is an error, never an empty success.
  if (typeof res?.status !== "number" || res.status === 0) throw new Error((res && res.error) || STRINGS.unavailable);
  let data = {};
  try { data = JSON.parse(res.body || "{}"); } catch { /* not JSON */ }
  if (res.status >= 400) {
    const err = new Error(data.error || STRINGS.unavailable);
    err.status = res.status;
    throw err;
  }
  return data;
}

// run calls fn and shows a failure in the notice line.
async function run(fn) {
  try { return await fn(); } catch (e) { say(e.message, true); return undefined; }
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

function select(options, value) {
  const node = el("select");
  for (const [v, text] of options) node.append(el("option", { value: String(v), textContent: text }));
  node.value = value === null || value === undefined ? "" : String(value);
  return node;
}

const idOf = (rows, key = "id") => rows.map((r) => [r[key], r.name || r.label]);

// control builds the input of one field: the node for the card and a get()
// that reads the value back.
function control(f, value) {
  switch (f.t) {
    case "bool": {
      const node = el("input", { type: "checkbox", name: f.k, checked: value === undefined ? true : Boolean(value) });
      return { node, get: () => Boolean(node.checked), cls: "check" };
    }
    case "int": {
      const node = el("input", { type: "number", name: f.k, value: value === null || value === undefined ? "" : String(value) });
      if (f.placeholder) node.placeholder = f.placeholder;
      return {
        node,
        get: () => {
          if (node.value === "") {
            if (f.nullable) return null;
            throw new Error(STRINGS.badNumber);
          }
          const n = Number(node.value);
          if (!Number.isInteger(n)) throw new Error(STRINGS.badNumber);
          return n;
        },
      };
    }
    case "time": return textual("time", f, value);
    case "date": return textual("date", f, value);
    case "mode": {
      const node = select(MODES, value);
      node.name = f.k;
      return { node, get: () => node.value };
    }
    case "area": {
      const rows = state.rows.areas || [];
      if (f.any) {
        const node = select([["", f.any], ...idOf(rows)], value);
        node.name = f.k;
        return { node, get: () => (node.value === "" ? null : Number(node.value)) };
      }
      const node = select(rows.length ? idOf(rows) : [["", STRINGS.chooseArea]], value ?? (rows.length ? rows[0].id : ""));
      node.name = f.k;
      return { node, get: () => Number(node.value) };
    }
    case "service": {
      const rows = state.rows.services || [];
      const first = f.required ? [] : [["", f.any || STRINGS.wholeDay]];
      const node = select([...first, ...idOf(rows)], value ?? (f.required && rows.length ? rows[0].id : ""));
      node.name = f.k;
      return { node, get: () => (node.value === "" ? null : Number(node.value)) };
    }
    case "select": {
      const node = select(f.options, value ?? f.options[0][0]);
      node.name = f.k;
      return { node, get: () => node.value };
    }
    case "money": {
      const exp = currencyExp();
      const node = el("input", { type: "text", name: f.k, value: value === null || value === undefined ? "" : centsText(value, exp) });
      node.inputMode = "decimal";
      return { node, get: () => parseMoney(node.value, exp) };
    }
    case "times": {
      const node = el("input", { type: "text", name: f.k, value: (value || []).join(", ") });
      return { node, get: () => parseTimes(node.value) };
    }
    case "weekdays": {
      const boxes = DAYS.map(([d]) => el("input", { type: "checkbox", name: `day-${d}`, checked: (value || []).includes(d) }));
      const node = el("div", { className: "days" }, ...DAYS.map(([, text], i) => el("label", { className: "check" }, boxes[i], text)));
      return {
        node, wide: true, boxes,
        get: () => {
          const days = DAYS.map(([d], i) => (boxes[i].checked ? d : 0)).filter(Boolean);
          if (!days.length && !f.optional) throw new Error(STRINGS.pickDays);
          return days;
        },
      };
    }
    case "tables": {
      const rows = state.rows.tables || [];
      const areas = new Map((state.rows.areas || []).map((a) => [a.id, a.name]));
      const boxes = rows.map((t) => el("input", { type: "checkbox", name: `table-${t.id}`, checked: (value || []).includes(t.id) }));
      const kids = rows.map((t, i) => el("label", { className: "check" }, boxes[i], `${t.label} (${areas.get(t.area_id) || ""})`));
      const node = el("div", { className: "days" }, ...(kids.length ? kids : [el("span", { className: "muted", textContent: STRINGS.needTables })]));
      return { node, wide: true, boxes, get: () => rows.filter((t, i) => boxes[i].checked).map((t) => t.id) };
    }
    default: return textual("text", f, value);
  }
}

function textual(type, f, value) {
  const node = el("input", { type, name: f.k, value: value ?? "" });
  return { node, get: () => (f.nullable && node.value === "" ? null : node.value) };
}

// currencyExp is the number of decimals of the shop currency (status).
function currencyExp() {
  const n = state.status && state.status.currency_exp;
  return Number.isInteger(n) && n >= 0 && n <= 3 ? n : 2;
}

// centsText writes minor units as the decimal a person types: 1500 -> "15.00".
function centsText(cents, exp) {
  const digits = String(cents).padStart(exp + 1, "0");
  return exp === 0 ? digits : `${digits.slice(0, -exp)}.${digits.slice(-exp)}`;
}

// parseMoney turns "15", "15.5" or "15.50" into minor units with string math
// only: no float ever touches an amount.
function parseMoney(text, exp) {
  const m = /^(\d{1,8})(?:\.(\d{1,3}))?$/.exec(text.trim());
  if (!m || (m[2] || "").length > exp) throw new Error(STRINGS.badAmount);
  const cents = Number(m[1] + (m[2] || "").padEnd(exp, "0"));
  if (!Number.isSafeInteger(cents)) throw new Error(STRINGS.badAmount);
  return cents;
}

// parseTimes reads "18:00, 19:30" into ["18:00", "19:30"].
function parseTimes(text) {
  const times = text.split(",").map((x) => x.trim()).filter(Boolean);
  if (!times.length || !times.every((x) => /^([01][0-9]|2[0-3]):[0-5][0-9]$/.test(x))) throw new Error(STRINGS.badTimes);
  return times;
}

function defaults(kind) {
  if (kind === "services") {
    return {
      weekdays: [], first_seating: "12:00", last_seating: "14:30", turn_1_2: 90, turn_3_4: 90, turn_5_6: 120, turn_7_plus: 120,
      pacing_covers: 0, mode: "tables", covers_cap: null, walkin_pct: null,
    };
  }
  if (kind === "closures") return { service_id: null };
  if (kind === "rules") return { priority: 100, party_min: 1, kind: "deposit", online: true, weekdays: [] };
  if (kind === "experiences") return { weekdays: [], times: [] };
  return {};
}

// card is one row as a form: its fields, Save, and Delete for a saved row.
function card(kind, row, isNew) {
  const src = isNew ? defaults(kind) : row;
  const inputs = FIELDS[kind].map((f) => ({ f, c: control(f, src[f.k]) }));
  const byKey = Object.fromEntries(inputs.map((i) => [i.f.k, i.c]));
  if (kind === "services") {
    // covers mode needs a cap; tables mode has none
    const sync = () => {
      const covers = byKey.mode.node.value === "covers";
      byKey.covers_cap.node.disabled = !covers;
      if (!covers) byKey.covers_cap.node.value = "";
    };
    byKey.mode.node.addEventListener("change", sync);
    sync();
  }
  const kids = inputs.map(({ f, c }) => el("label", { className: c.wide ? "wide" : c.cls || "" }, f.label, c.node));
  const actions = el("div", { className: "actions" });
  kids.push(actions);
  if (readOnly(kind)) {
    // The rules decide what a guest pays: an editor sees them, the owner edits.
    for (const { c } of inputs) {
      c.node.disabled = true;
      for (const box of c.boxes || []) box.disabled = true;
    }
    const rec = el("div", { className: "rec readonly" }, ...kids);
    rec.inputs = byKey;
    return rec;
  }
  const rec = el("div", { className: isNew ? "rec new" : "rec" }, ...kids);
  actions.append(button(isNew ? STRINGS.add : STRINGS.save, async () => {
    let body;
    try {
      body = {};
      if (!isNew) body.id = row.id;
      for (const { f, c } of inputs) body[f.k] = c.get();
    } catch (e) { say(e.message, true); return; }
    if (await run(() => save(kind, body))) { say(STRINGS.saved); await reload(); }
  }));
  if (!isNew) {
    actions.append(confirmButton(STRINGS.delete, STRINGS.deleteArmed, STRINGS.deleteHint, async () => {
      if (await run(() => remove(kind, row.id))) { say(STRINGS.deleted); await reload(); }
    }));
  }
  rec.inputs = byKey;
  return rec;
}

// readOnly is true for a kind the signed-in role may look at but not change.
function readOnly(kind) {
  return kind === "rules" && !(state.status && state.status.role === "owner");
}

function section(kind) {
  const rows = state.rows[kind] || [];
  const recs = el("div", { className: "recs" }, ...rows.map((r) => card(kind, r, false)));
  const blocked = (kind === "tables" && !(state.rows.areas || []).length) ? STRINGS.needAreas : "";
  if (blocked) recs.append(el("p", { className: "muted", textContent: blocked }));
  else if (readOnly(kind)) recs.append(el("p", { className: "muted", textContent: STRINGS.ownerOnly }));
  else recs.append(card(kind, {}, true));
  return el("div", { className: "kind", id: `kind-${kind}` },
    el("h2", { textContent: TITLES[kind] }),
    el("p", { className: "muted", textContent: STRINGS.hint[kind] }),
    ...(state.truncated[kind] ? [el("p", { className: "muted truncated", textContent: STRINGS.truncated })] : []),
    recs);
}

function save(kind, row) { return api("POST", `/admin/setup/${kind}`, row); }
function remove(kind, id) { return api("POST", `/admin/setup/${kind}/${id}/delete`, null); }

// paymentsNotes are the lines above the setup: a warning when payments are set
// up but the Stripe keys are not, and the test mode badge.
function paymentsNotes() {
  const p = (state.status && state.status.payments) || {};
  const notes = [];
  if (p.rules + p.experiences > 0 && !p.keys_ready) notes.push(el("p", { className: "notice error pay-warning", textContent: STRINGS.payNoKeys }));
  if (p.test_mode) notes.push(el("p", { className: "badge test-mode", textContent: STRINGS.testMode }));
  return notes;
}

function render() { $("#panel-setup").replaceChildren(...paymentsNotes(), ...KINDS.map(section)); }

async function loadKind(kind) {
  const data = await api("GET", `/admin/setup/${kind}`);
  state.rows[kind] = data.rows || [];
  state.truncated[kind] = data.truncated === true;
}

// reload re-reads every list (areas and services feed the selects of tables
// and closed dates, tables feed combinations) and redraws.
async function reload() {
  await run(openSetup);
}

async function openSetup() {
  for (const k of KINDS) await loadKind(k);
  render();
}

// --- Menus: QR code posters. The poster mode hides everything but one card
// (the sandboxed page cannot call print); the browser prints it.

function posterCard(title, url, qr) {
  const ok = QR_PREFIX.test(qr || "");
  const caption = el("p", { className: "caption", hidden: true });
  const kids = [el("h3", { textContent: title })];
  if (url) kids.push(el("p", { className: "muted url", textContent: url }));
  if (ok) kids.push(el("img", { className: "qr", alt: `QR code for ${title}`, src: qr }));
  kids.push(caption);
  const card = el("article", { className: "menu-card" }, ...kids);
  card.caption = caption;
  if (ok) {
    const actions = el("div", { className: "actions" });
    actions.append(button(STRINGS.showPoster, () => enterPoster(card, "")));
    card.append(actions);
  }
  return card;
}

let poster = null;

function enterPoster(card, caption) {
  leavePoster();
  poster = card;
  card.classList.add("selected");
  card.caption.textContent = caption;
  card.caption.hidden = !caption;
  $("#poster-bar").hidden = false;
  $("body").classList.add("poster");
}

function leavePoster() {
  if (poster) {
    poster.classList.remove("selected");
    poster.caption.textContent = "";
    poster.caption.hidden = true;
    poster = null;
  }
  const bar = $("#poster-bar");
  if (bar) bar.hidden = true;
  $("body").classList.remove("poster");
}

function renderMenus() {
  const data = state.menus;
  const all = posterCard(STRINGS.allMenus, data.menu_url, data.qr);
  const cards = [];
  if (QR_PREFIX.test(data.qr || "")) cards.push(all);
  for (const m of data.menus || []) cards.push(posterCard(m.name || m.slug, m.url, m.qr));
  if (QR_PREFIX.test(data.qr || "") && state.tableLabels.length) {
    const pick = select(state.tableLabels.map((l) => [l, l]), state.tableLabels[0]);
    pick.name = "table-label";
    const tableCard = el("article", { className: "menu-card" }, el("h3", { textContent: STRINGS.tablePosters }), pick);
    const actions = el("div", { className: "actions" });
    actions.append(button(STRINGS.showPoster, () => enterPoster(all, STRINGS.tableCaption + pick.value)));
    tableCard.append(actions);
    tableCard.pick = pick;
    cards.splice(1, 0, tableCard);
  }
  const bar = el("div", { id: "poster-bar", className: "poster-bar", hidden: true },
    button(STRINGS.back, leavePoster, { className: "back" }),
    el("p", { className: "poster-hint", textContent: STRINGS.posterHint }));
  const intro = el("p", { className: "muted", textContent: (data.menus || []).length ? STRINGS.menusHint : STRINGS.noMenus });
  $("#panel-menus").replaceChildren(intro, bar, el("div", { className: "cards" }, ...cards));
}

async function openMenus() {
  say("");
  let data;
  try {
    data = await api("GET", "/admin/menus");
  } catch (e) {
    say(e.status === undefined || e.status === 503 ? STRINGS.grantEntities : e.message || STRINGS.unavailable, true);
    return;
  }
  state.menus = data;
  state.tableLabels = [];
  try {
    const tables = await api("GET", "/admin/setup/tables");
    state.tableLabels = (tables.rows || []).map((t) => t.label).filter(Boolean);
  } catch { /* no database: no table posters */ }
  if (data.no_address) say(STRINGS.noAddress);
  renderMenus();
}

// --- Bookings: one day with the money row. Amounts are shown from minor units
// as the server sent them; nothing is computed here and the server decides
// what may be charged or refunded.

const SYMBOLS = { EUR: "\u20ac", USD: "$", GBP: "\u00a3" };

// moneyText shows minor units for display only: 4000 with exp 2 is the euro sign and 40.
function moneyText(cents, cur, exp) {
  if (!Number.isSafeInteger(cents) || cents < 0) return "?";
  let t = centsText(cents, exp);
  if (exp > 0 && /^\d+\.0+$/.test(t)) t = t.slice(0, t.indexOf("."));
  return SYMBOLS[cur] ? SYMBOLS[cur] + t : `${t} ${cur}`;
}

function moneyRows(b, kinds, statuses) {
  return (b.money || []).filter((m) => kinds.includes(m.kind) && statuses.includes(m.status));
}

const sumOf = (rows) => rows.reduce((n, m) => n + m.amount, 0);

// moneyLine is the sentence under a booking: what the guest paid or agreed to.
function moneyLine(b, d) {
  const m = (cents) => moneyText(cents, b.currency || d.currency, d.exp);
  const parts = [];
  const feePaid = moneyRows(b, ["fee"], ["paid"]);
  if (feePaid.length) parts.push(STRINGS.feeCharged + m(sumOf(feePaid)));
  else if (moneyRows(b, ["fee"], ["requires_action"]).length) parts.push(STRINGS.feeLink + m(b.noshow_fee_cents));
  else if (b.pay_kind === "guarantee" && moneyRows(b, ["guarantee"], ["saved"]).length) parts.push(STRINGS.cardSaved + m(b.noshow_fee_cents) + STRINGS.feeSuffix);
  const deposit = moneyRows(b, ["deposit"], ["paid"]);
  if (deposit.length) parts.push(STRINGS.depositPaid + m(sumOf(deposit)) + STRINGS.takeOff);
  const prepaid = moneyRows(b, ["prepaid"], ["paid"]);
  if (prepaid.length) parts.push(STRINGS.paid + m(sumOf(prepaid)));
  if (b.refunded_cents > 0) parts.push(STRINGS.refunded + m(b.refunded_cents));
  return parts.join(". ");
}

function bookingRow(b, d) {
  const isOwner = state.status && state.status.role === "owner";
  const label = `${b.time} ${b.name || STRINGS.noName} ${b.party}${(b.tables || []).length ? " " + b.tables.join("+") : ""}`;
  const tag = b.status === "no_show" ? STRINGS.statusNoShow : b.status === "cancelled" ? STRINGS.statusCancelled : "";
  const buttons = [];
  const lock = (on) => buttons.forEach((x) => { x.disabled = on; });
  // act runs one desk action with the row locked, shows the outcome and reloads.
  const act = (method, path, body) => async () => {
    lock(true);
    try {
      const res = await run(() => api(method, path, body));
      if (res) {
        await run(() => openBookings(d.date));
        say(STRINGS.outcome[res.status] || res.status);
      }
    } finally { lock(false); }
  };
  if (b.status === "confirmed" && b.starts <= Date.now() / 1000) {
    buttons.push(confirmButton(STRINGS.noShow, STRINGS.noShowArmed, STRINGS.noShowHint, act("POST", `/admin/bookings/${b.id}/no-show`, { charge: false })));
  }
  if (b.chargeable) {
    const fee = moneyText(b.noshow_fee_cents, b.currency || d.currency, d.exp);
    buttons.push(confirmButton(`Charge ${fee}?`, STRINGS.chargeArmed, STRINGS.chargeHint, act("POST", `/admin/bookings/${b.id}/no-show`, { charge: true })));
  }
  if (isOwner && b.refundable) {
    buttons.push(confirmButton(STRINGS.refund, STRINGS.refundArmed, STRINGS.refundHint, act("POST", `/admin/bookings/${b.id}/refund`, {})));
  }
  return el("li", { className: "booking" },
    el("div", { className: "line", textContent: tag ? `${label} (${tag})` : label }),
    el("div", { className: "money muted", textContent: moneyLine(b, d) }),
    el("div", { className: "actions" }, ...buttons));
}

function renderBookings() {
  const d = state.bookings;
  const day = el("input", { type: "date", value: d.date });
  day.addEventListener("change", () => run(() => openBookings(day.value)));
  const list = el("ul", { className: "bookings" }, ...d.rows.map((b) => bookingRow(b, d)));
  const kids = [el("label", {}, STRINGS.dateLabel + " ", day)];
  kids.push(d.rows.length ? list : el("p", { className: "muted", textContent: STRINGS.noBookings }));
  if (d.truncated) kids.push(el("p", { className: "muted", textContent: STRINGS.bookingsMore }));
  $("#panel-bookings").replaceChildren(...kids);
}

async function openBookings(date) {
  let data;
  try {
    data = await api("GET", "/admin/bookings" + (date ? `?date=${encodeURIComponent(date)}` : ""));
  } catch (e) {
    say(e.status === undefined || e.status === 503 ? STRINGS.grantDb : e.message || STRINGS.unavailable, true);
    return;
  }
  const exp = Number.isInteger(data.currency_exp) && data.currency_exp >= 0 && data.currency_exp <= 3 ? data.currency_exp : 2;
  state.bookings = { date: data.date, currency: data.currency, exp, rows: data.rows || [], truncated: Boolean(data.truncated) };
  renderBookings();
}

function showTab(name) {
  leavePoster();
  for (const t of ["today", "setup", "bookings", "guests", "menus", "enquiries", "giftcards"]) {
    $(`#tab-${t}`).classList.toggle("active", t === name);
    $(`#panel-${t}`).hidden = t !== name;
  }
  if (name === "today") { say(""); return openToday(); }
  if (name === "guests") { say(""); return openGuests(); }
  if (name === "menus") return openMenus();
  if (name === "bookings") { say(""); return openBookings(state.bookings && state.bookings.date); }
  if (name === "enquiries") { say(""); return openEnquiries(); }
  if (name === "giftcards") { say(""); return openGiftcards(); }
  say("");
  return undefined;
}

const started = hatamoto.ready.then(async () => {
  $("#tab-today").addEventListener("click", () => showTab("today"));
  $("#tab-setup").addEventListener("click", () => showTab("setup"));
  $("#tab-guests").addEventListener("click", () => showTab("guests"));
  $("#tab-bookings").addEventListener("click", () => showTab("bookings"));
  $("#tab-menus").addEventListener("click", () => showTab("menus"));
  $("#tab-enquiries").addEventListener("click", () => showTab("enquiries"));
  $("#tab-giftcards").addEventListener("click", () => showTab("giftcards"));
  try {
    state.status = await api("GET", "/admin/status");
  } catch (e) {
    // A refused call (for example a missing capability) is reported like a 503.
    // Only Setup needs the database: Menus keeps working.
    const msg = e.status === undefined || e.status === 503 ? STRINGS.grantDb : e.message || STRINGS.unavailable;
    say(msg, true);
    $("#panel-setup").replaceChildren(el("p", { className: "muted", textContent: msg }));
    return;
  }
  await run(openSetup);
  // A venue that has set up its tables opens on Today.
  const c = state.status.counts || {};
  if (c.services > 0 && c.tables > 0) await showTab("today");
});

if (typeof module !== "undefined") {
  module.exports = { state, started, openSetup, openMenus, openBookings, showTab, section, save, remove, reload, confirmButton, FIELDS, KINDS, STRINGS, parseMoney, centsText };
}
