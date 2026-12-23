// Quotes admin page: Inbox, Request, Customers and Settings help.
// It runs in a sandboxed iframe and reaches the plugin only through the
// hatamoto bridge. Text is set with textContent or value, never as markup.
// The frame cannot download, so the CSV address is shown in a field that
// selects on click.
const $ = (sel) => document.querySelector(sel);

const CONFIRM_MS = 4000;
const ARM_GUARD_MS = 400;

const STRINGS = {
  unavailable: "Quotes are unavailable right now. Grant the Database permission on the Permissions tab if you have not.",
  month: (m) => `This month: ${m.requests} requests, ${m.quoted} quoted, ${m.won} won`,
  empty: "No requests here.", more: "More", back: "Back to the inbox",
  photos: (n) => (n === 1 ? "1 photo" : `${n} photos`), urgent: "urgent",
  phone: "Phone", email: "Email", postcode: "Postcode", howSoon: "How soon", cameFrom: "Came from",
  message: "Message", photoNote: (n) => `Photos: ${n} (in the form answer)`, unmapped: "Other answers",
  address: "Address", addEmail: "Email (this request had none)", save: "Save", saved: "Saved.",
  notes: "Notes (visible to staff only)", notesSaved: "Notes saved.", history: "History",
  status: "Status", moved: "Moved.", markLost: "Mark lost", lostArmed: "Confirm lost",
  lostHint: "Click Confirm lost to mark this request lost.", reasonLabel: "Reason", reasonNeeded: "Give a reason first.",
  customersEmpty: "No customers yet.", requests: "Requests", last: "Last request", name: "Name",
  csvHint: "Copy this address into a new tab to download the CSV.",
  help: [
    "Requests come from the forms listed under Request forms in this plugin's Settings. By default these are quote-request and callback.",
    "Each form field is matched to a part of the request by its id: name, email, phone, postcode, service, message, urgency, consent and photos. Change the mapping in Settings if your form uses other ids.",
    "A form that is not listed there leaves nothing behind in this plugin.",
    "Photos stay in the form answer on the site; a request only counts them.",
    "Open and lost requests are kept for 12 months and accepted ones for 6 years, unless you change the retention settings.",
    "Set a notify email in Settings for owner notices. Without one, notices stay off.",
  ],
};

const STATUS_LABELS = { new: "New", quoted: "Quoted", accepted: "Accepted", done: "Done", lost: "Lost" };
const STATUSES = ["new", "quoted", "accepted", "done", "lost"];
const TABS = ["inbox", "customers", "help"];

const state = { tab: "", status: "new", counts: {}, request: null };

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

// run calls fn and shows a failure in the notice line.
async function run(fn) {
  try { return await fn(); } catch (e) { say(e.status === 503 ? STRINGS.unavailable : e.message, true); return undefined; }
}

function p(text, className = "") { return el("p", { textContent: text, className }); }
function th(text, className = "") { return el("th", { textContent: text, className }); }
function td(text, className = "") { return el("td", { textContent: text, className }); }
function labelled(text, control) { return el("label", {}, `${text} `, control); }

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

// copyField is a read-only field that selects its text on click.
function copyField(value) {
  const input = el("input", { type: "text", className: "copy", readOnly: true, value });
  input.addEventListener("click", () => {
    input.select();
    say("Selected. Press Ctrl+C to copy.");
  });
  return input;
}

// ---- Formatting

function stamp(iso) {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "";
  return d.toLocaleString(undefined, { day: "numeric", month: "short", hour: "2-digit", minute: "2-digit" });
}

// age is a short relative time: "35 min ago", "2 h ago", "yesterday", else a date.
function age(iso, nowMs = Date.now()) {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "";
  const mins = Math.floor((nowMs - d.getTime()) / 60000);
  if (mins < 1) return "just now";
  if (mins < 60) return `${mins} min ago`;
  if (mins < 60 * 24) return `${Math.floor(mins / 60)} h ago`;
  if (mins < 60 * 48) return "yesterday";
  return d.toLocaleDateString(undefined, { day: "numeric", month: "short", year: "numeric" });
}

// outward is the part of a postcode before the first space.
function outward(postcode) { return (postcode || "").split(" ")[0]; }

function isUrgent(urgency) { return (urgency || "").startsWith("As soon"); }

function who(name) { return name || "No name"; }

// ---- Tabs

function show(panel) {
  for (const id of ["inbox", "request", "customers", "help"]) $(`#panel-${id}`).hidden = id !== panel;
  for (const t of TABS) $(`#tab-${t}`).classList.toggle("active", t === (panel === "request" ? "inbox" : panel));
}

async function showTab(tab) {
  state.tab = tab;
  say("");
  if (tab === "inbox") return openInbox();
  if (tab === "customers") return openCustomers();
  return openHelp();
}

// ---- Inbox

async function openInbox(after = 0) {
  show("inbox");
  const data = await run(() => api("GET", "/admin/inbox", null, { status: state.status, after: String(after || "") }));
  if (!data) return;
  state.counts = data.counts;
  $("#month").textContent = STRINGS.month(data.month);
  renderStatusTabs();
  const box = $("#inbox-list");
  if (after === 0) box.replaceChildren();
  if (after === 0 && data.items.length === 0) {
    box.replaceChildren(p(STRINGS.empty, "muted"));
    return;
  }
  let body = box.querySelector("tbody");
  if (!body) {
    body = el("tbody");
    box.replaceChildren(el("div", { className: "table-scroll" }, el("table", {}, body)));
  }
  for (const item of data.items) body.append(inboxRow(item));
  box.querySelector("button.more")?.remove();
  if (data.next) box.append(button(STRINGS.more, () => openInbox(data.next), { className: "more" }));
}

function renderStatusTabs() {
  const tabs = $("#status-tabs");
  tabs.replaceChildren();
  for (const s of STATUSES) {
    const b = button(`${STATUS_LABELS[s]} (${state.counts[s] || 0})`, () => { state.status = s; openInbox(); });
    b.classList.toggle("active", s === state.status);
    tabs.append(b);
  }
}

function inboxRow(item) {
  const flag = isUrgent(item.urgency) ? STRINGS.urgent : item.photo_count > 0 ? STRINGS.photos(item.photo_count) : "";
  const meta = [item.service, outward(item.postcode)].filter(Boolean).join(" · ");
  const tr = el("tr", { className: "clickable" },
    td(who(item.name)), td(meta, "row-meta"), td(flag, "row-meta"), td(age(item.created_at), "row-meta"));
  tr.addEventListener("click", () => openRequest(item.id));
  return tr;
}

// ---- Request

async function openRequest(id) {
  const r = await run(() => api("GET", `/admin/requests/${id}`));
  if (!r) return;
  state.request = r;
  show("request");
  renderRequest(r);
}

function field(label, value) {
  return [el("dt", { textContent: label }), el("dd", { textContent: value || "-" })];
}

function renderRequest(r) {
  const c = r.customer;
  const root = $("#panel-request");
  const title = [who(c.name), r.service].filter(Boolean).join(", ");
  const facts = el("dl", { className: "fields" },
    ...field(STRINGS.phone, c.phone), ...field(STRINGS.email, c.email), ...field(STRINGS.postcode, c.postcode),
    ...field(STRINGS.howSoon, r.urgency), ...field(STRINGS.cameFrom, r.source_title || r.source_path));
  const out = [
    button(STRINGS.back, () => showTab("inbox"), { className: "link" }),
    el("h2", { textContent: title }),
    statusBox(r), facts,
    el("h2", { textContent: STRINGS.message }), el("p", { className: "pre", textContent: r.message || "-" }),
    p(STRINGS.photoNote(r.photo_count), "muted"),
  ];
  if (r.extras) out.push(el("h2", { textContent: STRINGS.unmapped }), el("p", { className: "pre", textContent: r.extras }));
  out.push(detailsBox(r), notesBox(r), historyBox(r));
  root.replaceChildren(...out);
}

function statusBox(r) {
  const moves = r.moves || [];
  const select = el("select", {});
  for (const s of [r.status, ...moves.filter((m) => m !== "lost")]) {
    select.append(el("option", { value: s, textContent: STATUS_LABELS[s] || s }));
  }
  select.value = r.status;
  const row = el("div", { className: "row" }, el("b", { textContent: `${STRINGS.status}: ` }), select);
  if (select.options.length < 2) {
    select.disabled = true;
  } else {
    select.addEventListener("change", async () => {
      const ok = await moveTo(r, select.value, "");
      if (!ok) select.value = r.status;
    });
  }
  if (moves.includes("lost")) {
    // Only an accepted request (owner) takes a reason when it is lost.
    const needReason = r.status === "accepted";
    const reason = el("input", { type: "text", className: "wide", maxLength: 200, placeholder: STRINGS.reasonLabel });
    const lost = confirmButton(STRINGS.markLost, STRINGS.lostArmed, STRINGS.lostHint, async () => {
      if (needReason && !reason.value.trim()) { say(STRINGS.reasonNeeded, true); return; }
      await moveTo(r, "lost", needReason ? reason.value : "");
    });
    if (needReason) row.append(reason);
    row.append(lost);
  }
  if (r.status === "lost" && r.lost_reason) row.append(p(`${STRINGS.reasonLabel}: ${r.lost_reason}`, "muted"));
  return row;
}

async function moveTo(r, status, reason) {
  if (status === r.status) return false;
  const ok = await run(() => api("POST", `/admin/requests/${r.id}/status`, { status, reason }));
  if (ok) { say(STRINGS.moved); openRequest(r.id); }
  return Boolean(ok);
}

function detailsBox(r) {
  const address = el("input", { type: "text", className: "wide", maxLength: 300, value: r.address || "" });
  const email = el("input", { type: "email", className: "wide", maxLength: 254, value: "" });
  const rows = [labelled(STRINGS.address, address)];
  if (!r.customer.email) rows.push(labelled(STRINGS.addEmail, email));
  rows.push(button(STRINGS.save, async () => {
    const ok = await run(() => api("POST", `/admin/requests/${r.id}`, { address: address.value, email: email.value }));
    if (ok) { say(STRINGS.saved); openRequest(r.id); }
  }, { className: "primary" }));
  return el("div", { className: "panel-box" }, ...rows.flatMap((x) => [el("div", { className: "row" }, x)]));
}

function notesBox(r) {
  const notes = el("textarea", { rows: 4, maxLength: 4000, value: r.notes || "" });
  return el("div", { className: "panel-box" }, el("b", { textContent: STRINGS.notes }), el("div", {}, notes),
    button(STRINGS.save, async () => {
      const ok = await run(() => api("POST", `/admin/requests/${r.id}/notes`, { notes: notes.value }));
      if (ok) say(STRINGS.notesSaved);
    }, { className: "primary" }));
}

function historyBox(r) {
  const list = el("ul", { className: "history" });
  for (const e of r.events || []) {
    const from = e.from_status ? `${STATUS_LABELS[e.from_status]} to ` : "";
    const by = e.actor === "form" ? `form ${r.form_slug}` : "staff";
    const why = e.reason ? `: ${e.reason}` : "";
    list.append(el("li", { textContent: `${from}${STATUS_LABELS[e.to_status]} ${stamp(e.created_at)} (${by})${why}` }));
  }
  return el("div", {}, el("h2", { textContent: STRINGS.history }), list,
    p(`Submission ${r.submission_id || ""}`, "muted small"));
}

// ---- Customers

async function openCustomers(after = 0) {
  show("customers");
  const data = await run(() => api("GET", "/admin/customers", null, { after: String(after || "") }));
  if (!data) return;
  const root = $("#panel-customers");
  if (after === 0) root.replaceChildren();
  if (after === 0 && data.items.length === 0) {
    root.replaceChildren(p(STRINGS.customersEmpty, "muted"));
    return;
  }
  let body = root.querySelector("tbody");
  if (!body) {
    const head = el("tr", {}, th(STRINGS.name), th(STRINGS.email), th(STRINGS.phone), th(STRINGS.requests, "num"), th(STRINGS.last));
    body = el("tbody");
    root.append(el("div", { className: "table-scroll" }, el("table", {}, el("thead", {}, head), body)));
  }
  for (const c of data.items) {
    body.append(el("tr", {}, td(who(c.name)), td(c.email), td(c.phone), td(String(c.requests), "num"), td(age(c.last))));
  }
  root.querySelector("button.more")?.remove();
  root.querySelector(".csv-box")?.remove();
  if (data.next) root.append(button(STRINGS.more, () => openCustomers(data.next), { className: "more" }));
  if (data.can_export) {
    root.append(el("div", { className: "panel-box csv-box" },
      copyField("/api/v1/p/quotes/admin/exports/customers.csv"), p(STRINGS.csvHint, "muted")));
  }
}

// ---- Settings help

function openHelp() {
  show("help");
  $("#panel-help").replaceChildren(...STRINGS.help.map((t) => p(t)));
}

// ---- Startup

for (const tab of TABS) $(`#tab-${tab}`).addEventListener("click", () => showTab(tab));

const started = hatamoto.ready.then(async () => {
  const want = typeof location !== "undefined" ? location.hash.slice(1) : "";
  await showTab(TABS.includes(want) ? want : "inbox");
});

if (typeof module !== "undefined") {
  module.exports = { state, started, STRINGS, age, outward, isUrgent, showTab, confirmButton };
}
