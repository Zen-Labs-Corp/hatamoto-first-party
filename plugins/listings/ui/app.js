// Listings admin page: the Inventory tab.
// It runs in a sandboxed iframe and reaches the plugin only through the
// hatamoto bridge. Text is set with textContent or value, never as markup.
// The frame cannot download, so the CSV address is shown in a field that
// selects on click.
const $ = (sel) => document.querySelector(sel);

const BASE = "/api/v1/p/listings";

const STRINGS = {
  dash: "-",
  was: "was",
  showing: (n, m) => `Showing ${n} of ${m}`,
  reconciled: "index last reconciled",
  never: "Not reconciled yet: the index fills within the hour or after an import",
  csvHint: "The frame cannot download. Select the address, copy it and open it in a new tab.",
  editHint: "Open this entry in Content. Entry id:",
  later: "Coming in a later version",
  empty: "No entries in the index yet.",
  noMatch: "No entries match.",
  previous: "Previous",
  next: "Next",
  page: (n, m) => `Page ${n} of ${m}`,
  selected: "Selected. Press Ctrl+C to copy.",
  edit: "Edit",
  exportCsv: "Export CSV",
};

const COLUMNS = 8;

const state = { q: "", status: "", market: "", page: 1 };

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

function button(text, onClick, props = {}) {
  const b = el("button", { type: "button", textContent: text, ...props });
  b.addEventListener("click", onClick);
  return b;
}

// copyField is a read-only field that selects its text on click.
function copyField(value) {
  const input = el("input", { type: "text", className: "copy", readOnly: true, value });
  input.addEventListener("click", () => {
    input.select();
    say(STRINGS.selected);
  });
  return input;
}

// label turns a stored value into text: "sold_stc" becomes "Sold stc".
function label(v) {
  if (v === null || v === undefined || v === "") return STRINGS.dash;
  const s = String(v).replace(/_/g, " ");
  return s.charAt(0).toUpperCase() + s.slice(1);
}

// money formats minor units (price x 100) in the currency; whole amounts
// are shown without decimals.
function money(minor, currency) {
  if (minor === null || minor === undefined) return STRINGS.dash;
  const digits = minor % 100 === 0 ? 0 : 2;
  const value = minor / 100;
  try {
    return new Intl.NumberFormat(undefined, {
      style: "currency", currency, minimumFractionDigits: digits, maximumFractionDigits: digits,
    }).format(value);
  } catch {
    return `${currency || ""} ${value.toFixed(digits)}`.trim();
  }
}

function priceCell(it, currency) {
  const code = it.currency || currency;
  let text = money(it.price_minor, code);
  if (it.previous_price_minor !== null && it.previous_price_minor !== undefined) {
    text += ` (${STRINGS.was} ${money(it.previous_price_minor, code)})`;
  }
  return text;
}

function cell(...kids) { return el("td", {}, ...kids); }

function rowFor(it, currency) {
  const edit = el("td", {});
  edit.append(button(STRINGS.edit, () => {
    say(`${STRINGS.editHint} ${it.id}`);
    edit.replaceChildren(copyField(it.id));
  }));
  const days = it.days_listed === null || it.days_listed === undefined ? STRINGS.dash : String(it.days_listed);
  return el("tr", {},
    cell(it.name || it.id), cell(label(it.status)), cell(priceCell(it, currency)), cell(days),
    cell(STRINGS.dash), cell(STRINGS.dash), cell(STRINGS.dash), edit);
}

// filterQuery is the filter as a query object without empty values.
function filterQuery() {
  const query = {};
  for (const k of ["q", "status", "market"]) if (state[k]) query[k] = state[k];
  return query;
}

// pageQuery is the filter plus the page, sent only past page 1.
function pageQuery() {
  const query = filterQuery();
  if (state.page > 1) query.page = String(state.page);
  return query;
}

function csvPath() {
  const qs = Object.entries(filterQuery()).map(([k, v]) => `${k}=${encodeURIComponent(v)}`).join("&");
  return `${BASE}/admin/inventory.csv${qs ? `?${qs}` : ""}`;
}

// fillOptions adds the values the index holds to a filter list, once.
function fillOptions(select, values) {
  if (select.filled) return;
  select.filled = true;
  for (const v of values || []) select.append(el("option", { value: v, textContent: label(v) }));
}

function footerText(data, shown) {
  if (!data.last_reconciled) return `${STRINGS.showing(shown, data.total)} | ${STRINGS.never}`;
  return `${STRINGS.showing(shown, data.total)} | ${STRINGS.reconciled} ${new Date(data.last_reconciled).toLocaleString()}`;
}

function pager(data) {
  const pages = Math.max(1, Math.ceil(data.total / (data.per_page || 50)));
  const prev = button(STRINGS.previous, () => go(state.page - 1), { disabled: state.page <= 1 });
  const next = button(STRINGS.next, () => go(state.page + 1), { disabled: state.page >= pages });
  $("#pager").replaceChildren(prev, el("span", { className: "muted", textContent: STRINGS.page(state.page, pages) }), next);
}

function go(page) {
  state.page = page;
  return load();
}

async function load() {
  let data;
  try {
    data = await api("GET", "/admin/inventory", null, pageQuery());
  } catch (e) {
    say(e.message, true);
    return;
  }
  say("");
  const items = data.items || [];
  fillOptions($("#status"), data.statuses);
  fillOptions($("#market"), data.markets);
  if (items.length) {
    $("#rows").replaceChildren(...items.map((it) => rowFor(it, data.currency)));
  } else {
    const text = data.all ? STRINGS.noMatch : STRINGS.empty;
    $("#rows").replaceChildren(el("tr", {}, el("td", { colSpan: COLUMNS, className: "muted", textContent: text })));
  }
  $("#footer").textContent = footerText(data, items.length);
  pager(data);
}

function setFilter(key, value) {
  state[key] = value;
  state.page = 1;
  $("#csv").hidden = true;
  return load();
}

$("#q").addEventListener("change", () => setFilter("q", $("#q").value.trim()));
$("#status").addEventListener("change", () => setFilter("status", $("#status").value));
$("#market").addEventListener("change", () => setFilter("market", $("#market").value));
$("#export").addEventListener("click", () => {
  $("#csv").replaceChildren(copyField(csvPath()), el("span", { className: "muted", textContent: STRINGS.csvHint }));
  $("#csv").hidden = false;
});

const started = hatamoto.ready.then(load);

if (typeof module !== "undefined") {
  module.exports = { started, label, money, priceCell, csvPath, STRINGS, state };
}
