// Client galleries admin page: the list of galleries and the editor.
// It runs in a sandboxed iframe and reaches the plugin only through the
// hatamoto bridge. Text is set with textContent or value, never as markup.
const $ = (sel) => document.querySelector(sel);

const CONFIRM_MS = 4000;
const ARM_GUARD_MS = 400;
const SOON_DAYS = 14;
const DAY_MS = 86400000;
const MAX_MONTHS = 60;

const STRINGS = {
  unavailable: "Galleries are unavailable right now.",
  statusOpen: "Open", statusClosed: "Closed", statusSetting: "Setting up",
  never: "never", closes: "closes", noneYet: "none yet", sent: "sent", zip: "ZIP", zips: "ZIPs",
  files: "files", sets: "sets", today: "today",
  newGallery: "New gallery", editGallery: "Edit gallery",
  addFolder: "+ Add folder", folderName: "Folder name as shown in Media", check: "Check",
  up: "Up", down: "Down", remove: "Remove", alreadyIn: "Already in", noCover: "No cover file",
  pinRequired: "Set a 4-digit PIN or turn downloads off. Your setting asks for a PIN before full-size downloads.",
  keepHint: "unchanged", saveBtn: "Save and preview", saved: "Saved. Gallery address:",
  previewHint: "Owner preview (15 minutes): open this address in a new tab.",
  del: "Delete gallery", delArmed: "Confirm delete", delHint: "Click Confirm delete to remove this gallery and its sets.",
  deleted: "Gallery deleted.", back: "Back to list",
  picks: "Picks", picksOf: "Picks:", noSend: "No picks sent yet.", visitor: "A visitor", notes: "Notes",
  copyLabel: "Copy filter for your editing tool", copyFilter: "Copy filter", copyNames: "Copy file names",
  csv: "CSV", reopen: "Reopen picks", reopenArmed: "Confirm reopen",
  reopenHint: "Click Confirm reopen to let the client change the picks again.", reopened: "Picks are open again.",
  copied: "Copied.", pressCopy: "Press Ctrl+C to copy.", namesLabel: "File names, one per line",
  manage: "Manage", manageOf: "Manage:", sendInvite: "Send invite", includePw: "Include the password", pwLabel: "Gallery password (not stored here)",
  inviteSent: "Invite sent.", extend: "Extend 30 days", extendTo: "Or extend until", extendedTo: "Extended to", extendGo: "Extend",
  closeNow: "Close now", closeArmed: "Confirm close", closeHint: "Click Confirm close to close this gallery now.", closedNow: "Gallery closed.",
  reopenGallery: "Reopen", reopenUntil: "Reopen until", reopenedTo: "Reopened until", reopenDefault: "Reopen for 30 days",
  activity: "Activity", noActivity: "Nothing yet.", dataTitle: "Data",
  deleteVisitor: "Delete visitor", deleteVisitorArmed: "Confirm delete visitor", deleteVisitorHint: "Click Confirm delete visitor to remove this visitor's picks, notes and logs.",
  visitorDeleted: "Visitor deleted.", pickVisitor: "Visitor to delete",
  deleteData: "Delete this gallery's data", deleteDataArmed: "Confirm delete data",
  deleteDataHint: "Click Confirm delete data to remove every visitor, pick, note and log of this gallery. The gallery stays.", dataDeleted: "Gallery data deleted.",
  footer: "Only private folders can be sets. Upload files in Media into a private folder first.",
};

const ACCESS = [["password", "Password"], ["email", "Email"], ["both", "Email and password"], ["link", "Link only"]];

const MONTHS = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];
const MONTH_NAMES = ["January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"];

const state = { role: "", galleries: {}, defaults: { close_months: 0, pick_limit: 0 }, today: "", editing: null, sets: [], files: [], cover: "" };

// pad2 left-pads a number to two digits.
function pad2(n) { return String(n).padStart(2, "0"); }

// dayNumber turns YYYY-MM-DD into a day count since the epoch (UTC).
function dayNumber(s) {
  const [y, m, d] = s.split("-").map(Number);
  return Math.round(Date.UTC(y, m - 1, d) / DAY_MS);
}

// closesLabel shows a closing date: "never", "in N days" under 14 days, else the date.
function closesLabel(date, today) {
  if (!date) return STRINGS.never;
  const days = dayNumber(date) - dayNumber(today);
  if (days === 0) return STRINGS.today;
  if (days > 0 && days < SOON_DAYS) return `in ${days} ${days === 1 ? "day" : "days"}`;
  return date;
}

// zipsLabel counts ZIP downloads: "1 ZIP", "3 ZIPs".
function zipsLabel(n) {
  return `${n} ${n === 1 ? STRINGS.zip : STRINGS.zips}`;
}

// picksLabel shows the picks a client sent: "<n> sent", "none yet", or "-" when there is no limit and none.
function picksLabel(n, limit) {
  if (n > 0) return `${n} ${STRINGS.sent}`;
  return limit === 0 ? "-" : STRINGS.noneYet;
}

// localDate shows an ISO timestamp as the viewer's local date (YYYY-MM-DD).
function localDate(iso) {
  const d = new Date(iso);
  return `${d.getFullYear()}-${pad2(d.getMonth() + 1)}-${pad2(d.getDate())}`;
}

// sentLabel describes the latest send: who, how many, when and the client's message.
function sentLabel(sent) {
  if (!sent) return STRINGS.noSend;
  const head = `${sent.by || STRINGS.visitor} ${STRINGS.sent} ${sent.count} ${sent.count === 1 ? "pick" : "picks"} on ${localDate(sent.at)}`;
  return sent.message ? `${head}: "${sent.message}"` : `${head}.`;
}

// picksTitle is the heading of the picks panel.
function picksTitle(g) {
  return `${STRINGS.picksOf} ${g.title}`;
}

// shortDay shows the date part of an ISO date or timestamp as "2 Aug" (UTC, as stored).
function shortDay(iso) {
  const [, m, d] = String(iso).slice(0, 10).split("-").map(Number);
  return `${d} ${MONTHS[m - 1]}`;
}

// longDay shows YYYY-MM-DD as "14 June 2028".
function longDay(date) {
  const [y, m, d] = date.split("-").map(Number);
  return `${d} ${MONTH_NAMES[m - 1]} ${y}`;
}

// activityLine describes one event of the activity route: "2 Aug: sam@example.com sent 38 picks".
function activityLine(ev) {
  const day = shortDay(ev.at);
  switch (ev.kind) {
    case "visits":
      return ev.n === 1 ? `${day}: ${ev.who[0]} entered` : `${day}: ${ev.n} visitors entered`;
    case "send":
      return `${day}: ${ev.who} sent ${ev.n} ${ev.n === 1 ? "pick" : "picks"}`;
    case "download": {
      const what = ev.bundle ? { all: "All", favourites: "Favourites", set: `Set ${ev.set || ""}`.trim() }[ev.what] || ev.what : ev.what;
      return `${day}: ${ev.who} downloaded ${what} (${ev.size === "original" ? "full" : "web"})`;
    }
    case "mail":
      return `${day}: ${{ invite: "invite sent", reminder: "reminder sent", closed: "closing notice sent" }[ev.what] || `${ev.what} sent`}`;
    default:
      return `${day}: ${ev.kind}`;
  }
}

// dataText says when the visitor data goes: months after closing, and the planned day once the gallery is closed.
function dataText(months, deleteAfter) {
  const base = `Visitor emails, picks and logs are deleted ${months} ${months === 1 ? "month" : "months"} after the gallery closes.`;
  return deleteAfter ? `${base} Planned for ${longDay(deleteAfter)}.` : base;
}

// moveSet returns a copy of list with item i moved by dir (-1 up, 1 down); out of range keeps the order.
function moveSet(list, i, dir) {
  const out = list.slice();
  const j = i + dir;
  if (i < 0 || i >= out.length || j < 0 || j >= out.length) return out;
  [out[i], out[j]] = [out[j], out[i]];
  return out;
}

// closesFromMonths adds months to a date (YYYY-MM-DD), clamping to the month end; 0 months means never ("").
function closesFromMonths(date, months) {
  if (!months || !date) return "";
  const [y, m, d] = date.split("-").map(Number);
  const total = (m - 1) + Number(months);
  const ty = y + Math.floor(total / 12);
  const tm = ((total % 12) + 12) % 12;
  const last = new Date(Date.UTC(ty, tm + 1, 0)).getUTCDate();
  return `${ty}-${pad2(tm + 1)}-${pad2(Math.min(d, last))}`;
}

// statusLabel names a gallery status.
function statusLabel(s) {
  return s === "closed" ? STRINGS.statusClosed : s === "setting_up" ? STRINGS.statusSetting : STRINGS.statusOpen;
}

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
    const err = new Error(data.error || STRINGS.unavailable);
    err.status = res.status;
    err.data = data;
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

// confirmButton arms on the first click and acts on the second: the sandboxed page has no modal dialogs.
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

function show(panel) {
  $("#panel-list").hidden = panel !== "list";
  $("#panel-edit").hidden = panel !== "edit";
  $("#panel-picks").hidden = panel !== "picks";
  $("#panel-manage").hidden = panel !== "manage";
}

// copyText puts the text of a read-only field on the clipboard; without clipboard access it selects the text.
async function copyText(input) {
  try {
    await navigator.clipboard.writeText(input.value);
    say(STRINGS.copied);
  } catch {
    input.select();
    say(STRINGS.pressCopy);
  }
}

// openPicks loads and draws the picks a client sent for gallery id. The owner can read, copy and reopen; not change.
async function openPicks(id) {
  say("");
  const g = await run(() => api("GET", `/admin/galleries/${id}/picks`));
  if (!g) return;
  show("picks");
  const panel = $("#panel-picks");
  panel.replaceChildren(
    el("h2", { textContent: picksTitle(g) }),
    button(STRINGS.back, () => { say(""); openList(); }),
    el("p", { textContent: sentLabel(g.sent) }));
  if (!g.sent) return;
  const filter = el("input", { id: "p-filter", className: "copy", readOnly: true, value: g.filter || "", ariaLabel: STRINGS.copyLabel });
  filter.addEventListener("click", () => filter.select());
  const names = el("textarea", { id: "p-names", readOnly: true, rows: 6, value: g.names || "", ariaLabel: STRINGS.namesLabel });
  const out = el("pre", { id: "p-csv", hidden: true });
  const actions = el("div", { className: "row" },
    button(STRINGS.copyFilter, () => copyText(filter)),
    button(STRINGS.copyNames, () => copyText(names)),
    button(STRINGS.csv, () => downloadCSV(id, out)));
  if (!g.picks_open) {
    actions.append(confirmButton(STRINGS.reopen, STRINGS.reopenArmed, STRINGS.reopenHint, async () => {
      if (await run(() => api("POST", `/admin/galleries/${id}/picks/reopen`, {}))) { await openPicks(id); say(STRINGS.reopened); }
    }));
  }
  panel.append(field(STRINGS.copyLabel, filter), actions, field(STRINGS.namesLabel, names), out);
  if ((g.notes || []).length) {
    const ul = el("ul", { className: "notes" });
    for (const n of g.notes) ul.append(el("li", { textContent: `${n.name}: ${n.body}` }));
    panel.append(el("div", { className: "field" }, el("span", { className: "label", textContent: STRINGS.notes }), ul));
  }
}

// manageAction posts an owner action for gallery id, takes the new date and status from the answer, reloads the panel and shows the result line.
async function manageAction(id, route, body, done) {
  const res = await run(() => api("POST", `/admin/galleries/${id}/${route}`, body));
  if (!res) return;
  if (state.galleries[id]) Object.assign(state.galleries[id], { closes_on: res.closes_on, status: res.status });
  await openManage(id);
  say(typeof done === "function" ? done(res) : done);
}

// openManage loads the activity and draws the owner actions for gallery id.
async function openManage(id) {
  say("");
  const a = await run(() => api("GET", `/admin/galleries/${id}/activity`));
  if (!a) return;
  show("manage");
  const g = state.galleries[id] || {};
  const closed = a.closed_at !== null && a.closed_at !== undefined;
  const panel = $("#panel-manage");
  const pw = el("input", { type: "password", autocomplete: "off", hidden: true, ariaLabel: STRINGS.pwLabel, placeholder: STRINGS.pwLabel });
  const withPw = el("input", { type: "checkbox" });
  withPw.addEventListener("change", () => { pw.hidden = !withPw.checked; });
  const sendInvite = button(STRINGS.sendInvite, async () => {
    const body = { include_password: withPw.checked, password: withPw.checked ? pw.value : "" };
    pw.value = "";
    if (await run(() => api("POST", `/admin/galleries/${id}/invite`, body))) say(STRINGS.inviteSent);
  });
  const until = el("input", { type: "date", ariaLabel: closed ? STRINGS.reopenUntil : STRINGS.extendTo });
  const lifeRow = el("div", { className: "row" });
  if (closed) {
    lifeRow.append(
      button(STRINGS.reopenDefault, () => manageAction(id, "reopen", {}, (r) => `${STRINGS.reopenedTo} ${r.closes_on}.`)),
      el("label", { textContent: STRINGS.reopenUntil }), until,
      button(STRINGS.reopenGallery, () => until.value && manageAction(id, "reopen", { closes_on: until.value }, (r) => `${STRINGS.reopenedTo} ${r.closes_on}.`)));
  } else {
    lifeRow.append(
      button(STRINGS.extend, () => manageAction(id, "extend", {}, (r) => `${STRINGS.extendedTo} ${r.closes_on}.`)),
      el("label", { textContent: STRINGS.extendTo }), until,
      button(STRINGS.extendGo, () => until.value && manageAction(id, "extend", { closes_on: until.value }, (r) => `${STRINGS.extendedTo} ${r.closes_on}.`)),
      confirmButton(STRINGS.closeNow, STRINGS.closeArmed, STRINGS.closeHint, () => manageAction(id, "close", {}, STRINGS.closedNow)));
  }
  const log = el("ul", { className: "activity" });
  for (const ev of a.events || []) log.append(el("li", { textContent: activityLine(ev) }));
  if (!log.children.length) log.append(el("li", { className: "muted", textContent: STRINGS.noActivity }));
  panel.replaceChildren(
    el("h2", { textContent: `${STRINGS.manageOf} ${g.title || ""}`.trim() }),
    button(STRINGS.back, () => { say(""); openList(); }),
    el("p", { className: "muted", textContent: `${statusLabel(closed ? "closed" : g.status)}, ${STRINGS.closes} ${closesLabel(g.closes_on, state.today)}` }),
    el("div", { className: "row" }, sendInvite, el("label", {}, withPw, ` ${STRINGS.includePw}`), pw),
    lifeRow,
    el("h3", { textContent: STRINGS.activity }), log,
    el("h3", { textContent: STRINGS.dataTitle }), el("p", { textContent: dataText(a.retention_months, a.delete_after) }));
  if (state.role !== "owner") return;
  const pick = el("select", { ariaLabel: STRINGS.pickVisitor });
  for (const v of a.visitors || []) pick.append(el("option", { value: String(v.id), textContent: v.label }));
  const owner = el("div", { className: "row" });
  if (pick.options.length) {
    owner.append(pick, confirmButton(STRINGS.deleteVisitor, STRINGS.deleteVisitorArmed, STRINGS.deleteVisitorHint,
      () => manageAction(id, `visitors/${pick.value}/delete`, {}, STRINGS.visitorDeleted)));
  }
  owner.append(confirmButton(STRINGS.deleteData, STRINGS.deleteDataArmed, STRINGS.deleteDataHint,
    () => manageAction(id, "data/delete", {}, STRINGS.dataDeleted)));
  panel.append(owner);
}

// downloadCSV saves the picks CSV through the host; without a download bridge it shows the text.
async function downloadCSV(id, out) {
  const path = `/admin/galleries/${id}/picks.csv`;
  if (typeof hatamoto.download === "function") {
    await run(() => hatamoto.download({ path }));
    return;
  }
  const res = await run(() => hatamoto.route("GET", path, null));
  if (!res) return;
  out.textContent = res.body || "";
  out.hidden = false;
}

// openList loads and draws the gallery list.
async function openList() {
  show("list");
  const data = await run(() => api("GET", "/admin/galleries"));
  if (!data) return;
  state.defaults = data.defaults || state.defaults;
  state.today = new Date().toISOString().slice(0, 10);
  state.role = data.role || "";
  state.galleries = Object.fromEntries(data.galleries.map((g) => [g.id, g]));
  const rows = $("#list-rows");
  rows.replaceChildren();
  for (const g of data.galleries) {
    const tr = el("tr", {},
      el("td", {}, el("div", { textContent: g.title }), el("div", { className: "muted", textContent: `${g.files} ${STRINGS.files}, ${g.sets} ${STRINGS.sets}` })),
      el("td", { textContent: statusLabel(g.status) }),
      el("td", { textContent: closesLabel(g.closes_on, state.today) }),
      el("td", { textContent: picksLabel(g.picks_in, g.pick_limit) }),
      el("td", { textContent: zipsLabel(g.downloads) }),
      el("td", {}, button(STRINGS.picks, (e) => { e.stopPropagation(); openPicks(g.id); }),
        button(STRINGS.manage, (e) => { e.stopPropagation(); openManage(g.id); })));
    tr.addEventListener("click", () => openEdit(g.id));
    rows.append(tr);
  }
  $("#list-table").hidden = data.galleries.length === 0;
  $("#list-empty").hidden = data.galleries.length !== 0;
}

// field builds a labelled form row.
function field(label, ...kids) {
  return el("div", { className: "field" }, el("label", { textContent: label }), ...kids);
}

// openEdit draws the editor for gallery id, or a new gallery when id is null.
async function openEdit(id) {
  say("");
  let g = { title: "", client_name: "", client_email: "", date: "", sets: [], cover_media_id: "", access: state.defaults.access || "password", has_password: false, downloads: "all", has_pin: false, pick_limit: state.defaults.pick_limit || 0, closes_on: "", message: "" };
  if (id !== null) {
    const read = await run(() => api("GET", `/admin/galleries/${id}`));
    if (!read) return;
    g = read;
  } else if (state.defaults.close_months) {
    g.closes_on = closesFromMonths(new Date().toISOString().slice(0, 10), state.defaults.close_months);
  }
  state.editing = id;
  state.sets = g.sets.map((s) => ({ folder: s.folder, count: s.file_count }));
  state.files = [];
  state.cover = g.cover_media_id || "";
  show("edit");
  drawEdit(g);
  for (const s of state.sets) await loadFiles(s.folder);
  drawCover();
}

// loadFiles adds the files of a checked folder to the cover choices.
async function loadFiles(name) {
  try {
    const r = await api("GET", "/admin/folders", null, { name });
    for (const f of r.files || []) if (!state.files.some((x) => x.id === f.id)) state.files.push(f);
  } catch { /* the folder check is repeated on save */ }
}

function drawCover() {
  const sel = $("#f-cover");
  sel.replaceChildren(el("option", { value: "", textContent: STRINGS.noCover }));
  const ids = new Set(state.files.map((f) => f.id));
  for (const f of state.files) sel.append(el("option", { value: f.id, textContent: f.filename }));
  if (state.cover && !ids.has(state.cover)) sel.append(el("option", { value: state.cover, textContent: state.cover }));
  sel.value = state.cover;
}

function drawSets() {
  const ul = $("#f-sets");
  ul.replaceChildren();
  state.sets.forEach((s, i) => {
    const swap = (dir) => () => { state.sets = moveSet(state.sets, i, dir); drawSets(); };
    ul.append(el("li", {},
      el("span", { className: "name", textContent: `${s.folder} (${s.count} ${STRINGS.files})` }),
      button(STRINGS.up, swap(-1), { disabled: i === 0 }),
      button(STRINGS.down, swap(1), { disabled: i === state.sets.length - 1 }),
      button(STRINGS.remove, () => { state.sets.splice(i, 1); drawSets(); })));
  });
}

// checkFolder asks the plugin about a typed folder name and adds it as a set when it can be one.
async function checkFolder() {
  const input = $("#f-folder");
  const name = input.value.trim();
  const warn = $("#f-folder-msg");
  warn.textContent = "";
  if (!name) return;
  try {
    const r = await api("GET", "/admin/folders", null, { name });
    if (state.sets.some((s) => s.folder.toLowerCase() === r.folder.name.toLowerCase())) return;
    if (r.folder.used_by && r.folder.used_by.id !== state.editing) {
      warn.textContent = `${STRINGS.alreadyIn} ${r.folder.used_by.title}`;
      return;
    }
    state.sets.push({ folder: r.folder.name, count: r.folder.count });
    for (const f of r.files || []) if (!state.files.some((x) => x.id === f.id)) state.files.push(f);
    input.value = "";
    drawSets();
    drawCover();
  } catch (e) {
    warn.textContent = e.message;
  }
}

// body reads the form into the create and update body.
function body() {
  return {
    title: $("#f-title").value, client_name: $("#f-name").value, client_email: $("#f-email").value,
    date: $("#f-date").value, sets: state.sets.map((s) => s.folder), cover_media_id: $("#f-cover").value,
    access: $("#f-access").value, password: $("#f-password").value, downloads: $("#f-downloads").value,
    pin: $("#f-pin").value, pick_limit: Number($("#f-limit").value) || 0, closes_on: $("#f-closes").value,
    message: $("#f-message").value,
  };
}

// pinMissing is true when the default asks for a PIN, downloads are on and no PIN is typed or stored.
function pinMissing() {
  const pin = $("#f-pin");
  return state.defaults.pin_full === true && $("#f-downloads").value !== "none" && pin.value === "" && !state.hasPin;
}

// previewAddress is the gallery path with the owner preview token. The admin
// frame cannot open a tab, so the owner copies this address.
function previewAddress(path, token) { return `${path}?preview=${token}`; }

// save stores the gallery, asks for a preview session and shows the gallery address.
async function save() {
  if (pinMissing()) {
    say(STRINGS.pinRequired, true);
    $("#f-pin").focus();
    return;
  }
  const saved = await run(() => api("POST", state.editing === null ? "/admin/galleries" : `/admin/galleries/${state.editing}`, body()));
  if (!saved) return;
  const id = state.editing === null ? saved.id : state.editing;
  state.editing = id;
  const read = await run(() => api("GET", `/admin/galleries/${id}`));
  if (!read) return;
  const preview = await run(() => api("GET", `/admin/galleries/${id}/preview`));
  const ready = Boolean(preview && preview.ready && preview.token);
  say(ready ? `${STRINGS.saved} ${read.path} ${STRINGS.previewHint}` : `${STRINGS.saved} ${read.path}`);
  const addr = $("#f-address");
  addr.value = ready ? previewAddress(preview.path || read.path, preview.token) : read.path;
  addr.hidden = false;
}

function monthsSelect() {
  const sel = el("select", { id: "f-months" });
  sel.append(el("option", { value: "0", textContent: STRINGS.never }));
  for (let m = 1; m <= MAX_MONTHS; m++) sel.append(el("option", { value: String(m), textContent: `${m} ${m === 1 ? "month" : "months"}` }));
  return sel;
}

function drawEdit(g) {
  state.hasPin = g.has_pin;
  const panel = $("#panel-edit");
  const access = el("select", { id: "f-access" });
  for (const [v, t] of ACCESS) access.append(el("option", { value: v, textContent: t }));
  access.value = g.access;
  const downloads = el("select", { id: "f-downloads" });
  downloads.append(el("option", { value: "none", textContent: "None" }), el("option", { value: "favourites", textContent: "Favourites only" }), el("option", { value: "all", textContent: "All" }));
  downloads.value = g.downloads;
  const months = monthsSelect();
  const closes = el("input", { id: "f-closes", type: "date", value: g.closes_on || "" });
  months.addEventListener("change", () => { closes.value = closesFromMonths(new Date().toISOString().slice(0, 10), Number(months.value)); });
  const address = el("input", { id: "f-address", className: "copy", readOnly: true, hidden: true, ariaLabel: "Gallery address" });
  address.addEventListener("click", () => address.select());
  const buttons = el("div", { className: "row" }, button(STRINGS.saveBtn, save, { className: "primary" }));
  if (state.editing !== null) {
    buttons.append(button(STRINGS.picks, () => openPicks(state.editing)), button(STRINGS.manage, () => openManage(state.editing)));
    buttons.append(confirmButton(STRINGS.del, STRINGS.delArmed, STRINGS.delHint, async () => {
      if (await run(() => api("POST", `/admin/galleries/${state.editing}/delete`, {}))) { await openList(); say(STRINGS.deleted); }
    }));
  }
  panel.replaceChildren(
    el("h2", { textContent: state.editing === null ? STRINGS.newGallery : STRINGS.editGallery }),
    button(STRINGS.back, () => { say(""); openList(); }),
    field("Title", el("input", { id: "f-title", className: "wide", type: "text", value: g.title })),
    field("Client name", el("input", { id: "f-name", className: "wide", type: "text", value: g.client_name })),
    field("Client email", el("input", { id: "f-email", className: "wide", type: "email", value: g.client_email })),
    field("Date", el("input", { id: "f-date", type: "date", value: g.date || "" })),
    el("div", { className: "field" }, el("span", { className: "label", textContent: "Sets (private folders, in order)" }),
      el("ul", { id: "f-sets", className: "sets" }),
      el("div", { className: "row" },
        el("input", { id: "f-folder", type: "text", placeholder: STRINGS.folderName, maxLength: 61 }),
        button(STRINGS.check, checkFolder)),
      el("p", { id: "f-folder-msg", className: "warn", role: "status" })),
    field("Cover", el("select", { id: "f-cover" })),
    field("Access", access, el("input", { id: "f-password", type: "password", autocomplete: "new-password", placeholder: g.has_password ? STRINGS.keepHint : "Password" })),
    field("Pick limit (0 = no limit)", el("input", { id: "f-limit", type: "number", min: 0, max: 10000, value: String(g.pick_limit) })),
    field("Downloads", downloads, el("input", { id: "f-pin", type: "password", required: state.defaults.pin_full === true && !g.has_pin, inputMode: "numeric", maxLength: 4, autocomplete: "off", placeholder: g.has_pin ? STRINGS.keepHint : "4-digit PIN" })),
    field("Closes", months, closes),
    field("Message shown in the gallery (optional)", el("textarea", { id: "f-message", maxLength: 2000, rows: 4, value: g.message || "" })),
    buttons, address,
    el("p", { className: "muted", textContent: STRINGS.footer }));
  drawSets();
  drawCover();
}

const started = typeof hatamoto === "undefined" ? Promise.resolve() : hatamoto.ready.then(async () => {
  $("#new-gallery").addEventListener("click", () => openEdit(null));
  await openList();
});

if (typeof module !== "undefined") {
  module.exports = { zipsLabel, closesLabel, picksLabel, moveSet, closesFromMonths, statusLabel, started, previewAddress, sentLabel, picksTitle, activityLine, dataText };
}
