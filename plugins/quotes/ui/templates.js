// Templates tab: reusable proposals. A template is a list of lines (fixed,
// per unit, or priced on the date) plus a minimum spend, optionally per day
// group. Applying one to a request is done in the quote editor (app.js); the
// server resolves it into ordinary quote lines. Amounts are integer minor
// units end to end: the page parses what the owner types with parseMoney and
// does no other maths. The pure helpers are tested in templates_test.js; the
// screen below uses the helpers of app.js (el, api, run, say, button, ...) when
// called. Text is set with textContent or value, never as markup.

const tmoney = typeof module !== "undefined" ? require("./money.js") : { parseMoney, decimalAmount, formatMoney };

const TEMPLATES = {
  tab: "Templates", add: "New template", fromPackage: "From package", fromPrices: "from prices",
  empty: "No templates yet. Make one, or start from a package.",
  name: "Name", notes: "Notes (visible to staff only)", minSpend: "Minimum spend", minSpendHint: "empty: no minimum",
  perGroup: (g) => `${g}: minimum`, groupUnits: "Min units", groupSpend: "Min spend",
  lines: "Lines", kind: "Kind", label: "Label", price: "Price", minUnits: "Min units", optional: "Optional",
  kinds: { fixed: "Fixed", per_unit: "Per unit", date_price: "Price on the date" },
  addLine: "+ Add line", remove: "Remove", save: "Save template", saved: "Template saved.",
  edit: "Edit", delete: "Delete", deleteArmed: "Confirm delete", deleteHint: "Click Confirm delete to remove this template.",
  deleted: "Template deleted.", packagePick: "Pick a package", noPackages: "No published packages.",
  summary: (n, min) => `${n} ${n === 1 ? "line" : "lines"}${min ? ` · minimum ${min}` : ""}`,
  needName: "Give the template a name.", needLines: "A template needs 1 to 49 lines.",
  badLine: (n) => `Check line ${n}: it needs a label and a price.`,
  badUnits: (n) => `Check line ${n}: minimum units is a whole number.`,
  badMin: "Check the minimum spend.", badGroup: (g) => `Check the minimum of ${g}.`,
};

const MAX_TEMPLATE_LINES = 49;

// templateFromPackage starts a template from a package entry: one per-unit
// line at the package price and minimum units. Later package edits do not
// touch the template.
function templateFromPackage(pkg) {
  return {
    id: 0, name: pkg.name, package_entry_id: pkg.id, min_total_minor: 0, min_by_day_group: {}, notes: "",
    lines: [{ position: 0, kind: "per_unit", label: pkg.name, unit_price_minor: pkg.price_per_unit_minor, min_units: pkg.min_units, optional: false }],
  };
}

// blankTemplate is a new template with one fixed line.
function blankTemplate() {
  return { id: 0, name: "", package_entry_id: null, min_total_minor: 0, min_by_day_group: {}, notes: "",
    lines: [{ position: 0, kind: "fixed", label: "", unit_price_minor: 0, min_units: 0, optional: false }] };
}

const orEmpty = (minor, cur) => (minor > 0 ? tmoney.decimalAmount(minor, cur) : "");
const unitsText = (n) => (n > 0 ? String(n) : "");

// templateToForm turns a stored template into typed text for the editor.
function templateToForm(t, currency) {
  const groups = {};
  for (const [k, v] of Object.entries(t.min_by_day_group || {})) {
    groups[k] = { units: unitsText(v.min_units), spend: orEmpty(v.min_total_minor, currency) };
  }
  return {
    id: t.id, name: t.name, notes: t.notes || "", package_entry_id: t.package_entry_id || null,
    minSpend: orEmpty(t.min_total_minor, currency), groups,
    lines: t.lines.map((l) => ({
      kind: l.kind, label: l.label, price: l.kind === "date_price" ? "" : tmoney.decimalAmount(l.unit_price_minor, currency),
      minUnits: unitsText(l.min_units), optional: l.optional,
    })),
  };
}

// optionalMinor parses an optional amount: "" is 0, null is a bad entry.
function optionalMinor(text, currency) {
  if (text.trim() === "") return 0;
  const n = tmoney.parseMoney(text, currency);
  return n === null || n < 0 ? null : n;
}

function optionalUnits(text) {
  if (text.trim() === "") return 0;
  return /^\d{1,6}$/.test(text.trim()) ? Number(text.trim()) : null;
}

// templateBody parses the typed form into the POST body; { error } for the first problem.
function templateBody(form, currency) {
  const name = form.name.trim();
  if (!name) return { error: TEMPLATES.needName };
  if (form.lines.length < 1 || form.lines.length > MAX_TEMPLATE_LINES) return { error: TEMPLATES.needLines };
  const min = optionalMinor(form.minSpend, currency);
  if (min === null) return { error: TEMPLATES.badMin };
  const byGroup = {};
  for (const [k, v] of Object.entries(form.groups)) {
    const units = optionalUnits(v.units);
    const spend = optionalMinor(v.spend, currency);
    if (units === null || spend === null) return { error: TEMPLATES.badGroup(k) };
    if (units > 0 || spend > 0) byGroup[k] = { min_units: units, min_total_minor: spend };
  }
  const lines = [];
  for (const [i, l] of form.lines.entries()) {
    const label = l.label.trim();
    let price = 0;
    if (l.kind !== "date_price") {
      price = tmoney.parseMoney(l.price, currency);
      if (price === null) return { error: TEMPLATES.badLine(i + 1) };
    }
    const minUnits = l.kind === "per_unit" ? optionalUnits(l.minUnits) : 0;
    if (!label) return { error: TEMPLATES.badLine(i + 1) };
    if (minUnits === null) return { error: TEMPLATES.badUnits(i + 1) };
    lines.push({ position: i, kind: l.kind, label, unit_price_minor: price, min_units: minUnits, optional: l.optional });
  }
  return { body: { id: form.id, name, package_entry_id: form.package_entry_id, min_total_minor: min, min_by_day_group: byGroup, notes: form.notes, lines } };
}

// priceCell is the price shown for a template line in the list.
function priceCell(line, currency) {
  return line.kind === "date_price" ? TEMPLATES.fromPrices : tmoney.formatMoney(line.unit_price_minor, currency);
}

// ---- Screen

const tp = { view: null, form: null };

async function openTemplates() {
  show("templates");
  const data = await run(() => api("GET", "/admin/templates"));
  if (!data) return;
  tp.view = data;
  tp.form = null;
  renderTemplates();
}

function renderTemplates() {
  const v = tp.view;
  if (tp.form) { $("#panel-templates").replaceChildren(...templateEditor(v)); return; }
  const out = [el("div", { className: "row" }, button(TEMPLATES.add, () => editTemplate(blankTemplate()), { className: "primary" }), packagePicker(v))];
  if (v.templates.length === 0) out.push(p(TEMPLATES.empty, "muted"));
  for (const t of v.templates) out.push(templateCard(t, v.currency));
  $("#panel-templates").replaceChildren(...out);
}

function editTemplate(t) {
  tp.form = templateToForm(t, tp.view.currency);
  renderTemplates();
}

function packagePicker(v) {
  const sel = el("select", {}, el("option", { value: "", textContent: v.packages.length ? TEMPLATES.packagePick : TEMPLATES.noPackages }),
    ...v.packages.map((x) => el("option", { value: x.id, textContent: x.name })));
  sel.disabled = v.packages.length === 0;
  sel.addEventListener("input", () => {
    const pkg = v.packages.find((x) => x.id === sel.value);
    if (pkg) editTemplate(templateFromPackage(pkg));
  });
  return labelled(TEMPLATES.fromPackage, sel);
}

function templateCard(t, currency) {
  const min = t.min_total_minor > 0 ? tmoney.formatMoney(t.min_total_minor, currency) : "";
  const rows = t.lines.map((l) => el("tr", {}, td(l.label), td(TEMPLATES.kinds[l.kind]), td(priceCell(l, currency), "num"),
    td(l.optional ? TEMPLATES.optional : "")));
  return el("div", { className: "panel-box" }, el("b", { textContent: t.name }), p(TEMPLATES.summary(t.lines.length, min), "muted"),
    el("div", { className: "table-scroll" }, el("table", {}, el("tbody", {}, ...rows))),
    el("div", { className: "row" }, button(TEMPLATES.edit, () => editTemplate(t)),
      confirmButton(TEMPLATES.delete, TEMPLATES.deleteArmed, TEMPLATES.deleteHint, async () => {
        const res = await run(() => api("POST", `/admin/templates/${t.id}/delete`, {}));
        if (res) { say(TEMPLATES.deleted); openTemplates(); }
      })));
}

function bindInput(node, obj, key) {
  node.addEventListener("input", () => { obj[key] = node.type === "checkbox" ? node.checked : node.value; });
  return node;
}

function templateEditor(v) {
  const f = tp.form;
  const out = [
    labelled(TEMPLATES.name, bindInput(el("input", { type: "text", value: f.name, maxLength: 120 }), f, "name")),
    labelled(TEMPLATES.notes, bindInput(el("textarea", { value: f.notes, maxLength: 2000, rows: 2 }), f, "notes")),
    labelled(TEMPLATES.minSpend, bindInput(el("input", { type: "text", value: f.minSpend, className: "short", inputMode: "decimal", placeholder: TEMPLATES.minSpendHint }), f, "minSpend")),
  ];
  for (const g of v.day_groups) {
    const cell = f.groups[g.key] || (f.groups[g.key] = { units: "", spend: "" });
    out.push(el("div", { className: "row" }, el("b", { textContent: TEMPLATES.perGroup(g.label) }),
      labelled(TEMPLATES.groupUnits, bindInput(el("input", { type: "text", value: cell.units, className: "short", inputMode: "numeric" }), cell, "units")),
      labelled(TEMPLATES.groupSpend, bindInput(el("input", { type: "text", value: cell.spend, className: "short", inputMode: "decimal" }), cell, "spend"))));
  }
  out.push(el("h3", { textContent: TEMPLATES.lines }), linesTable(f));
  out.push(el("div", { className: "row" }, button(TEMPLATES.addLine, () => {
    if (f.lines.length < MAX_TEMPLATE_LINES) f.lines.push({ kind: "fixed", label: "", price: "", minUnits: "", optional: false });
    renderTemplates();
  }), button(TEMPLATES.save, saveTemplate, { className: "primary" }), button(STRINGS.back, openTemplates, { className: "link" })));
  return out;
}

function linesTable(f) {
  const body = el("tbody");
  for (const [i, l] of f.lines.entries()) {
    const kind = el("select", {}, ...Object.entries(TEMPLATES.kinds).map(([k, t]) => el("option", { value: k, textContent: t })));
    kind.value = l.kind;
    const price = bindInput(el("input", { type: "text", value: l.price, className: "short", inputMode: "decimal" }), l, "price");
    const units = bindInput(el("input", { type: "text", value: l.minUnits, className: "short", inputMode: "numeric" }), l, "minUnits");
    const sync = () => { price.hidden = l.kind === "date_price"; units.hidden = l.kind !== "per_unit"; };
    kind.addEventListener("input", () => { l.kind = kind.value; sync(); });
    sync();
    body.append(el("tr", {}, el("td", {}, kind),
      el("td", {}, bindInput(el("input", { type: "text", value: l.label, maxLength: 200 }), l, "label")),
      el("td", {}, price), el("td", {}, units),
      el("td", {}, bindInput(el("input", { type: "checkbox", checked: l.optional }), l, "optional")),
      el("td", {}, button(TEMPLATES.remove, () => { f.lines.splice(i, 1); renderTemplates(); }))));
  }
  const head = el("tr", {}, th(TEMPLATES.kind), th(TEMPLATES.label), th(TEMPLATES.price), th(TEMPLATES.minUnits), th(TEMPLATES.optional), th(""));
  return el("div", { className: "table-scroll" }, el("table", {}, el("thead", {}, head), body));
}

async function saveTemplate() {
  const parsed = templateBody(tp.form, tp.view.currency);
  if (parsed.error) { say(parsed.error, true); return; }
  const res = await run(() => api("POST", "/admin/templates", parsed.body));
  if (!res) return;
  say(TEMPLATES.saved);
  openTemplates();
}

if (typeof module !== "undefined") {
  module.exports = { TEMPLATES, templateFromPackage, blankTemplate, templateToForm, templateBody, priceCell };
}
