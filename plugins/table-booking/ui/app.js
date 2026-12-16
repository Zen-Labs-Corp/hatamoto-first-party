// Table booking admin page: Setup (services, areas, tables, combinations,
// closed dates) and Menus (QR code posters). It runs in a sandboxed iframe and reaches the plugin only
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
  newRow: "New", wholeDay: "Whole day", chooseArea: "Choose an area",
  truncated: "More rows exist than are listed. Delete rows you no longer need.",
  noneYet: "Nothing here yet.", needAreas: "Add an area first.", needTables: "Add tables first.",
  modeTables: "Tables", modeCovers: "Covers only",
  hint: {
    services: "A service is a set of seatings on chosen days. Tables mode seats parties at tables; covers mode only counts guests up to a cap.",
    areas: "Areas group tables, such as Inside or Terrace. Guests can pick an online area.",
    tables: "Each table has a label, an area and the party sizes it takes.",
    combos: "A combination is a set of tables that can be pushed together for larger parties.",
    closures: "Closed dates stop bookings for a whole day or for one service.",
  },
};

const KINDS = ["services", "areas", "tables", "combos", "closures"];
const TITLES = { services: "Services", areas: "Areas", tables: "Tables", combos: "Combinations", closures: "Closed dates" };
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

const state = { status: null, rows: {}, truncated: {}, menus: null, tableLabels: [] };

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

async function api(method, path, body) {
  const res = await hatamoto.route(method, path, body ?? null);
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
      const node = select(rows.length ? idOf(rows) : [["", STRINGS.chooseArea]], value ?? (rows.length ? rows[0].id : ""));
      node.name = f.k;
      return { node, get: () => Number(node.value) };
    }
    case "service": {
      const node = select([["", STRINGS.wholeDay], ...idOf(state.rows.services || [])], value);
      node.name = f.k;
      return { node, get: () => (node.value === "" ? null : Number(node.value)) };
    }
    case "weekdays": {
      const boxes = DAYS.map(([d]) => el("input", { type: "checkbox", name: `day-${d}`, checked: (value || []).includes(d) }));
      const node = el("div", { className: "days" }, ...DAYS.map(([, text], i) => el("label", { className: "check" }, boxes[i], text)));
      return {
        node, wide: true, boxes,
        get: () => {
          const days = DAYS.map(([d], i) => (boxes[i].checked ? d : 0)).filter(Boolean);
          if (!days.length) throw new Error(STRINGS.pickDays);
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
  return { node, get: () => node.value };
}

function defaults(kind) {
  if (kind === "services") {
    return {
      weekdays: [], first_seating: "12:00", last_seating: "14:30", turn_1_2: 90, turn_3_4: 90, turn_5_6: 120, turn_7_plus: 120,
      pacing_covers: 0, mode: "tables", covers_cap: null, walkin_pct: null,
    };
  }
  if (kind === "closures") return { service_id: null };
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

function section(kind) {
  const rows = state.rows[kind] || [];
  const recs = el("div", { className: "recs" }, ...rows.map((r) => card(kind, r, false)));
  const blocked = (kind === "tables" && !(state.rows.areas || []).length) ? STRINGS.needAreas : "";
  if (blocked) recs.append(el("p", { className: "muted", textContent: blocked }));
  else recs.append(card(kind, {}, true));
  return el("div", { className: "kind", id: `kind-${kind}` },
    el("h2", { textContent: TITLES[kind] }),
    el("p", { className: "muted", textContent: STRINGS.hint[kind] }),
    ...(state.truncated[kind] ? [el("p", { className: "muted truncated", textContent: STRINGS.truncated })] : []),
    recs);
}

function save(kind, row) { return api("POST", `/admin/setup/${kind}`, row); }
function remove(kind, id) { return api("POST", `/admin/setup/${kind}/${id}/delete`, null); }

function render() { $("#panel-setup").replaceChildren(...KINDS.map(section)); }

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

function showTab(name) {
  leavePoster();
  for (const t of ["setup", "menus"]) {
    $(`#tab-${t}`).classList.toggle("active", t === name);
    $(`#panel-${t}`).hidden = t !== name;
  }
  if (name === "menus") return openMenus();
  say("");
  return undefined;
}

const started = hatamoto.ready.then(async () => {
  $("#tab-setup").addEventListener("click", () => showTab("setup"));
  $("#tab-menus").addEventListener("click", () => showTab("menus"));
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
});

if (typeof module !== "undefined") {
  module.exports = { state, started, openSetup, openMenus, showTab, section, save, remove, reload, confirmButton, FIELDS, KINDS, STRINGS };
}
