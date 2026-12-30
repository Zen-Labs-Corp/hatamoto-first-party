// Shop admin page, shared helpers. The page runs in a sandboxed iframe and
// reaches the plugin only through the hatamoto bridge (hatamoto.route). Text is
// set with textContent or value, never as markup. The frame has no modal
// dialogs, no downloads and no print dialog, so confirmations are two-click
// buttons and exports are shown in a box to copy.
const $ = (sel) => document.querySelector(sel);

const CONFIRM_MS = 4000;
const ARM_GUARD_MS = 400;

// state.status is the reply of GET /admin/status: role, currency, test_mode,
// owner_email_set, low_stock_threshold, low_stock_hour.
const state = { status: null };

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

// api calls a plugin route and returns the parsed JSON. A refusal throws an
// Error with the server's text, its HTTP status and the whole reply as `data`.
async function api(method, path, body, query) {
  const res = await hatamoto.route(method, path, body ?? null, query);
  let data = {};
  try { data = JSON.parse(res.body || "{}"); } catch { /* not JSON */ }
  if (res.status >= 400) {
    const err = new Error(data.error || `HTTP ${res.status}`);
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

function p(text, className = "") { return el("p", { textContent: text, className }); }
function cell(...kids) { return el("td", {}, ...kids); }
// row builds a table row; each cell carries its column name (data-label) so the
// narrow layout can show it next to the value.
function labelRow(heads, ...tds) {
  tds.forEach((td, i) => td.setAttribute("data-label", heads[i]));
  return el("tr", {}, ...tds);
}
function th(text, className = "") { return el("th", { textContent: text, className }); }
function scrolling(table) { return el("div", { className: "table-scroll" }, table); }
function labelled(text, control) { return el("label", {}, `${text} `, control); }

function select(options, value, props = {}) {
  const s = el("select", props, ...options.map(([v, label]) => el("option", { value: v, textContent: label })));
  s.value = value;
  return s;
}

function button(text, onClick, props = {}) {
  const b = el("button", { type: "button", textContent: text, ...props });
  b.addEventListener("click", onClick);
  return b;
}

// confirmButton arms on the first click and acts on the second.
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

const CSV_HINT = "Copy it (Ctrl+C) into a spreadsheet. This page cannot download a file here.";

// downloadCSV saves an owner CSV route as a file through core (SDK 0.32 bridge). On an older
// core it shows the text in the box to copy instead. Call it from a click handler only.
// refusal, when given, is shown if the download bridge answers ok:false without a body (core
// 1.5.11 drops the route's reply), so a route with its own hint can still show it.
async function downloadCSV(path, query, box, refusal) {
  try {
    if (typeof hatamoto.download === "function") {
      const r = await hatamoto.download({ path, query: query || {} });
      if (!r || r.ok !== true) {
        let msg = refusal || "This file could not be downloaded. Narrow the range and try again.";
        try { msg = JSON.parse(r.body).error || msg; } catch { /* no body */ }
        say(msg, true);
      }
      return;
    }
    const r = await hatamoto.route("GET", path, null, query || {});
    if (r.status >= 400) {
      let msg = `HTTP ${r.status}`;
      try { msg = JSON.parse(r.body || "{}").error || msg; } catch { /* not JSON */ }
      say(msg, true);
      return;
    }
    const text = el("textarea", { readOnly: true, rows: 8, value: r.body || "" });
    text.addEventListener("click", () => text.select());
    box.replaceChildren(el("div", { className: "panel-box" }, p(CSV_HINT, "muted"), text));
    say("File ready to copy.");
  } catch (e) {
    say(e.message, true);
  }
}

function isOwner() { return state.status !== null && state.status.role === "owner"; }

function currency(cur) { return cur || (state.status && state.status.currency) || "GBP"; }

function fractionDigits(cur) {
  try {
    return new Intl.NumberFormat(undefined, { style: "currency", currency: currency(cur) }).resolvedOptions().maximumFractionDigits;
  } catch { return 2; }
}

// money formats minor units in the given (or the shop's) currency.
function money(minor, cur) {
  const code = currency(cur);
  try {
    const f = new Intl.NumberFormat(undefined, { style: "currency", currency: code });
    return f.format(Number(minor) / 10 ** f.resolvedOptions().maximumFractionDigits);
  } catch {
    return `${code} ${(Number(minor) / 100).toFixed(2)}`;
  }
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

// when renders an ISO time as "12 Mar 09:12" in UTC; "" for none.
function when(iso) {
  if (!iso) return "";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "";
  const day = d.toLocaleDateString("en-GB", { day: "numeric", month: "short", timeZone: "UTC" });
  return `${day} ${d.toISOString().slice(11, 16)}`;
}

// historyList shows the stock moves of one variant, newest first, at most 20:
// "12 Mar 09:12 sale -2 HL-1001 automatic".
function historyList(moves) {
  const list = el("ul", { className: "history-list" });
  if (!moves.length) list.append(el("li", { className: "muted", textContent: "No stock changes yet." }));
  for (const m of moves.slice(0, 20)) {
    const sign = m.delta > 0 ? `+${m.delta}` : String(m.delta);
    list.append(el("li", { textContent: [when(m.at), m.reason, sign, m.ref, m.actor === "system" ? "automatic" : "staff"].filter(Boolean).join(" ") }));
  }
  return list;
}
