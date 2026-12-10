// Class booking admin page: Timetable, Rooms, Emails (owner) and the session detail.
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
  },
};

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

const PANELS = ["timetable", "rooms", "emails", "session"];
const TABS = ["timetable", "rooms", "emails"];

function show(panel) {
  for (const name of PANELS) $(`#panel-${name}`).hidden = name !== panel;
  for (const tab of TABS) $(`#tab-${tab}`).classList.toggle("cb-active", tab === panel || (panel === "session" && tab === "timetable"));
}

async function showTab(tab) {
  state.tab = tab;
  say("");
  show(tab);
  await run({ rooms: openRooms, emails: openEmails }[tab] || openTimetable);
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
  if (!tt.rules.length) return p(STRINGS.noRules, "cb-muted");
  const rows = tt.rules.map((r) => el("tr", {},
    el("td", { textContent: DAYS[r.weekday - 1] }),
    el("td", { textContent: r.start_local }),
    el("td", { textContent: r.class_name + (r.class_missing ? ` (${STRINGS.classGone})` : "") }),
    el("td", { textContent: r.instructor_name + (r.instructor_missing ? ` (${STRINGS.teacherGone})` : "") }),
    el("td", { textContent: roomName(r.room_id) }),
    el("td", { className: "cb-actions" },
      button(STRINGS.edit, () => formBox.replaceChildren(ruleForm(r, formBox))),
      confirmButton(STRINGS.deactivate, STRINGS.deactivateArmed, STRINGS.deactivateHint, () => run(() => stopRule(r.id))))));
  return el("div", { className: "cb-scroll" }, el("table", {}, el("tbody", {}, ...rows)));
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
    coverForm(s), changeForm(s));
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
  renderRooms(box, out.rooms);
}

function renderRooms(box, rooms) {
  const formBox = el("div");
  const rows = rooms.map((r) => el("tr", {},
    el("td", { textContent: r.name }), el("td", { textContent: String(r.capacity) }), el("td", { textContent: r.active ? "Yes" : "No" }),
    el("td", { className: "cb-actions" },
      button(STRINGS.edit, () => formBox.replaceChildren(roomForm(r, formBox))),
      confirmButton(STRINGS.delete, STRINGS.deleteArmed, STRINGS.deleteHint, () => run(async () => {
        await api("POST", `/admin/rooms/${r.id}/delete`, {});
        say(STRINGS.roomDeleted);
        await openRooms();
        state.tt = null;
      })))));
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

// ---- Startup

$("#tab-timetable").addEventListener("click", () => showTab("timetable"));
$("#tab-rooms").addEventListener("click", () => showTab("rooms"));
$("#tab-emails").addEventListener("click", () => showTab("emails"));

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
  $("#tab-emails").hidden = state.status.role !== "owner";
  showFlags(state.status);
  await showTab("timetable");
});
