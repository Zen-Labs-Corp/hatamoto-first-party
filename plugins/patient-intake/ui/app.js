"use strict";
// Forms admin page. Inbox (inbox.js) lists the forms of a day and opens them; Forms
// builds and publishes forms; Send a form mails a link; Readers (readers.js) lists who may
// open answers; Settings shows the settings, the link key and the news opt-ins. It runs in a sandboxed iframe and reaches the plugin only through
// the hatamoto bridge. Text is set with textContent or value, never as markup.
const $ = (sel) => document.querySelector(sel);

const CONFIRM_MS = 4000;
const ARM_GUARD_MS = 400;
const DOT = " \u00b7 ";
// BASE is the root of the plugin's admin API, for the links later parts add.
const BASE = "/api/v1/p/patient-intake"; // eslint-disable-line no-unused-vars

const TABS = ["inbox", "forms", "send", "readers", "settings"];

const TYPE_LABELS = {
  text: "Short text", textarea: "Long text", choice: "Choice", multi: "Several choices", yesno: "Yes / no",
  date: "Date", number: "Number", phone: "Phone", email: "Email", address: "Address", scale: "Scale",
  consent: "Consent", signature: "Typed signature",
};

// PROPS_BY_TYPE lists the props a field of each type may carry beyond type, key,
// label, help and required.
const PROPS_BY_TYPE = {
  text: [], textarea: [], date: [], number: [], phone: [], email: [], address: [], signature: [],
  choice: ["options", "flag_if"], multi: ["options", "flag_if"],
  yesno: ["more_on", "flag_if"], scale: ["buckets", "flag_if"], consent: ["text"],
};

const MORE_ON = [["none", "never"], ["yes", "when the answer is yes"], ["no", "when the answer is no"]];

const STRINGS = {
  grantDb: "Grant the Database permission on the Permissions tab to finish setup.",
  unavailable: "Unavailable right now.",
  pairingOk: "The link is working.",
  loading: "Loading...",
  keyHead: "Link key", keyHelp: "Paste this key once into Bookings > Settings > Form link key.",
  makeKey: "Make a key", newKey: "Make a new key", newKeyArmed: "Make a new key: the old one keeps working for 24 hours",
  newKeyHint: "Click again to make a new key. The old one keeps working for 24 hours.", keyOverlap: "A new key keeps the old one working for 24 hours.",
  keyNone: "No key yet.", keyUnreadable: "The key cannot be read any more. Make a new key and paste it into Bookings again.",
  keyShownOnce: "shown once", copy: "Copy", copyFailed: "Select the key and copy it.", keyCopied: "Copied.",
  pairing: "Pairing", testLink: "Test the link",
  sendHead: "Send a form", noLiveForms: "Publish a form first.", sendForm: "Form", sendEmail: "Email", sendName: "Name", send: "Send",
  sendNote: "The link works for 14 days. The email says only that the team sent a form.", sent: "Sent.",
  settingsHint: "Change these on the plugin's Settings page.",
  settingGuardian: "A guardian signs under age", settingBanner: "Demo banner", settingNotify: "Staff notice address",
  settingPhone: "Contact phone", set: "set", notSet: "not set", on: "on", off: "off",
  formsHead: "Forms", noForms: "No forms yet.", newForm: "+ New form", newTitle: "Title of the new form", create: "Create",
  statusDraft: "draft", statusLive: "live", statusArchived: "archived", notPublished: "not published yet",
  starterHint: "They are templates: you copy one, adapt it, set how long answers are kept, then publish.",
  starterHead: "Starter forms", copyStarter: "Copy a starter form", noStarters: "No starter forms.",
  edit: "Edit", view: "Preview", open: "Open", back: "Back to the forms", cancel: "Cancel", done: "Done", save: "Save",
  archive: "Archive", archiveArmed: "Confirm archive", archiveHint: "Click Confirm archive to take this form out of use. Answers stay.",
  delete: "Delete", deleteArmed: "Confirm delete", deleteHint: "Click Confirm delete to remove this form. Only a form nobody has filled in can be deleted.",
  stepsHead: "Steps", addStep: "+ Add a step", removeStep: "Remove step", stepTitle: "Step title", guardianOnly: "Only when a guardian signs",
  up: "Up", down: "Down", remove: "Remove", addField: "+ Add a question", noFields: "No questions in this step yet.",
  fieldType: "Type", fieldLabel: "Question", fieldHelp: "Help text", fieldKey: "Short name", fieldRequired: "Required",
  options: "Options, one per line", buckets: "Labels, one per line (2 to 11)", flagIf: "Flag the answer if", noFlag: "never",
  moreOn: "Ask \"tell us more\"", consentText: "Consent text", pickText: "Choose a text",
  keep: "Keep answers for", after: "after the visit", valid: "valid for", months: "months", years: "years",
  versionLive: "version", live: "live", saveDraft: "Save draft", preview: "Preview on a phone", closePreview: "Close preview",
  publish: "Publish version", saved: "Draft saved.", published: "Published version", archived: "Archived.", deleted: "Deleted.",
  copied: "Copied. Adapt it, set how long answers are kept, then publish.", created: "Form created.",
  needLabel: "Give the question some text.", needTitle: "Give the form a title.", badNumber: "Enter a whole number.",
  shortForm: "Ask returning people \"anything changed?\"", shortFormHint: "\"Valid for\" applies to it.",
  consentHead: "Consent texts",
  consentNote: "Starter texts are blanks to fill in, not legal advice. Have yours checked by your indemnity provider or lawyer. A form cannot be published while a text it uses still has a [ ] blank.",
  textVersion: "version", history: "History", saveVersion: "Save as a new version", textTitle: "Title", textBody: "Text",
  savedVersion: "Saved as version", editorsRead: "Editors can look at forms; the owner edits them.",
};

const state = {
  tab: "forms", status: null, forms: [], starters: [], texts: [], form: null, def: null, meta: null,
  step: 0, edit: null, preview: false, textEdit: null, textHistory: null,
};

// ---- Pure helpers

// moveItem returns a copy of list with the item at i moved one place (dir -1 up,
// +1 down); at an edge the order is unchanged.
function moveItem(list, i, dir) {
  const out = list.slice();
  const j = i + dir;
  if (i < 0 || i >= out.length || j < 0 || j >= out.length) return out;
  [out[i], out[j]] = [out[j], out[i]];
  return out;
}

// fieldSummary is the line under a question's text in the list.
function fieldSummary(f) {
  const head = [TYPE_LABELS[f.type] || f.type];
  if (f.type === "choice" || f.type === "multi") head.push(`${(f.options || []).length} options`);
  if (f.type === "scale") head.push(`${(f.buckets || []).length} labels`);
  if (f.flag_if) head.push(`flag if ${f.flag_if}`);
  if (f.more_on && f.more_on !== "none") head.push(`"tell us more" on ${f.more_on}`);
  head.push(f.required ? "required" : "optional");
  return head.join(DOT);
}

// toMonths turns a number and a unit ("years" or "months") into months.
function toMonths(n, unit) {
  return unit === "years" ? n * 12 : n;
}

// fromMonths is the number and unit a stored month count is shown in.
function fromMonths(m) {
  if (m >= 12 && m % 12 === 0) return { n: m / 12, unit: "years" };
  return { n: m, unit: "months" };
}

// linesToList splits a textarea into its trimmed, non-empty lines.
function linesToList(s) {
  return String(s || "").split("\n").map((l) => l.trim()).filter((l) => l !== "");
}

function canWrite(status) {
  return Boolean(status) && status.role === "owner";
}

// keyLine is the text line under "Link key" for a key state and its prefix.
function keyLine(state, prefix) {
  if (state === "ok") return `${prefix} (${STRINGS.keyShownOnce})`;
  if (state === "unreadable") return STRINGS.keyUnreadable;
  return STRINGS.keyNone;
}

// pairingResult is the inline line under "Test the link": the server message,
// or the failure.
function pairingResult(out, err) {
  if (err) return { text: err.message || STRINGS.unavailable, error: true };
  if (!out) return { text: STRINGS.unavailable, error: true };
  const paired = out.paired !== false;
  return { text: out.message || (paired ? STRINGS.pairingOk : STRINGS.unavailable), error: !paired };
}

// sendable keeps the live forms, the only ones that can be sent.
function sendable(forms) {
  return (forms || []).filter((f) => f.status === "live");
}

// keyFromLabel makes a field key (lower-case letters, digits, underscore) that
// is not in taken.
function keyFromLabel(label, taken) {
  let base = String(label || "").toLowerCase().replace(/[^a-z0-9]+/g, "_").replace(/^_+|_+$/g, "");
  base = base.replace(/^[0-9_]+/, "").slice(0, 34) || "question";
  let key = base;
  for (let n = 2; taken.includes(key); n++) key = `${base}_${n}`;
  return key;
}

// ---- Page helpers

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

// call is the only place that talks to the host.
async function call(method, path, body, query) {
  const res = await hatamoto.route(method, path, body ?? null, query);
  let data = {};
  try { data = JSON.parse(res.body || "{}"); } catch { /* not JSON */ }
  if (res.status >= 400) {
    const err = new Error(Array.isArray(data.errors) ? data.errors.join(" ") : data.error || `HTTP ${res.status}`);
    err.status = res.status;
    err.data = data;
    throw err;
  }
  return data;
}

// run calls fn and shows a failure in the notice line.
async function run(fn) {
  try { return await fn(); } catch (e) { say(e.message || STRINGS.unavailable, true); return undefined; }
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
  if (!TABS.includes(name)) name = "forms";
  state.tab = name;
  for (const t of TABS) {
    $(`#panel-${t}`).hidden = t !== name;
    $(`#tab-${t}`).classList.toggle("active", t === name);
  }
  closePrint();
  say("");
  if (typeof location !== "undefined") location.hash = name;
  return OPENERS[name]();
}

// ---- Settings

async function openSettings() {
  const panel = $("#panel-settings");
  const status = await run(() => call("GET", "/admin/status"));
  if (!status) return;
  state.status = status;
  const s = status.settings || {};
  const yes = (v) => (v ? STRINGS.set : STRINGS.notSet);
  const rows = [
    [STRINGS.settingGuardian, String(s.guardian_age)],
    [STRINGS.settingBanner, s.demo_banner ? STRINGS.on : STRINGS.off],
    [STRINGS.settingNotify, yes(s.notify_email_set)],
    [STRINGS.settingPhone, yes(s.contact_phone_set)],
  ];
  const dl = el("dl", { className: "fields" });
  for (const [k, v] of rows) dl.append(el("dt", { textContent: k }), el("dd", { textContent: v }));
  panel.replaceChildren(dl, text(STRINGS.settingsHint, "muted"));
  if (canWrite(status)) {
    await renderKeyBlock(panel);
    await renderNewsBlock(panel);
  }
}

// renderKeyBlock adds the owner's link key block to the Settings panel. A new
// key lives only in this block's DOM; leaving the tab drops it.
async function renderKeyBlock(panel) {
  const info = await run(() => call("GET", "/admin/key"));
  if (!info) return;
  const box = el("div", { className: "box stack" }, el("h3", { textContent: STRINGS.keyHead }), text(STRINGS.keyHelp));
  const shown = el("div", { className: "stack" });
  const line = text(keyLine(info.state, info.prefix), "muted");
  const rotate = async () => {
    const out = await call("POST", "/admin/key/rotate");
    const field = el("input", { type: "text", className: "wide", readOnly: true, value: out.key });
    const hint = text(STRINGS.keyOverlap, "muted");
    const copy = button(STRINGS.copy, async () => {
      try {
        await navigator.clipboard.writeText(field.value);
        say(STRINGS.keyCopied);
      } catch {
        field.select();
        say(STRINGS.copyFailed);
      }
    });
    shown.replaceChildren(field, el("div", { className: "row" }, copy), hint);
    line.textContent = keyLine("ok", out.prefix);
    field.select();
  };
  const row = el("div", { className: "row" });
  if (info.state === "none") row.append(button(STRINGS.makeKey, () => run(rotate), { className: "primary" }));
  else row.append(confirmButton(STRINGS.newKey, STRINGS.newKeyArmed, STRINGS.newKeyHint, () => run(rotate)));
  const result = el("p", { className: "notice", hidden: true });
  const pairing = el("div", { className: "row" }, `${STRINGS.pairing}: `, button(STRINGS.testLink, async () => {
    let out, err;
    try {
      out = await call("POST", "/admin/key/test");
    } catch (e) {
      err = e;
    }
    const r = pairingResult(out, err);
    result.textContent = r.text;
    result.classList.toggle("error", r.error);
    result.hidden = false;
    say(r.text, r.error);
  }));
  box.append(line, row, shown, pairing, result);
  panel.append(box);
}

// ---- Forms: list

async function loadLists() {
  const data = await run(() => call("GET", "/admin/forms"));
  if (!data) return false;
  state.forms = data.forms || [];
  state.starters = data.starters || [];
  if (canWrite(state.status)) {
    const texts = await run(() => call("GET", "/admin/consent-texts"));
    if (!texts) return false;
    state.texts = texts.texts || [];
  }
  return true;
}

async function openForms() {
  if (!state.status) {
    state.status = await run(() => call("GET", "/admin/status"));
    if (!state.status) return;
  }
  if (state.form) return renderBuilder();
  if (!(await loadLists())) return;
  renderList();
}

function statusText(f) {
  const word = { draft: STRINGS.statusDraft, live: STRINGS.statusLive, archived: STRINGS.statusArchived }[f.status] || f.status;
  return f.current_version > 0 ? `${word}${DOT}${STRINGS.versionLive} ${f.current_version}` : `${word}${DOT}${STRINGS.notPublished}`;
}

function renderList() {
  const panel = $("#panel-forms");
  const owner = canWrite(state.status);
  const out = [el("h2", { textContent: STRINGS.formsHead })];
  if (state.forms.length === 0) out.push(text(STRINGS.noForms, "muted"));
  const table = el("table");
  for (const f of state.forms) {
    const row = el("tr", {}, el("td", { textContent: f.title }), el("td", { textContent: statusText(f), className: "muted" }));
    const actions = el("td", {}, button(owner ? STRINGS.edit : STRINGS.view, () => run(() => openForm(f.id))));
    if (owner && f.status !== "archived") {
      actions.append(" ", confirmButton(STRINGS.archive, STRINGS.archiveArmed, STRINGS.archiveHint, () => run(async () => {
        await call("POST", `/admin/forms/${f.id}/archive`, {});
        say(STRINGS.archived);
        await openForms();
      })));
    }
    if (owner) {
      actions.append(" ", confirmButton(STRINGS.delete, STRINGS.deleteArmed, STRINGS.deleteHint, () => run(async () => {
        await call("DELETE", `/admin/forms/${f.id}`);
        say(STRINGS.deleted);
        await openForms();
      })));
    }
    row.append(actions);
    table.append(row);
  }
  if (state.forms.length > 0) out.push(table);
  if (owner) out.push(newFormRow());
  else out.push(text(STRINGS.editorsRead, "muted"));
  out.push(starterBox(owner));
  if (owner) out.push(consentSection());
  panel.replaceChildren(...out);
}

function newFormRow() {
  const title = el("input", { type: "text", className: "wide", placeholder: STRINGS.newTitle, hidden: true });
  const make = button(STRINGS.create, () => run(async () => {
    if (title.value.trim() === "") throw new Error(STRINGS.needTitle);
    const out = await call("POST", "/admin/forms", { title: title.value.trim() });
    say(STRINGS.created);
    await openForm(out.id);
  }), { hidden: true });
  const toggle = button(STRINGS.newForm, () => { title.hidden = !title.hidden; make.hidden = title.hidden; });
  return el("div", { className: "row" }, toggle, title, make);
}

function starterBox(owner) {
  const titles = state.starters.map((s) => s.title).join(", ");
  const box = el("div", { className: "box" });
  box.append(el("h3", { textContent: STRINGS.starterHead }));
  if (state.starters.length === 0) {
    box.append(text(STRINGS.noStarters, "muted"));
    return box;
  }
  box.append(text(`${STRINGS.starterHead}: ${titles}. ${STRINGS.starterHint}`));
  if (owner) {
    const pick = select(state.starters.map((s) => [s.id, s.title]));
    box.append(el("div", { className: "row" }, pick, button(STRINGS.copyStarter, () => run(async () => {
      const out = await call("POST", `/admin/forms/${pick.value}/clone`, {});
      say(STRINGS.copied);
      await openForm(out.id);
    }))));
  }
  return box;
}

// ---- Forms: builder

// stripPins drops text_version from every question of a definition: a publish
// sets it, and a save that carries it is refused.
function stripPins(def) {
  for (const step of def.steps || []) {
    for (const f of step.fields || []) delete f.text_version;
  }
  return def;
}

async function openForm(id) {
  const detail = await call("GET", `/admin/forms/${id}`);
  state.form = detail;
  state.def = stripPins(JSON.parse(JSON.stringify(detail.draft || detail.live || { version: 1, steps: [] })));
  if (state.def.steps.length === 0) state.def.steps.push({ title: "", fields: [] });
  const keep = detail.retention_months === null || detail.retention_months === undefined ? { n: "", unit: "years" } : fromMonths(detail.retention_months);
  state.meta = { title: detail.title, slug: detail.slug, keepN: String(keep.n), keepUnit: keep.unit, valid: String(detail.valid_months) };
  state.step = 0;
  state.edit = null;
  state.preview = false;
  renderBuilder();
}

function closeForm() {
  state.form = null;
  state.def = null;
  state.edit = null;
  return openForms();
}

function parseCount(s) {
  const t = String(s).trim();
  if (!/^[0-9]+$/.test(t)) return NaN;
  return Number(t);
}

// formBody is the PUT body of the working copy.
function formBody() {
  const m = state.meta;
  let retention = null;
  if (m.keepN.trim() !== "") {
    const n = parseCount(m.keepN);
    if (Number.isNaN(n)) throw new Error(STRINGS.badNumber);
    retention = toMonths(n, m.keepUnit);
  }
  const valid = parseCount(m.valid);
  if (Number.isNaN(valid)) throw new Error(STRINGS.badNumber);
  const f = state.form;
  return {
    title: m.title.trim(), slug: m.slug, retention_months: retention, valid_months: valid,
    short_form: f.short_form, site_start: f.site_start, definition: state.def,
  };
}

async function saveDraft() {
  const body = formBody();
  const detail = await call("PUT", `/admin/forms/${state.form.id}`, body);
  state.form = detail;
  return detail;
}

function renderBuilder() {
  const panel = $("#panel-forms");
  const owner = canWrite(state.status);
  const f = state.form;
  const out = [button(STRINGS.back, () => run(closeForm), { className: "link" })];
  if (!owner) {
    out.push(el("h2", { textContent: f.title }), text(statusText(f), "muted"), previewBox());
    panel.replaceChildren(...out);
    return;
  }
  const m = state.meta;
  const title = el("input", { type: "text", className: "wide", value: m.title });
  title.addEventListener("input", () => { m.title = title.value; });
  out.push(el("h2", {}, title), text(statusText(f), "muted"));
  const readOnly = f.starter || f.status === "archived";
  out.push(el("div", { className: "steps" }, stepList(), state.edit ? fieldEditor() : stepBody()));
  out.push(footer(readOnly));
  if (state.preview) out.push(previewBox());
  panel.replaceChildren(...out);
}

function stepList() {
  const d = state.def;
  const ul = el("ul", { className: "list" });
  d.steps.forEach((s, i) => {
    const li = el("li", { className: i === state.step ? "current" : "" },
      button(`${i + 1}${DOT}${s.title || "(untitled)"}`, () => { state.step = i; state.edit = null; renderBuilder(); }, { className: "link" }));
    ul.append(li);
  });
  const mv = (dir) => { d.steps = moveItem(d.steps, state.step, dir); state.step += dir; state.step = Math.max(0, Math.min(state.step, d.steps.length - 1)); renderBuilder(); };
  const box = el("div", {}, el("h3", { textContent: STRINGS.stepsHead }), ul, el("div", { className: "row" },
    button(STRINGS.addStep, () => { d.steps.push({ title: "", fields: [] }); state.step = d.steps.length - 1; state.edit = null; renderBuilder(); }),
    button(STRINGS.up, () => mv(-1), { disabled: state.step === 0 }),
    button(STRINGS.down, () => mv(1), { disabled: state.step === d.steps.length - 1 }),
    button(STRINGS.removeStep, () => {
      if (d.steps.length <= 1) { d.steps[0] = { title: "", fields: [] }; } else { d.steps.splice(state.step, 1); }
      state.step = Math.max(0, Math.min(state.step, d.steps.length - 1));
      state.edit = null;
      renderBuilder();
    })));
  return box;
}

function stepBody() {
  const d = state.def;
  const step = d.steps[state.step];
  const title = el("input", { type: "text", className: "wide", value: step.title });
  title.addEventListener("input", () => { step.title = title.value; });
  const guardian = el("input", { type: "checkbox", checked: Boolean(step.guardian_only) });
  guardian.addEventListener("change", () => {
    if (guardian.checked) step.guardian_only = true; else delete step.guardian_only;
  });
  const list = el("ul", { className: "list" });
  step.fields.forEach((f, i) => {
    list.append(el("li", { className: "row" }, el("span", { className: "summary" }, el("strong", { textContent: f.label }), el("br"), el("span", { className: "muted", textContent: fieldSummary(f) })),
      button(STRINGS.edit, () => { state.edit = { index: i, f: JSON.parse(JSON.stringify(f)) }; renderBuilder(); }),
      button(STRINGS.up, () => { step.fields = moveItem(step.fields, i, -1); renderBuilder(); }, { disabled: i === 0 }),
      button(STRINGS.down, () => { step.fields = moveItem(step.fields, i, 1); renderBuilder(); }, { disabled: i === step.fields.length - 1 }),
      button(STRINGS.remove, () => { step.fields.splice(i, 1); renderBuilder(); })));
  });
  return el("div", {}, labelled(STRINGS.stepTitle, title), el("div", { className: "row" }, labelled(STRINGS.guardianOnly, guardian)),
    step.fields.length ? list : text(STRINGS.noFields, "muted"),
    button(STRINGS.addField, () => { state.edit = { index: -1, f: { type: "text", key: "", label: "" } }; renderBuilder(); }));
}

function allKeys(except) {
  const keys = [];
  state.def.steps.forEach((s, si) => s.fields.forEach((f, fi) => {
    if (!(si === state.step && fi === except)) keys.push(f.key);
  }));
  return keys;
}

// fieldEditor edits a copy of one question; Done writes it back.
function fieldEditor() {
  const e = state.edit;
  const f = e.f;
  const allowed = PROPS_BY_TYPE[f.type];
  const type = select(Object.entries(TYPE_LABELS), f.type);
  type.addEventListener("change", () => {
    f.type = type.value;
    for (const p of ["options", "buckets", "flag_if", "more_on", "text"]) {
      if (!PROPS_BY_TYPE[f.type].includes(p)) delete f[p];
    }
    delete f.text_version;
    renderBuilder();
  });
  const label = el("input", { type: "text", className: "wide", value: f.label || "" });
  label.addEventListener("input", () => { f.label = label.value; });
  const help = el("input", { type: "text", className: "wide", value: f.help || "" });
  help.addEventListener("input", () => { if (help.value) f.help = help.value; else delete f.help; });
  const required = el("input", { type: "checkbox", checked: Boolean(f.required) });
  required.addEventListener("change", () => { if (required.checked) f.required = true; else delete f.required; });
  const key = el("input", { type: "text", value: f.key || "" });
  key.addEventListener("input", () => { f.key = key.value; });
  const out = el("div", { className: "box stack" }, labelled(STRINGS.fieldType, type), labelled(STRINGS.fieldLabel, label),
    labelled(STRINGS.fieldHelp, help), labelled(STRINGS.fieldKey, key), labelled(STRINGS.fieldRequired, required));

  let flag = null;
  const flagChoices = () => {
    if (f.type === "yesno") return ["yes", "no"];
    return f.type === "scale" ? f.buckets || [] : f.options || [];
  };
  const fillFlag = () => {
    if (!flag) return;
    flag.replaceChildren(...[["", STRINGS.noFlag], ...flagChoices().map((c) => [c, c])].map(([v, l]) => el("option", { value: v, textContent: l })));
    flag.value = flagChoices().includes(f.flag_if) ? f.flag_if : "";
  };
  for (const prop of ["options", "buckets"]) {
    if (!allowed.includes(prop)) continue;
    const area = el("textarea", { rows: 6, className: "wide", value: (f[prop] || []).join("\n") });
    area.addEventListener("input", () => { f[prop] = linesToList(area.value); fillFlag(); });
    out.append(labelled(prop === "options" ? STRINGS.options : STRINGS.buckets, area));
  }
  if (allowed.includes("more_on")) {
    const more = select(MORE_ON, f.more_on || "none");
    more.addEventListener("change", () => { if (more.value === "none") delete f.more_on; else f.more_on = more.value; });
    out.append(labelled(STRINGS.moreOn, more));
  }
  if (allowed.includes("flag_if")) {
    flag = el("select");
    fillFlag();
    flag.addEventListener("change", () => { if (flag.value) f.flag_if = flag.value; else delete f.flag_if; });
    out.append(labelled(STRINGS.flagIf, flag));
  }
  if (allowed.includes("text")) {
    const pick = select([["", STRINGS.pickText], ...state.texts.map((t) => [t.key, `${t.title} (${t.key})`])], f.text || "");
    pick.addEventListener("change", () => { f.text = pick.value; });
    out.append(labelled(STRINGS.consentText, pick));
  }
  out.append(el("div", { className: "row" }, button(STRINGS.done, () => {
    if ((f.label || "").trim() === "") { say(STRINGS.needLabel, true); return; }
    if (!f.key) f.key = keyFromLabel(f.label, allKeys(e.index));
    const step = state.def.steps[state.step];
    if (e.index < 0) step.fields.push(f); else step.fields[e.index] = f;
    state.edit = null;
    say("");
    renderBuilder();
  }, { className: "primary" }), button(STRINGS.cancel, () => { state.edit = null; say(""); renderBuilder(); })));
  return out;
}

function footer(readOnly) {
  const m = state.meta;
  const f = state.form;
  const keepN = el("input", { type: "number", min: "1", value: m.keepN });
  keepN.addEventListener("input", () => { m.keepN = keepN.value; });
  const unit = select([["years", STRINGS.years], ["months", STRINGS.months]], m.keepUnit);
  unit.addEventListener("change", () => { m.keepUnit = unit.value; });
  const valid = el("input", { type: "number", min: "1", value: m.valid });
  valid.addEventListener("input", () => { m.valid = valid.value; });
  const short = el("input", { type: "checkbox", checked: Boolean(f.short_form), disabled: readOnly });
  short.addEventListener("change", () => { f.short_form = short.checked; });
  const version = f.current_version > 0 ? `${STRINGS.versionLive} ${f.current_version}${f.status === "live" ? ` (${STRINGS.live})` : ""}` : STRINGS.notPublished;
  const row = el("div", { className: "row" }, `${STRINGS.keep} `, keepN, unit, ` ${STRINGS.after}${DOT}${STRINGS.valid} `, valid, ` ${STRINGS.months}${DOT}${version}`);
  const shortRow = el("div", { className: "row" }, labelled(STRINGS.shortForm, short), text(STRINGS.shortFormHint, "muted"));
  const buttons = el("div", { className: "row" });
  if (!readOnly) {
    buttons.append(
      button(STRINGS.saveDraft, () => run(async () => { await saveDraft(); say(STRINGS.saved); renderBuilder(); })),
      button(state.preview ? STRINGS.closePreview : STRINGS.preview, () => { state.preview = !state.preview; renderBuilder(); }),
      button(`${STRINGS.publish} ${f.current_version + 1}`, () => run(publish), { className: "primary" }));
  } else {
    buttons.append(button(state.preview ? STRINGS.closePreview : STRINGS.preview, () => { state.preview = !state.preview; renderBuilder(); }));
    if (f.starter) buttons.append(text(`${STRINGS.starterHint}`, "muted"));
  }
  return el("div", { className: "box" }, readOnly ? el("div") : row, readOnly ? el("div") : shortRow, buttons);
}

async function publish() {
  await saveDraft();
  const out = await call("POST", `/admin/forms/${state.form.id}/publish`, {});
  const warnings = out.warnings || [];
  await openForm(state.form.id);
  say(`${STRINGS.published} ${out.version}.${warnings.length ? ` ${warnings.join(". ")}.` : ""}`);
}

// previewBox is a read-only, phone-width render of the labels.
function previewBox() {
  const phone = el("div", { className: "phone" });
  const def = state.def || state.form.draft || state.form.live || { steps: [] };
  for (const s of def.steps) {
    phone.append(el("h3", { textContent: s.title || "" }));
    for (const f of s.fields) {
      const q = el("div", { className: "q" }, el("strong", { textContent: f.label + (f.required ? " *" : "") }));
      if (f.help) q.append(el("div", { className: "muted", textContent: f.help }));
      const items = f.options || f.buckets || [];
      if (items.length) q.append(el("ul", {}, ...items.map((o) => el("li", { textContent: o }))));
      else if (f.type === "yesno") q.append(el("div", { textContent: "Yes / No" }));
      else q.append(el("div", { className: "muted", textContent: TYPE_LABELS[f.type] || f.type }));
      phone.append(q);
    }
  }
  return phone;
}

// ---- Consent texts

function consentSection() {
  const box = el("div", { className: "box" }, el("h2", { textContent: STRINGS.consentHead }), text(STRINGS.consentNote, "hint"));
  const table = el("table");
  for (const t of state.texts) {
    table.append(el("tr", {}, el("td", { textContent: t.title }), el("td", { className: "muted", textContent: `${t.key}${DOT}${STRINGS.textVersion} ${t.version}` }),
      el("td", {}, button(STRINGS.edit, () => { state.textEdit = { key: t.key, title: t.title, body: t.body }; state.textHistory = null; renderList(); }),
        " ", button(STRINGS.history, () => run(async () => {
          const out = await call("GET", "/admin/consent-texts", null, { key: t.key });
          state.textHistory = out;
          state.textEdit = null;
          renderList();
        })))));
  }
  box.append(table);
  if (state.textEdit) box.append(textEditor());
  if (state.textHistory) box.append(historyBox());
  return box;
}

function textEditor() {
  const e = state.textEdit;
  const title = el("input", { type: "text", className: "wide", value: e.title });
  title.addEventListener("input", () => { e.title = title.value; });
  const body = el("textarea", { rows: 10, className: "wide", value: e.body });
  body.addEventListener("input", () => { e.body = body.value; });
  return el("form", { className: "box stack", onsubmit: (ev) => ev.preventDefault() }, el("h3", { textContent: e.key }),
    text(STRINGS.consentNote, "muted"), labelled(STRINGS.textTitle, title), labelled(STRINGS.textBody, body),
    el("div", { className: "row" }, button(STRINGS.saveVersion, () => run(async () => {
      const out = await call("POST", "/admin/consent-texts", { key: e.key, title: e.title, body: e.body });
      state.textEdit = null;
      await loadLists();
      renderList();
      say(`${STRINGS.savedVersion} ${out.version}.`);
    }), { className: "primary" }), button(STRINGS.cancel, () => { state.textEdit = null; renderList(); })));
}

function historyBox() {
  const h = state.textHistory;
  const box = el("div", { className: "box" }, el("h3", { textContent: `${STRINGS.history}: ${h.key}` }));
  for (const v of h.versions) {
    box.append(el("h3", { textContent: `${STRINGS.textVersion} ${v.version}${DOT}${v.title}` }), el("pre", { className: "note", textContent: v.body }));
  }
  box.append(button(STRINGS.cancel, () => { state.textHistory = null; renderList(); }));
  return box;
}

// ---- Send a form

async function openSend() {
  const panel = $("#panel-send");
  const data = await run(() => call("GET", "/admin/forms"));
  if (!data) return;
  const forms = sendable(data.forms);
  if (forms.length === 0) {
    panel.replaceChildren(el("h2", { textContent: STRINGS.sendHead }), text(STRINGS.noLiveForms, "muted"));
    return;
  }
  const pick = select(forms.map((f) => [f.slug, f.title]));
  const email = el("input", { type: "email" });
  const name = el("input", { type: "text" });
  const send = button(STRINGS.send, () => run(async () => {
    await call("POST", "/admin/send", { form: pick.value, email: email.value, name: name.value });
    email.value = "";
    name.value = "";
    say(STRINGS.sent);
  }), { className: "primary" });
  panel.replaceChildren(el("h2", { textContent: STRINGS.sendHead }),
    el("form", { className: "box stack", onsubmit: (ev) => ev.preventDefault() },
      labelled(STRINGS.sendForm, pick), labelled(STRINGS.sendEmail, email), labelled(STRINGS.sendName, name),
      text(STRINGS.sendNote, "muted"), el("div", { className: "row" }, send)));
}

// ---- Startup

const OPENERS = {
  inbox: () => openInbox(),
  forms: openForms,
  send: openSend,
  readers: () => openReaders(),
  settings: openSettings,
};

if (typeof module !== "undefined") {
  module.exports = { TABS, TYPE_LABELS, PROPS_BY_TYPE, moveItem, fieldSummary, toMonths, fromMonths, linesToList, canWrite, state, formBody, keyLine, pairingResult, sendable, keyFromLabel, stripPins };
}

if (typeof hatamoto !== "undefined") {
  for (const tab of TABS) $(`#tab-${tab}`).addEventListener("click", () => showTab(tab));
  hatamoto.ready.then(async () => {
    try {
      state.status = await call("GET", "/admin/status");
    } catch (e) {
      say(e.status === undefined || e.status === 503 ? STRINGS.grantDb : e.message || STRINGS.unavailable, true);
      for (const tab of TABS) $(`#tab-${tab}`).hidden = true;
      return;
    }
    const want = typeof location !== "undefined" ? location.hash.slice(1) : "";
    await showTab(TABS.includes(want) ? want : "forms");
  });
}
