// Fixtures admin page: the shell (tabs, season picker, helpers). The tabs are
// in fixtures.js, results.js, competitions.js, sides.js and tables.js; each registers a mount function
// in globalThis.FX_TABS. It runs in a sandboxed iframe and reaches the plugin
// only through the hatamoto bridge. Text is set with textContent or value,
// never as markup. Settings are core's plugin settings tab.
const $ = (sel) => document.querySelector(sel);

const BASE = "/api/v1/p/fixtures";
const CONFIRM_MS = 4000;
const ARM_GUARD_MS = 400;

const STRINGS = {
  unavailable: "Fixtures are unavailable right now.",
  season: "Season", newSeason: "New season", seasonName: "Name", starts: "Starts", ends: "Ends", add: "Add", cancel: "Cancel",
  seasonAdded: "Season added.", noSeason: "Add a season to begin.",
  loadFailed: "The page did not load.", tryAgain: "Try again",
  del: "Delete", delArmed: "Click again to delete", delHint: "This cannot be undone.",
};

const TABS = ["fixtures", "results", "competitions", "sides", "tables"];

const state = { me: null, seasons: [], season: 0, tab: "" };

function el(tag, props = {}, ...kids) {
  const node = Object.assign(document.createElement(tag), props);
  for (const kid of kids) node.append(kid);
  return node;
}

function say(msg, isError) {
  const n = $("#notice");
  n.textContent = msg;
  n.classList.toggle("fx-error", Boolean(isError));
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

async function run(fn) {
  try { return await fn(); } catch (e) { say(e.message, true); return undefined; }
}

// ---- Pure helpers (also run by node)

function isOwner(me) { return Boolean(me) && me.role === "owner"; }

// dateLabel writes an ISO time in a time zone as "Sat 13 Dec 14:00". An
// unknown zone falls back to UTC.
function dateLabel(iso, tz) {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "";
  const opts = { weekday: "short", day: "numeric", month: "short", hour: "2-digit", minute: "2-digit", hourCycle: "h23" };
  let parts;
  try {
    parts = new Intl.DateTimeFormat("en-GB", { ...opts, timeZone: tz || "UTC" }).formatToParts(d);
  } catch {
    parts = new Intl.DateTimeFormat("en-GB", { ...opts, timeZone: "UTC" }).formatToParts(d);
  }
  const p = Object.fromEntries(parts.map((x) => [x.type, x.value]));
  return `${p.weekday} ${p.day} ${p.month} ${p.hour}:${p.minute}`;
}

// stateLabel is the state text of a match; a postponed one adds its reason.
function stateLabel(st, reason) {
  const base = st || "scheduled";
  return base === "postponed" && reason ? `${base} · ${reason}` : base;
}

// syncLabel says whether the match page is written: "" once it is.
function syncLabel(sync, error) {
  if (sync === "error") return `not written: ${error || "error"}`;
  if (sync === "create" || sync === "update" || sync === "delete") return "pending";
  return "";
}

// ---- DOM helpers shared with the tab files

function button(text, onClick, props = {}) {
  const b = el("button", { type: "button", textContent: text, ...props });
  b.addEventListener("click", onClick);
  return b;
}

// confirmButton arms on the first click and acts on the second: the sandboxed
// page has no modal dialogs.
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
  }, { className: "fx-danger" });
  return b;
}

function labelled(text, control) { return el("label", {}, `${text} `, control); }
function th(text) { return el("th", { textContent: text }); }
function p(text, className = "") { return el("p", { textContent: text, className }); }

function select(options, value, props = {}) {
  const s = el("select", props);
  for (const [v, label] of options) s.append(el("option", { value: String(v), textContent: label }));
  s.value = String(value ?? "");
  return s;
}

// ---- Page wiring

function ctx() {
  return { api, el, say, run, button, confirmButton, labelled, th, p, select, dateLabel, stateLabel, syncLabel, state, isOwner: () => isOwner(state.me), STRINGS };
}

async function loadSeasons(pick) {
  const data = await run(() => api("GET", "/admin/seasons"));
  state.seasons = (data && data.seasons) || [];
  const live = state.seasons.filter((s) => !s.deleting);
  const want = pick || state.season;
  state.season = (live.find((s) => s.id === want) || live[0] || { id: 0 }).id;
}

function seasonBar() {
  const bar = $("#season-bar") || el("div", { id: "season-bar", className: "fx-row" });
  bar.replaceChildren();
  const live = state.seasons.filter((s) => !s.deleting);
  const pick = select(live.map((s) => [s.id, s.name]), state.season, { id: "season-pick" });
  pick.addEventListener("change", async () => {
    state.season = Number(pick.value);
    await showTab(state.tab);
  });
  bar.append(labelled(STRINGS.season, pick), button(STRINGS.newSeason, () => openSeasonForm(bar)));
  return bar;
}

function openSeasonForm(bar) {
  const name = el("input", { type: "text", maxLength: 80 });
  const starts = el("input", { type: "date" });
  const ends = el("input", { type: "date" });
  const form = el("div", { className: "fx-box" },
    el("div", { className: "fx-row" }, labelled(STRINGS.seasonName, name), labelled(STRINGS.starts, starts), labelled(STRINGS.ends, ends)));
  const row = el("div", { className: "fx-row" });
  row.append(button(STRINGS.add, async () => {
    const out = await run(() => api("POST", "/admin/seasons", { name: name.value, starts_on: starts.value, ends_on: ends.value }));
    if (!out) return;
    say(STRINGS.seasonAdded);
    await loadSeasons(out.id);
    await showTab(state.tab);
  }, { className: "fx-primary" }), button(STRINGS.cancel, () => form.remove()));
  form.append(row);
  bar.after(form);
  name.focus();
}

async function showTab(tab) {
  state.tab = tab;
  say("");
  for (const t of TABS) {
    $(`#panel-${t}`).hidden = t !== tab;
    $(`#tab-${t}`).classList.toggle("fx-active", t === tab);
  }
  const panel = $(`#panel-${tab}`);
  panel.replaceChildren();
  const bar = seasonBar();
  panel.append(bar);
  if (!state.season) { panel.append(p(STRINGS.noSeason, "fx-muted")); return; }
  const mount = globalThis.FX_TABS && globalThis.FX_TABS[tab];
  if (typeof mount === "function") await mount(panel, ctx());
}

// ---- Startup

const START_ATTEMPTS = 4;
const START_TIMEOUT_MS = 10000;

function withTimeout(promise, ms) {
  let timer;
  const late = new Promise((_, reject) => { timer = setTimeout(() => reject(new Error("timeout")), ms); });
  return Promise.race([promise, late]).finally(() => clearTimeout(timer));
}

// startPage waits for the bridge greeting before the first call: a call sent
// before it carries no nonce, the host drops it without an answer and the
// page stays empty. A start that fails or hangs is tried again, then reports
// the failure. io: ready() -> promise, boot() -> promise, sleep(ms),
// fail(message). Resolves true once the page is up.
async function startPage(io, attempts = START_ATTEMPTS, timeoutMs = START_TIMEOUT_MS) {
  for (let i = 1; i <= attempts; i++) {
    try {
      await withTimeout(io.ready(), timeoutMs);
      await withTimeout(io.boot(), timeoutMs);
      return true;
    } catch (e) {
      if (i < attempts) await io.sleep(1000 * i);
    }
  }
  io.fail(STRINGS.loadFailed);
  return false;
}

function startUI() {
  const boot = async () => {
    state.me = await api("GET", "/admin/status");
    await loadSeasons();
    await showTab(TABS[0]);
  };
  const begin = () => startPage({
    ready: () => hatamoto.ready,
    boot,
    sleep: (ms) => new Promise((r) => setTimeout(r, ms)),
    fail: (msg) => {
      say(msg, true);
      const again = button(STRINGS.tryAgain, () => { again.remove(); begin(); });
      $("#notice").after(again);
    },
  });
  for (const t of TABS) $(`#tab-${t}`).addEventListener("click", () => showTab(t));
  begin();
}

if (typeof document !== "undefined" && typeof hatamoto !== "undefined") startUI();

if (typeof module !== "undefined") {
  module.exports = { startPage, isOwner, dateLabel, stateLabel, syncLabel, STRINGS, TABS, BASE };
}
