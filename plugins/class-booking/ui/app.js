// Class booking admin page: Front desk (desk.js), Customers (customers.js), Timetable, Rooms, Emails, Products and Stripe (owner) and the session detail.
// It runs in a sandboxed iframe and reaches the plugin only through the
// hatamoto bridge. Text is set with textContent or value, never as markup.
// The server sends local dates and times in the plugin's time zone, so this
// page does no time zone arithmetic.
const $ = (sel) => document.querySelector(sel);

const CONFIRM_MS = 4000;
const ARM_GUARD_MS = 400;

const STRINGS = {
  grantDb: "Grant the Database permission on the Permissions tab to finish setup.",
  unavailable: "Status unavailable right now.",
  loading: "Loading...",
  prevWeek: "< Earlier", thisWeek: "This week", nextWeek: "Later >", weekOf: "Week of",
  timesIn: "Times in", setZone: "Set the time zone in Settings first: class times are read in it.",
  attention: "Needs attention",
  classGone: "the class entry was deleted", teacherGone: "the instructor entry was deleted",
  keptTime: "kept as booked, the repeating class now differs (it has bookings)",
  addRule: "+ Repeating class", addOneOff: "+ One-off session",
  pickersDown: "The class and instructor lists could not be read. Try again in a moment.",
  noRooms: "Add a room on the Rooms tab first.",
  class: "Class", instructor: "Instructor", noInstructor: "None yet", room: "Room", weekday: "Day", start: "Starts",
  minutes: "Minutes", capacity: "Spaces", capacityHint: "room's", from: "From", until: "Until", date: "Date",
  save: "Save", cancel: "Close", edit: "Edit", deactivate: "Deactivate", deactivateArmed: "Confirm deactivate",
  deactivateHint: "Click Confirm deactivate: future classes with no bookings are removed.",
  delete: "Delete", deleteArmed: "Confirm delete", deleteHint: "Click Confirm delete to remove this room.",
  saved: "Saved.", deactivated: "Repeating class stopped.", sessionAdded: "Session added.", roomDeleted: "Room deleted.",
  keptList: "These classes have bookings, so they were left as they are, but the repeating class now differs",
  emptyWeek: "No classes this week.",
  rules: "Repeating classes", noRules: "No repeating classes yet.",
  rooms: "Rooms", noRoomsYet: "No rooms yet.", name: "Name", active: "Active", addRoom: "Add room", editRoom: "Edit room",
  booked: "booked", waitlist: "on the waitlist", back: "Back to the timetable",
  cover: "Cover instructor", change: "Change time or room", changed: "Class changed.", covered: "Instructor changed.",
  detached: "Moved or covered by hand: a change to the repeating class leaves it alone.",
  ruleChanged: "Its repeating class changed after it was booked.",
  emails: "Emails", emailsHint: "Change the subject and the opening text of each email. Leave a field empty to use the default. The class details and the links are always added by the plugin.",
  subject: "Subject", intro: "Opening text", useDefault: "Use the default", placeholders: "You can use", emailSaved: "Email saved.", emailReset: "Default restored.",
  signinPaused: "Sign-in links are paused: the hourly limit is reached. They resume in the next hour.",
  siteUnknown: "The site address is not known yet: create the /book page so sign-in emails and booking forms work.",
  emailKinds: {
    signin_link: "Sign-in link", booked: "Booked", cancelled: "Cancelled", late_cancel: "Late cancel",
    waitlist_joined: "Joined the waitlist", waitlist_promoted: "Spot opened (waitlist)", reminder: "Reminder",
    session_cancelled: "Class cancelled by you", purchase_receipt: "Receipt", membership_failed: "Membership payment failed", register_link: "Register link (to the instructor)",
  },
  products: "Products", noProducts: "No products yet.", addProduct: "+ Product", editProduct: "Edit product",
  kind: "Kind", price: "Price", classes: "Classes", valid: "Valid", appliesTo: "Applies to", stripeCol: "Stripe",
  kinds: { "drop-in": "Drop-in", pack: "Pack", intro: "Intro offer", membership: "Membership" },
  allClasses: "All classes", deskDays: "Desk days", oneCategory: "One category", category: "Category", categoryHint: "the class category, as on the class entry",
  credits: "Classes in it", validityDays: "Valid for (days)", allowanceCount: "Classes per period", allowancePeriod: "Period",
  periods: { week: "week", month: "month" }, unlimited: "Unlimited", perPeriod: "a",
  includes: "Includes each period", includeDays: "Desk days", includeHours: "Room hours", includeNone: "none", includeUnlimited: "Unlimited",
  unusedCredits: "Unused credits", unusedExpire: "Expire at renewal", unusedCarry: "Carry over up to", unusedAmount: "(days or hours)",
  memberDiscount: "Member discount", discountRooms: "Rooms (%)", discountDays: "Day passes (%)", memberInfo: "Member info",
  memberInfoHint: "Shown only to customers with an active plan, on My account.",
  syncStates: { synced: "Synced", pending: "Pending", off: "Off" },
  archive: "Archive", archiveArmed: "Confirm archive", archiveHint: "Click Confirm archive: the product is no longer sold. Past purchases keep it.",
  productSaved: "Product saved.", productPending: "Saved. Stripe is not up to date yet; it is retried every hour.", productArchived: "Product archived.",
  priceBad: "Enter the price as a number, for example 12.50.", inactive: "archived",
  stripeTab: "Stripe", keySet: "Secret key", webhookSet: "Webhook secret", yes: "Set", no: "Not set",
  modeLabel: "Mode", modeTest: "Test mode", modeLive: "Live mode: real cards are charged.", modeNone: "No key saved yet.",
  lastWebhook: "Last webhook seen", neverSeen: "None yet", webhookUrl: "Webhook endpoint (add your site address in front)",
  webhookEvents: "Events to select in Stripe", portalNote: "Save the customer portal settings once in Stripe (test mode too).",
  keysWhere: "Save the keys in this plugin's settings.", pendingProducts: "Products waiting for Stripe",
  cancelSession: "Cancel session", cancelSessionArmed: "Confirm cancel: everyone booked is emailed",
  cancelSessionHint: "Click Confirm cancel: the class is cancelled, everyone booked is emailed, and paid classes come back as credits.",
  sessionCancelled: "Class cancelled.",
};

// cancelledText is what the studio sees after cancelling a class: the counts
// from the server, singular for one.
function cancelledText(out) {
  const n = (k, one, many) => `${k} ${k === 1 ? one : many}`;
  return `${STRINGS.sessionCancelled} ${n(out.bookings, "booking", "bookings")} cancelled, ${n(out.credits, "credit", "credits")} given back.`;
}

const DAYS = ["Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"];

const state = { status: null, tab: "timetable", week: "", tt: null };

function el(tag, props = {}, ...kids) {
  const node = Object.assign(document.createElement(tag), props);
  for (const kid of kids) node.append(kid);
  return node;
}

function say(msg, isError) {
  const n = $("#notice");
  n.textContent = msg;
  n.classList.toggle("cb-error", Boolean(isError));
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

function labelled(text, control) { return el("label", {}, text, control); }

function select(options, value) {
  const s = el("select");
  for (const [v, text] of options) s.append(el("option", { value: String(v), textContent: text }));
  s.value = value === undefined || value === null ? "" : String(value);
  return s;
}

function dayMs(iso) {
  const [y, m, d] = String(iso).slice(0, 10).split("-").map(Number);
  return Date.UTC(y, m - 1, d);
}

function addDays(iso, n) { return new Date(dayMs(iso) + n * 86400000).toISOString().slice(0, 10); }

// niceDay renders "Wed 10 Dec" from a YYYY-MM-DD day.
function niceDay(iso) {
  return new Date(dayMs(iso)).toLocaleDateString("en-GB", { weekday: "short", day: "numeric", month: "short", timeZone: "UTC" });
}

function intOrNull(text) {
  const t = String(text).trim();
  return t === "" ? null : Number(t);
}

// ---- Tabs

const PANELS = ["desk", "customers", "timetable", "rooms", "instructors", "roomstoday", "emails", "products", "stripe", "session"];
const TABS = ["desk", "customers", "timetable", "rooms", "instructors", "roomstoday", "emails", "products", "stripe"];

function show(panel) {
  for (const name of PANELS) $(`#panel-${name}`).hidden = name !== panel;
  for (const tab of TABS) $(`#tab-${tab}`).classList.toggle("cb-active", tab === panel || (panel === "session" && tab === "timetable"));
}

async function showTab(tab) {
  state.tab = tab;
  say("");
  show(tab);
  await run({ desk: () => openDesk(), customers: () => openCustomers(), rooms: openRooms, instructors: openInstructors, roomstoday: () => openRoomsToday(), emails: openEmails, products: openProducts, stripe: openStripe }[tab] || openTimetable);
}

// ---- Timetable

async function loadTimetable() {
  state.tt = await api("GET", "/admin/timetable", null, state.week ? { week: state.week } : undefined);
  state.week = state.tt.week;
  return state.tt;
}

async function openTimetable() {
  const box = $("#panel-timetable");
  box.replaceChildren(p(STRINGS.loading, "cb-muted"));
  await loadTimetable();
  renderTimetable(box);
}

function roomName(id) {
  const r = (state.tt.rooms || []).find((x) => x.id === id);
  return r ? r.name : "";
}

function renderTimetable(box, extra) {
  const tt = state.tt;
  const nav = el("div", { className: "cb-row" },
    button(STRINGS.prevWeek, () => moveWeek(-7)),
    button(STRINGS.thisWeek, () => { state.week = ""; run(openTimetable); }),
    button(STRINGS.nextWeek, () => moveWeek(7)),
    el("strong", { textContent: `${STRINGS.weekOf} ${niceDay(tt.week)}` }));
  const zone = el("p", { className: "cb-muted", textContent: `${STRINGS.timesIn} ${tt.timezone}.` });
  if (tt.tz_is_default) zone.append(" ", el("strong", { textContent: STRINGS.setZone }));
  const formBox = el("div");
  const actions = el("div", { className: "cb-row" },
    button(STRINGS.addRule, () => formBox.replaceChildren(ruleForm(null, formBox)), { className: "cb-primary" }),
    button(STRINGS.addOneOff, () => formBox.replaceChildren(oneOffForm(formBox))));
  box.replaceChildren(nav, zone, attentionList(tt.attention), actions, formBox, ...(extra ? [extra] : []),
    weekGrid(tt), el("h2", { textContent: STRINGS.rules }), rulesTable(tt, formBox));
  if (typeof renderDeskDays === "function") {
    const days = el("div", { className: "cb-box" });
    renderDeskDays(days, tt);
    box.append(days);
  }
  if (typeof openClassRules === "function") box.append(openClassRules());
  if (tt.pickers_unavailable) box.prepend(p(STRINGS.pickersDown, "cb-notice cb-error"));
}

function moveWeek(days) {
  state.week = addDays(state.tt.week, days);
  run(openTimetable);
}

function attentionList(att) {
  const items = [];
  for (const r of (att && att.rules) || []) {
    if (r.class_missing) items.push(`${r.class_name || "Class"}: ${STRINGS.classGone}`);
    if (r.instructor_missing) items.push(`${r.class_name || "Class"}: ${STRINGS.teacherGone}`);
  }
  for (const s of (att && att.sessions) || []) {
    if (s.rule_changed) items.push(`${s.class_name} ${s.date}: ${STRINGS.keptTime}`);
  }
  if (!items.length) return el("span");
  const ul = el("ul", { className: "cb-attention" });
  for (const text of items) ul.append(el("li", { textContent: text }));
  return el("div", {}, el("strong", { textContent: STRINGS.attention }), ul);
}

// weekGrid has one row per distinct start time and one column per day.
function weekGrid(tt) {
  if (!tt.sessions.length) return p(STRINGS.emptyWeek, "cb-muted");
  const days = DAYS.map((_, i) => addDays(tt.week, i));
  const times = [...new Set(tt.sessions.map((s) => s.start))].sort();
  const head = el("tr", {}, el("th", { className: "cb-time" }), ...days.map((d) => el("th", { textContent: niceDay(d) })));
  const rows = times.map((t) => {
    const tr = el("tr", {}, el("td", { className: "cb-time", textContent: t }));
    for (const d of days) {
      const td = el("td");
      for (const s of tt.sessions.filter((x) => x.date === d && x.start === t)) td.append(slot(s));
      tr.append(td);
    }
    return tr;
  });
  return el("div", { className: "cb-scroll" }, el("table", { className: "cb-grid" }, el("thead", {}, head), el("tbody", {}, ...rows)));
}

function slot(s) {
  const who = s.instructor_name ? ` - ${s.instructor_name}` : "";
  const b = button(`${s.class_name}${who}`, () => run(() => openSession(s.id)), { className: "cb-slot" });
  b.classList.toggle("cb-cancelled", s.status === "cancelled");
  b.classList.toggle("cb-detached", s.detached);
  b.append(el("small", { textContent: `${roomName(s.room_id)} ${s.booked}/${s.capacity}${s.status === "cancelled" ? " cancelled" : ""}` }));
  return b;
}

function rulesTable(tt, formBox) {
  const classRules = tt.rules.filter((r) => r.kind !== "day");
  if (!classRules.length) return p(STRINGS.noRules, "cb-muted");
  const rows = classRules.map((r) => el("tr", {},
    el("td", { textContent: DAYS[r.weekday - 1] }),
    el("td", { textContent: r.start_local }),
    el("td", { textContent: r.class_name + (r.class_missing ? ` (${STRINGS.classGone})` : "") }),
    el("td", { textContent: r.instructor_name + (r.instructor_missing ? ` (${STRINGS.teacherGone})` : "") }),
    el("td", { textContent: roomName(r.room_id) }),
    el("td", { className: "cb-actions" },
      button(STRINGS.edit, () => formBox.replaceChildren(ruleForm(r, formBox))),
      confirmButton(STRINGS.deactivate, STRINGS.deactivateArmed, STRINGS.deactivateHint, () => run(() => stopRule(r.id))))));
  return el("div", { className: "cb-scroll" }, el("table", { className: "cb-rules" }, el("tbody", {}, ...rows)));
}

function keptNote(kept) {
  if (!kept || !kept.length) return null;
  const ul = el("ul");
  for (const k of kept) ul.append(el("li", { textContent: `${k.date} ${k.start}` }));
  return el("div", { className: "cb-hint" }, p(`${STRINGS.keptList}:`), ul);
}

async function stopRule(id) {
  const out = await api("POST", `/admin/rules/${id}/delete`, {});
  await loadTimetable();
  say(STRINGS.deactivated);
  renderTimetable($("#panel-timetable"), keptNote(out.kept));
}

function classOptions(tt, current, currentName) {
  const opts = (tt.classes || []).map((c) => [c.id, c.name]);
  if (current && !opts.some(([id]) => id === current)) opts.unshift([current, currentName || current]);
  return opts;
}

function instructorOptions(tt, current, currentName) {
  const opts = [["", STRINGS.noInstructor], ...(tt.instructors || []).map((c) => [c.id, c.name])];
  if (current && !opts.some(([id]) => id === current)) opts.push([current, currentName || current]);
  return opts;
}

function roomOptions(tt) { return (tt.rooms || []).filter((r) => r.active).map((r) => [r.id, r.name]); }

// ruleForm adds a repeating class, or edits r.
function ruleForm(r, formBox) {
  const tt = state.tt;
  if (!roomOptions(tt).length) return p(STRINGS.noRooms, "cb-hint");
  const f = {
    class: select(classOptions(tt, r && r.class_id, r && r.class_name), r ? r.class_id : (tt.classes[0] || {}).id),
    teacher: select(instructorOptions(tt, r && r.instructor_id, r && r.instructor_name), r ? r.instructor_id || "" : ""),
    room: select(roomOptions(tt), r ? r.room_id : roomOptions(tt)[0][0]),
    day: select(DAYS.map((d, i) => [i + 1, d]), r ? r.weekday : 1),
    start: el("input", { type: "time", value: r ? r.start_local : "07:00" }),
    minutes: el("input", { type: "number", min: 5, max: 480, value: r ? r.duration_minutes : 60 }),
    capacity: el("input", { type: "number", min: 1, max: 500, value: r && r.capacity ? r.capacity : "", placeholder: STRINGS.capacityHint }),
    from: el("input", { type: "date", value: r ? r.valid_from : "" }),
    until: el("input", { type: "date", value: r && r.valid_until ? r.valid_until : "" }),
  };
  const submit = button(STRINGS.save, () => run(async () => {
    const out = await api("POST", "/admin/rules", {
      id: r ? r.id : 0, class_id: f.class.value, instructor_id: f.teacher.value, room_id: Number(f.room.value),
      weekday: Number(f.day.value), start_local: f.start.value, duration_minutes: Number(f.minutes.value),
      capacity: intOrNull(f.capacity.value), valid_from: f.from.value, valid_until: f.until.value,
    });
    formBox.replaceChildren();
    await loadTimetable();
    say(STRINGS.saved);
    renderTimetable($("#panel-timetable"), keptNote(out.kept));
  }), { className: "cb-primary" });
  return el("div", { className: "cb-box" }, el("form", { className: "cb-form", onsubmit: (e) => e.preventDefault() },
    labelled(STRINGS.class, f.class), labelled(STRINGS.instructor, f.teacher), labelled(STRINGS.room, f.room),
    labelled(STRINGS.weekday, f.day), labelled(STRINGS.start, f.start), labelled(STRINGS.minutes, f.minutes),
    labelled(STRINGS.capacity, f.capacity), labelled(STRINGS.from, f.from), labelled(STRINGS.until, f.until),
    submit, button(STRINGS.cancel, () => formBox.replaceChildren())));
}

// oneOffForm adds one class on one day.
function oneOffForm(formBox) {
  const tt = state.tt;
  if (!roomOptions(tt).length) return p(STRINGS.noRooms, "cb-hint");
  const f = {
    class: select(classOptions(tt), (tt.classes[0] || {}).id),
    teacher: select(instructorOptions(tt), ""),
    room: select(roomOptions(tt), roomOptions(tt)[0][0]),
    date: el("input", { type: "date", value: addDays(tt.week, 0) }),
    start: el("input", { type: "time", value: "18:00" }),
    minutes: el("input", { type: "number", min: 5, max: 480, value: 60 }),
    capacity: el("input", { type: "number", min: 1, max: 500, placeholder: STRINGS.capacityHint }),
  };
  const submit = button(STRINGS.save, () => run(async () => {
    await api("POST", "/admin/sessions", {
      class_id: f.class.value, instructor_id: f.teacher.value, room_id: Number(f.room.value), date: f.date.value,
      start: f.start.value, minutes: Number(f.minutes.value), capacity: intOrNull(f.capacity.value),
    });
    formBox.replaceChildren();
    state.week = f.date.value;
    await loadTimetable();
    renderTimetable($("#panel-timetable"));
    say(STRINGS.sessionAdded);
  }), { className: "cb-primary" });
  return el("div", { className: "cb-box" }, el("form", { className: "cb-form", onsubmit: (e) => e.preventDefault() },
    labelled(STRINGS.class, f.class), labelled(STRINGS.instructor, f.teacher), labelled(STRINGS.room, f.room),
    labelled(STRINGS.date, f.date), labelled(STRINGS.start, f.start), labelled(STRINGS.minutes, f.minutes),
    labelled(STRINGS.capacity, f.capacity), submit, button(STRINGS.cancel, () => formBox.replaceChildren())));
}

// ---- Session detail

async function openSession(id) {
  const box = $("#panel-session");
  const out = await api("GET", `/admin/sessions/${id}`);
  const s = out.session;
  if (!state.tt) await loadTimetable();
  show("session");
  const facts = el("dl", { className: "cb-facts" });
  const fact = (k, v) => facts.append(el("dt", { textContent: k }), el("dd", { textContent: v }));
  fact(STRINGS.class, s.class_name);
  fact(STRINGS.instructor, s.instructor_name || STRINGS.noInstructor);
  fact(STRINGS.room, s.room_name);
  fact(STRINGS.date, `${niceDay(s.date)} ${s.start} - ${s.end}`);
  fact(STRINGS.booked, `${s.booked} / ${s.capacity}`);
  fact(STRINGS.waitlist, String(s.waitlist));
  const notes = [];
  if (s.detached) notes.push(p(STRINGS.detached, "cb-muted"));
  if (s.rule_changed) notes.push(p(STRINGS.ruleChanged, "cb-muted"));
  box.replaceChildren(
    button(STRINGS.back, () => { show("timetable"); run(openTimetable); }),
    el("h2", { textContent: `${niceDay(s.date)} ${s.start} ${s.class_name}` }), facts, ...notes,
    coverForm(s), changeForm(s), ...(s.status === "cancelled" ? [] : [cancelBox(s)]));
}

// cancelBox cancels the class: the server cancels every booking, gives paid
// classes back as credits and emails the booked.
function cancelBox(s) {
  return el("div", { className: "cb-box" }, el("h2", { textContent: STRINGS.cancelSession }),
    confirmButton(STRINGS.cancelSession, STRINGS.cancelSessionArmed, STRINGS.cancelSessionHint, () => run(async () => {
      const out = await api("POST", `/admin/sessions/${s.id}/cancel`, {});
      state.tt = null;
      await openSession(s.id);
      say(out.cancelled ? cancelledText(out) : STRINGS.sessionCancelled);
    })));
}

function coverForm(s) {
  const teacher = select(instructorOptions(state.tt, s.instructor_id, s.instructor_name), s.instructor_id || "");
  return el("div", { className: "cb-box" }, el("h2", { textContent: STRINGS.cover }), el("form", { className: "cb-form", onsubmit: (e) => e.preventDefault() },
    labelled(STRINGS.instructor, teacher),
    button(STRINGS.save, () => run(async () => {
      await api("POST", `/admin/sessions/${s.id}/cover`, { instructor_id: teacher.value });
      await openSession(s.id);
      say(STRINGS.covered);
    }), { className: "cb-primary", disabled: s.status !== "scheduled" })));
}

function changeForm(s) {
  const f = {
    date: el("input", { type: "date", value: s.date }),
    start: el("input", { type: "time", value: s.start }),
    minutes: el("input", { type: "number", min: 5, max: 480, value: Math.round((new Date(s.ends_at) - new Date(s.starts_at)) / 60000) }),
    room: select(roomOptions(state.tt), s.room_id),
  };
  return el("div", { className: "cb-box" }, el("h2", { textContent: STRINGS.change }), el("form", { className: "cb-form", onsubmit: (e) => e.preventDefault() },
    labelled(STRINGS.date, f.date), labelled(STRINGS.start, f.start), labelled(STRINGS.minutes, f.minutes), labelled(STRINGS.room, f.room),
    button(STRINGS.save, () => run(async () => {
      await api("POST", `/admin/sessions/${s.id}`, {
        date: f.date.value, start: f.start.value, minutes: Number(f.minutes.value), room_id: Number(f.room.value),
      });
      await loadTimetable();
      await openSession(s.id);
      say(STRINGS.changed);
    }), { className: "cb-primary", disabled: s.status !== "scheduled" })));
}

// ---- Rooms

async function openRooms() {
  const box = $("#panel-rooms");
  box.replaceChildren(p(STRINGS.loading, "cb-muted"));
  const out = await api("GET", "/admin/rooms");
  state.roomsMeta = { currency: out.currency, stepDefault: out.step_default };
  renderRooms(box, out.rooms);
}

function renderRooms(box, rooms) {
  const formBox = el("div");
  const rows = rooms.flatMap((r) => {
    const tr = el("tr", {},
    el("td", { textContent: r.name }), el("td", { textContent: String(r.capacity) }), el("td", { textContent: r.active ? "Yes" : "No" }),
    el("td", { className: "cb-actions" },
      button(STRINGS.edit, () => formBox.replaceChildren(roomForm(r, formBox))),
      confirmButton(STRINGS.delete, STRINGS.deleteArmed, STRINGS.deleteHint, () => run(async () => {
        await api("POST", `/admin/rooms/${r.id}/delete`, {});
        say(STRINGS.roomDeleted);
        await openRooms();
        state.tt = null;
      }))));
    return [tr, typeof renderArrival === "function" ? renderArrival(tr, r) : null, typeof renderHourly === "function" ? renderHourly(tr, r) : null].filter(Boolean);
  });
  const table = rooms.length
    ? el("table", {}, el("thead", {}, el("tr", {}, el("th", { textContent: STRINGS.name }), el("th", { textContent: STRINGS.capacity }), el("th", { textContent: STRINGS.active }), el("th"))), el("tbody", {}, ...rows))
    : p(STRINGS.noRoomsYet, "cb-muted");
  box.replaceChildren(el("h2", { textContent: STRINGS.rooms }), table,
    el("div", { className: "cb-row" }, button(STRINGS.addRoom, () => formBox.replaceChildren(roomForm(null, formBox)), { className: "cb-primary" })), formBox);
}

function roomForm(r, formBox) {
  const f = {
    name: el("input", { type: "text", maxLength: 80, value: r ? r.name : "" }),
    capacity: el("input", { type: "number", min: 1, max: 500, value: r ? r.capacity : 12 }),
    active: el("input", { type: "checkbox", checked: r ? r.active : true }),
  };
  return el("div", { className: "cb-box" }, el("h2", { textContent: r ? STRINGS.editRoom : STRINGS.addRoom }), el("form", { className: "cb-form", onsubmit: (e) => e.preventDefault() },
    labelled(STRINGS.name, f.name), labelled(STRINGS.capacity, f.capacity), labelled(STRINGS.active, f.active),
    button(STRINGS.save, () => run(async () => {
      await api("POST", "/admin/rooms", { id: r ? r.id : 0, name: f.name.value.trim(), capacity: Number(f.capacity.value), active: f.active.checked });
      formBox.replaceChildren();
      state.tt = null;
      say(STRINGS.saved);
      await openRooms();
    }), { className: "cb-primary" }),
    button(STRINGS.cancel, () => formBox.replaceChildren())));
}

// ---- Emails (owner)

async function openEmails() {
  const box = $("#panel-emails");
  box.replaceChildren(p(STRINGS.loading, "cb-muted"));
  const out = await api("GET", "/admin/emails");
  renderEmails(box, out);
}

function renderEmails(box, out) {
  const cards = out.kinds.map((k) => emailCard(k, box));
  box.replaceChildren(el("h2", { textContent: STRINGS.emails }), p(STRINGS.emailsHint, "cb-hint"),
    p(`${STRINGS.placeholders}: ${out.placeholders.join(" ")}`, "cb-muted"), ...cards);
}

function emailCard(k, box) {
  const subject = el("input", { type: "text", maxLength: 200, value: k.subject, placeholder: k.default_subject });
  const intro = el("textarea", { rows: 4, maxLength: 2000, value: k.intro, placeholder: k.default_intro });
  const save = (subjectText, introText, done) => run(async () => {
    await api("POST", "/admin/emails", { kind: k.kind, subject: subjectText, intro: introText });
    await openEmails();
    say(done);
  });
  return el("div", { className: "cb-box" }, el("h3", { textContent: STRINGS.emailKinds[k.kind] || k.kind }),
    el("form", { className: "cb-form", onsubmit: (e) => e.preventDefault() },
      labelled(STRINGS.subject, subject), labelled(STRINGS.intro, intro),
      button(STRINGS.save, () => save(subject.value.trim(), intro.value.trim(), STRINGS.emailSaved), { className: "cb-primary" }),
      button(STRINGS.useDefault, () => save("", "", STRINGS.emailReset))));
}

// ---- Products (owner)

const ZERO_DECIMAL = ["BIF", "CLP", "DJF", "GNF", "JPY", "KMF", "KRW", "MGA", "PYG", "RWF", "UGX", "VND", "VUV", "XAF", "XOF", "XPF"];
const THREE_DECIMAL = ["BHD", "JOD", "KWD", "OMR", "TND"];

function exponent(currency) {
  const c = String(currency).toUpperCase();
  return ZERO_DECIMAL.includes(c) ? 0 : THREE_DECIMAL.includes(c) ? 3 : 2;
}

// toMinor turns "12.50" into minor units without floating point; null when
// the text is not a price of that currency.
function toMinor(text, currency) {
  const exp = exponent(currency);
  const m = /^(\d{1,9})(?:\.(\d+))?$/.exec(String(text).trim().replace(",", "."));
  if (!m || (m[2] || "").length > exp) return null;
  return Number(m[1] + (m[2] || "").padEnd(exp, "0"));
}

function fromMinor(cents, currency) {
  const exp = exponent(currency);
  if (exp === 0) return String(cents);
  const s = String(cents).padStart(exp + 1, "0");
  return `${s.slice(0, -exp)}.${s.slice(-exp)}`;
}

function appliesText(a) { return a === "all" ? STRINGS.allClasses : a === "kind:day" ? STRINGS.deskDays : a.replace(/^category:/, ""); }

function classesText(pr) {
  if (pr.kind === "membership") return pr.allowance_count === null ? STRINGS.unlimited : `${pr.allowance_count} ${STRINGS.perPeriod} ${pr.allowance_period}`;
  return pr.credits === null ? "" : String(pr.credits);
}

async function openProducts() {
  const box = $("#panel-products");
  box.replaceChildren(p(STRINGS.loading, "cb-muted"));
  const out = await api("GET", "/admin/products");
  renderProducts(box, out);
}

function renderProducts(box, out) {
  const formBox = el("div");
  const rows = out.products.map((pr) => el("tr", {},
    el("td", { textContent: pr.name + (pr.active ? "" : ` (${STRINGS.inactive})`) }),
    el("td", { textContent: STRINGS.kinds[pr.kind] || pr.kind }),
    el("td", { textContent: `${pr.currency} ${fromMinor(pr.price_cents, pr.currency)}` }),
    el("td", { textContent: classesText(pr) }),
    el("td", { textContent: pr.validity }),
    el("td", { textContent: appliesText(pr.applies_to) }),
    el("td", { textContent: STRINGS.syncStates[pr.stripe] || pr.stripe }),
    el("td", { className: "cb-actions" },
      button(STRINGS.edit, () => formBox.replaceChildren(productForm(pr, out.currency, formBox))),
      ...(pr.active ? [confirmButton(STRINGS.archive, STRINGS.archiveArmed, STRINGS.archiveHint, () => run(async () => {
        await api("POST", `/admin/products/${pr.id}/archive`, {});
        say(STRINGS.productArchived);
        await openProducts();
      }))] : []))));
  const head = el("tr", {}, ...[STRINGS.name, STRINGS.kind, STRINGS.price, STRINGS.classes, STRINGS.valid, STRINGS.appliesTo, STRINGS.stripeCol, ""].map((t) => el("th", { textContent: t })));
  const table = out.products.length
    ? el("div", { className: "cb-scroll" }, el("table", {}, el("thead", {}, head), el("tbody", {}, ...rows)))
    : p(STRINGS.noProducts, "cb-muted");
  box.replaceChildren(el("h2", { textContent: STRINGS.products }), table,
    el("div", { className: "cb-row" }, button(STRINGS.addProduct, () => formBox.replaceChildren(productForm(null, out.currency, formBox)), { className: "cb-primary" })), formBox);
}

// productForm adds a product, or edits pr (its kind stays). The price is typed
// as a decimal and sent in minor units.
function productForm(pr, currency, formBox) {
  const cur = pr ? pr.currency : currency;
  const isDay = pr && pr.applies_to === "kind:day";
  const category = pr && pr.applies_to !== "all" && !isDay ? pr.applies_to.replace(/^category:/, "") : "";
  const f = {
    name: el("input", { type: "text", maxLength: 120, value: pr ? pr.name : "" }),
    kind: select(Object.entries(STRINGS.kinds), pr ? pr.kind : "pack"),
    price: el("input", { type: "text", inputMode: "decimal", size: 8, value: pr ? fromMinor(pr.price_cents, cur) : "" }),
    credits: el("input", { type: "number", min: 1, max: 1000, value: pr && pr.credits !== null ? pr.credits : "" }),
    validity: el("input", { type: "number", min: 1, max: 3650, value: pr && pr.validity_days !== null ? pr.validity_days : "" }),
    count: el("input", { type: "number", min: 1, max: 1000, value: pr && pr.allowance_count !== null ? pr.allowance_count : "", placeholder: STRINGS.unlimited }),
    period: select(Object.entries(STRINGS.periods), pr && pr.allowance_period ? pr.allowance_period : "month"),
    scope: select([["all", STRINGS.allClasses], ["category", STRINGS.oneCategory], ["day", STRINGS.deskDays]], isDay ? "day" : category ? "category" : "all"),
    category: el("input", { type: "text", maxLength: 80, value: category, placeholder: STRINGS.categoryHint }),
  };
  if (pr) f.kind.disabled = true;
  // Membership plans: what each paid period includes, member discounts and info (owner only, like the whole form).
  const has = (list, key, k) => (pr && pr[list] || []).find((x) => x[key] === k);
  const grantRow = (k) => {
    const g = has("includes", "kind", k);
    const qty = el("input", { type: "number", min: 1, max: 10000, value: g && g.quantity !== null ? g.quantity : "", placeholder: STRINGS.includeNone });
    const unl = el("input", { type: "checkbox", checked: Boolean(g && g.quantity === null) });
    unl.addEventListener("change", () => { qty.disabled = unl.checked; });
    qty.disabled = unl.checked;
    return { qty, unl, kind: k };
  };
  const plan = {
    day: grantRow("day"), hour: grantRow("hour"),
    carry: el("input", { type: "number", min: 0, max: 10000, value: "" }),
    keep: select([["expire", STRINGS.unusedExpire], ["carry", STRINGS.unusedCarry]], "expire"),
    room: el("input", { type: "number", min: 1, max: 100, value: (has("discounts", "applies_to", "room") || {}).percent || "" }),
    daypass: el("input", { type: "number", min: 1, max: 100, value: (has("discounts", "applies_to", "day") || {}).percent || "" }),
    info: el("textarea", { rows: 4, maxLength: 2000, value: pr && pr.member_info ? pr.member_info : "", title: STRINGS.memberInfoHint }),
  };
  const cap = ((pr && pr.includes) || []).map((g) => g.rollover_cap).find((c) => c !== null && c !== undefined);
  if (cap !== undefined) { plan.keep.value = "carry"; plan.carry.value = cap; }
  const planBox = el("div", {},
    labelled(STRINGS.includes, el("span", {},
      labelled(STRINGS.includeDays, plan.day.qty), labelled(STRINGS.includeUnlimited, plan.day.unl),
      labelled(STRINGS.includeHours, plan.hour.qty), labelled(STRINGS.includeUnlimited, plan.hour.unl))),
    labelled(STRINGS.unusedCredits, el("span", {}, plan.keep, plan.carry)),
    labelled(STRINGS.memberDiscount, el("span", {}, labelled(STRINGS.discountRooms, plan.room), labelled(STRINGS.discountDays, plan.daypass))),
    labelled(STRINGS.memberInfo, plan.info));
  const syncPlan = () => { planBox.hidden = f.kind.value !== "membership"; plan.carry.hidden = plan.keep.value !== "carry"; };
  f.kind.addEventListener("change", syncPlan);
  plan.keep.addEventListener("change", syncPlan);
  const planBody = () => {
    const carry = plan.keep.value === "carry" ? intOrNull(plan.carry.value) ?? 0 : null;
    const includes = [plan.day, plan.hour].map((g) => ({ kind: g.kind, quantity: g.unl.checked ? null : intOrNull(g.qty.value), unlimited: g.unl.checked }))
      .filter((g) => g.unlimited || g.quantity !== null)
      .map((g) => ({ kind: g.kind, quantity: g.quantity, rollover_cap: g.quantity === null ? null : carry }));
    const discounts = [["room", plan.room], ["day", plan.daypass]].filter(([, i]) => intOrNull(i.value) !== null).map(([a, i]) => ({ applies_to: a, percent: Number(i.value) }));
    return { includes, discounts, member_info: plan.info.value.trim() };
  };
  // Desk days are sold as a drop-in or a pack only.
  const syncScope = () => {
    const ok = f.kind.value === "drop-in" || f.kind.value === "pack";
    f.scope.querySelector('option[value="day"]').disabled = !ok;
    if (!ok && f.scope.value === "day") f.scope.value = "all";
  };
  f.kind.addEventListener("change", syncScope);
  syncScope();
  syncPlan();
  const submit = button(STRINGS.save, () => run(async () => {
    const cents = toMinor(f.price.value, cur);
    if (cents === null) { say(STRINGS.priceBad, true); return; }
    const kind = f.kind.value;
    const out = await api("POST", "/admin/products", {
      id: pr ? pr.id : 0, name: f.name.value.trim(), kind, price_cents: cents,
      credits: kind === "membership" ? null : kind === "drop-in" ? 1 : intOrNull(f.credits.value),
      validity_days: kind === "membership" ? null : intOrNull(f.validity.value),
      allowance_count: kind === "membership" ? intOrNull(f.count.value) : null,
      allowance_period: kind === "membership" && intOrNull(f.count.value) !== null ? f.period.value : null,
      applies_to: f.scope.value === "category" ? `category:${f.category.value.trim()}` : f.scope.value === "day" ? "kind:day" : "all",
      active: pr ? pr.active : true,
      ...(kind === "membership" ? planBody() : {}),
    });
    formBox.replaceChildren();
    await openProducts();
    say(out.stripe === "pending" ? STRINGS.productPending : STRINGS.productSaved);
  }), { className: "cb-primary" });
  return el("div", { className: "cb-box" }, el("h2", { textContent: pr ? STRINGS.editProduct : STRINGS.addProduct }), el("form", { className: "cb-form", onsubmit: (e) => e.preventDefault() },
    labelled(STRINGS.name, f.name), labelled(STRINGS.kind, f.kind), labelled(`${STRINGS.price} (${cur})`, f.price),
    labelled(STRINGS.credits, f.credits), labelled(STRINGS.validityDays, f.validity),
    labelled(STRINGS.allowanceCount, f.count), labelled(STRINGS.allowancePeriod, f.period),
    planBox,
    labelled(STRINGS.appliesTo, f.scope), labelled(STRINGS.category, f.category),
    submit, button(STRINGS.cancel, () => formBox.replaceChildren())));
}

// ---- Stripe (owner)

async function openStripe() {
  const box = $("#panel-stripe");
  box.replaceChildren(p(STRINGS.loading, "cb-muted"));
  const out = await api("GET", "/admin/stripe");
  const facts = el("dl", { className: "cb-facts" });
  const fact = (k, v) => facts.append(el("dt", { textContent: k }), el("dd", { textContent: v }));
  fact(STRINGS.keySet, out.secret_key_set ? STRINGS.yes : STRINGS.no);
  fact(STRINGS.webhookSet, out.webhook_secret_set ? STRINGS.yes : STRINGS.no);
  fact(STRINGS.modeLabel, out.mode === "live" ? STRINGS.modeLive : out.mode === "test" ? STRINGS.modeTest : STRINGS.modeNone);
  fact(STRINGS.lastWebhook, out.last_webhook_at ? new Date(out.last_webhook_at).toLocaleString("en-GB") : STRINGS.neverSeen);
  fact(STRINGS.pendingProducts, String(out.products_pending));
  const events = el("ul");
  for (const e of out.events) events.append(el("li", { textContent: e }));
  box.replaceChildren(el("h2", { textContent: STRINGS.stripeTab }), p(STRINGS.keysWhere, "cb-hint"), facts,
    ...(out.mode === "live" ? [p(STRINGS.modeLive, "cb-notice cb-error")] : []),
    el("h3", { textContent: STRINGS.webhookUrl }), el("code", { textContent: out.webhook_path }),
    el("h3", { textContent: STRINGS.webhookEvents }), events, p(STRINGS.portalNote, "cb-hint"));
}

// ---- Startup

$("#tab-timetable").addEventListener("click", () => showTab("timetable"));
$("#tab-rooms").addEventListener("click", () => showTab("rooms"));
$("#tab-instructors").addEventListener("click", () => showTab("instructors"));
$("#tab-emails").addEventListener("click", () => showTab("emails"));
$("#tab-products").addEventListener("click", () => showTab("products"));
$("#tab-stripe").addEventListener("click", () => showTab("stripe"));

// flags shows what stops customers from signing in, above every tab.
function showFlags(status) {
  const lines = [];
  if (status.signin_paused) lines.push(STRINGS.signinPaused);
  if (status.site_url_known === false) lines.push(STRINGS.siteUnknown);
  const n = $("#flags");
  n.textContent = lines.join(" ");
  n.hidden = lines.length === 0;
}

hatamoto.ready.then(async () => {
  try {
    state.status = await api("GET", "/admin/status");
  } catch (e) {
    // A refused call (for example a missing capability) is reported like a 503.
    say(e.status === undefined || e.status === 503 ? STRINGS.grantDb : e.message || STRINGS.unavailable, true);
    for (const tab of TABS) $(`#tab-${tab}`).hidden = true;
    return;
  }
  for (const tab of ["emails", "products", "stripe"]) $(`#tab-${tab}`).hidden = state.status.role !== "owner";
  showFlags(state.status);
  await showTab("desk");
});
