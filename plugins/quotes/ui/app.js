// Quotes admin page: Inbox, Request, Customers and Settings help.
// It runs in a sandboxed iframe and reaches the plugin only through the
// hatamoto bridge. Text is set with textContent or value, never as markup.
// The customer CSV is saved with hatamoto.download when the host has it, and
// otherwise shown as an address in a field that selects on click.
const $ = (sel) => document.querySelector(sel);

const CONFIRM_MS = 4000;
const ARM_GUARD_MS = 400;

const STRINGS = {
  unavailable: "Quotes are unavailable right now. Grant the Database permission on the Permissions tab if you have not.",
  month: (m) => `This month: ${m.requests} requests, ${m.quoted} quoted, ${m.won} won`,
  empty: "No requests here.", more: "More", back: "Back to the inbox",
  photos: (n) => (n === 1 ? "1 photo" : `${n} photos`), urgent: "urgent",
  phone: "Phone", email: "Email", postcode: "Postcode", howSoon: "How soon", cameFrom: "Came from",
  message: "Message", photoNote: (n, form) => `Photos: ${n} (Forms > ${form})`,
  openPhotos: "Open photos in Forms", openFailed: "The form answer could not be opened. Try again.",
  downloadCsv: "Download customers (CSV)", downloadFailed: "The file could not be downloaded. Try again.",
  reviewAsked: (d) => `review asked ${d}`, unmapped: "Other answers",
  address: "Address", addEmail: "Email (this request had none)", save: "Save", saved: "Saved.",
  notes: "Notes (visible to staff only)", notesSaved: "Notes saved.", history: "History",
  status: "Status", moved: "Moved.", markLost: "Mark lost", lostArmed: "Confirm lost",
  lostHint: "Click Confirm lost to mark this request lost.", reasonLabel: "Reason", reasonNeeded: "Give a reason first.",
  customersEmpty: "No customers yet.", requests: "Requests", last: "Last request", name: "Name",
  csvHint: "Copy this address into a new tab to download the CSV.",
  quote: "Quote", startQuote: "Start a quote",
  quoteDraft: "draft", quoteSent: (v) => `sent v${v}`, nextVersion: (v) => `, next version v${v}`,
  validUntil: "Valid until", validDefault: (days) => `empty: ${days} days after sending`,
  lineDesc: "Description", lineQty: "Qty", lineUnit: "Unit", linePrice: "Price", lineOptional: "Optional", lineTicked: "Included",
  addLine: "+ Add line", removeLine: "Remove", maxLines: "A quote has at most 50 lines.",
  depositLabel: "Deposit", depositSettings: "As in Settings", depositNone: "No deposit", depositFixed: "Fixed amount", depositPercent: "Percent of total",
  summary: (tax, incl, dep) => (tax ? `Tax ${tax}${incl ? " (included)" : ""} · ${dep}` : dep),
  depositText: { none: () => "No deposit", fixed: (a) => `Deposit ${a}`, percent: (p) => `Deposit ${p}%` },
  subtotal: "Subtotal", tax: "Tax", total: "Total", depositDue: "Deposit due",
  extrasNote: (a) => `(optional extras not ticked: ${a})`, unsavedTotals: "Unsaved changes: save to update the totals.",
  saveQuote: "Save quote", quoteSaved: "Quote saved.", preview: "Preview as customer", print: "Print",
  closePreview: "Back to the quote", previewNote: "This is a preview. To print on paper, use the print view of the quote.",
  previewTitle: (ref, v) => `Quote ${ref}${v ? ` (version ${v})` : " (draft)"}`, previewExtras: "Optional extras (not included)",
  sendQuote: "Send quote", sendAgain: "Send again", sendArmed: "Confirm send",
  sendHint: "Click Confirm send to email the quote link to the customer.", sentOk: (v) => `Quote version ${v} sent.`,
  holdOnSend: (n) => `Hold this date for ${n} days`, sentHoldTaken: (v) => `Quote version ${v} sent. That date is taken, so it is not held.`,
  sentHeld: (v) => `Quote version ${v} sent. The date is held.`,
  sentVersions: "Sent versions", notMailed: "The last version has not been emailed yet. Press Send again.", mailedAt: (t) => `Emailed ${t}`,
  badLine: (n) => `Check line ${n}: it needs a description, a quantity (up to 2 decimals) and a price.`,
  badDeposit: "Check the deposit amount.", badDate: "Check the valid-until date.",
  clash: (n) => `${n} enquiries for this date`, holdDate: (d) => `Hold ${d}`, holdTaken: "That date is taken.",
  held: "Date held.", fromTemplate: "Proposal from a template", pickTemplate: "Pick a template", applyTemplate: "Use this template",
  applyArmed: "Confirm replace", applyHint: "Click Confirm replace to replace the lines of this quote.",
  noTemplates: "No templates yet. Make one on the Templates tab.", templateApplied: "Template applied. Check the lines, then save or send.",
  unpriced: "Set the date and space to price the hire line.",
  dateAsked: "Date asked", space: "Space", budget: "Budget", unitsDefault: "Units",
  minSpend: (a) => `Minimum spend ${a}`,
  help: [
    "Requests come from the forms listed under Request forms in this plugin's Settings. By default these are quote-request, callback and enquiry.",
    "Each form field is matched to a part of the request by its id: name, email, phone, postcode, service, message, urgency, consent and photos, and for an enquiry date, units, resource and budget. Change the mapping in Settings if your form uses other ids.",
    "A form that is not listed there leaves nothing behind in this plugin.",
    "Photos stay in the form answer on the site; a request only counts them.",
    "When you mark a job done, the customer gets one email asking for a review, if Ask for a review is on and a Review link is set. Every finished job gets the same email; customers can opt out with the link in it.",
    "Every day, open and lost requests older than 12 months and accepted or done ones older than 6 years (counted from their last change) are deleted, with customers that have no request left. Change the periods in Settings.",
    "Set a notify email in Settings for owner notices. Without one, notices stay off.",
  ],
};

const STATUS_LABELS = { new: "New", quoted: "Quoted", accepted: "Accepted", done: "Done", lost: "Lost" };
const STATUSES = ["new", "quoted", "accepted", "done", "lost"];
const TABS = ["inbox", "customers", "calendar", "prices", "templates", "help"];
// Tabs that exist only while dated resources are on (their route answers 404 otherwise).
const OPTIONAL_TABS = ["calendar", "prices"];

// resources is filled when dated resources are on; the quote editor offers hire lines then.
const state = { tab: "", status: "new", counts: {}, request: null, resources: [] };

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

// shortDate is a day and month: "2 Dec".
function shortDate(iso) {
  const d = new Date(iso);
  return Number.isNaN(d.getTime()) ? "" : d.toLocaleDateString(undefined, { day: "numeric", month: "short" });
}

// outward is the part of a postcode before the first space.
function outward(postcode) { return (postcode || "").split(" ")[0]; }

function isUrgent(urgency) { return (urgency || "").startsWith("As soon"); }

function who(name) { return name || "No name"; }

// clashBadge is the note for a date more than one open request asks for.
function clashBadge(n) { return n >= 2 ? STRINGS.clash(n) : ""; }

// longDate is "Sat 12 Jun 2027" for a YYYY-MM-DD day.
function longDate(day) {
  const d = new Date(`${day}T00:00:00Z`);
  return Number.isNaN(d.getTime()) ? day : d.toLocaleDateString(undefined, { weekday: "short", day: "numeric", month: "short", year: "numeric", timeZone: "UTC" });
}

// requestValues are the rows for what an enquiry asked: date (with the clash
// note), space, units and budget. Empty values are left out.
function requestValues(r) {
  const rows = [];
  if (r.asked_date) {
    const badge = clashBadge(r.clash || 0);
    rows.push([STRINGS.dateAsked, longDate(r.asked_date) + (badge ? ` (${badge})` : "")]);
  }
  const space = r.resource_name || r.resource;
  if (space) rows.push([STRINGS.space, space]);
  if (r.units) rows.push([r.units_label || STRINGS.unitsDefault, String(r.units)]);
  if (r.budget) rows.push([STRINGS.budget, r.budget]);
  return rows;
}

// ---- Tabs

function show(panel) {
  for (const id of ["inbox", "request", "quote-preview", "customers", "calendar", "prices", "templates", "help"]) $(`#panel-${id}`).hidden = id !== panel;
  for (const t of TABS) $(`#tab-${t}`).classList.toggle("active", t === (panel === "request" || panel === "quote-preview" ? "inbox" : panel));
}

async function showTab(tab) {
  state.tab = tab;
  say("");
  if (tab === "inbox") return openInbox();
  if (tab === "customers") return openCustomers();
  if (tab === "calendar") return openCalendar();
  if (tab === "prices") return openPrices();
  if (tab === "templates") return openTemplates();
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
  const meta = [item.service, outward(item.postcode), item.review_sent_at ? STRINGS.reviewAsked(shortDate(item.review_sent_at)) : "",
    item.asked_date ? shortDate(item.asked_date) : "", item.units ? String(item.units) : "", item.resource_name || item.resource]
    .filter(Boolean).join(" · ");
  const name = td(who(item.name));
  const badge = clashBadge(item.clash || 0);
  if (badge) name.append(" ", el("span", { className: "badge", textContent: badge }));
  const tr = el("tr", { className: "clickable" },
    name, td(meta, "row-meta"), td(flag, "row-meta"), td(age(item.created_at), "row-meta"));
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
    ...field(STRINGS.howSoon, r.urgency), ...requestValues(r).flatMap(([label, value]) => field(label, value)),
    ...field(STRINGS.cameFrom, r.source_title || r.source_path));
  const out = [
    button(STRINGS.back, () => showTab("inbox"), { className: "link" }),
    el("h2", { textContent: title }),
    statusBox(r), ...(r.review_sent_at ? [p(STRINGS.reviewAsked(shortDate(r.review_sent_at)), "muted")] : []), facts,
    el("h2", { textContent: STRINGS.message }), el("p", { className: "pre", textContent: r.message || "-" }),
    photoLine(r),
  ];
  if (r.extras) out.push(el("h2", { textContent: STRINGS.unmapped }), el("p", { className: "pre", textContent: r.extras }));
  out.push(templateActions(r), quoteBox(r), detailsBox(r), notesBox(r), historyBox(r));
  root.replaceChildren(...out.filter(Boolean));
}

// photoLine links to the form answer when the host can open an admin screen.
function photoLine(r) {
  const n = r.photo_count || 0;
  if (n > 0 && r.submission_id && typeof hatamoto.openAdmin === "function") {
    return el("div", { className: "row" }, p(STRINGS.photos(n), "muted"), button(STRINGS.openPhotos, () => {
      // The call must follow the click directly: no await before it.
      hatamoto.openAdmin({ screen: "form.submission", id: r.submission_id })
        .then(() => { /* {ok:false}: core shows its own note, nothing to do. */ })
        .catch(() => say(STRINGS.openFailed, true));
    }));
  }
  return n > 0 ? p(STRINGS.photoNote(n, r.form_slug), "muted") : null;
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

// ---- Quote

// qs is the editor state of the open request's quote: the server document and
// the draft being edited. Line fields stay as typed text until Save.
const qs = { doc: null, draft: null, dirty: false };

function draftFromDoc(doc) {
  const cur = doc.currency;
  const src = doc.draft || doc.latest;
  const lines = (src ? src.lines : []).map((l) => ({
    description: l.description, qty: formatQty(l.qty_h), unit: l.unit,
    price: decimalAmount(l.unit_price_minor, cur), optional: l.optional, ticked: l.ticked,
  }));
  const dep = doc.draft ? doc.draft.deposit : { rule: "", percent: null, fixed_minor: null };
  return {
    rev: doc.draft ? doc.draft.rev : 0,
    validUntil: doc.draft ? doc.draft.valid_until : "",
    depRule: dep.rule || "",
    depPercent: dep.percent === null ? "" : String(dep.percent),
    depFixed: dep.fixed_minor === null ? "" : decimalAmount(dep.fixed_minor, cur),
    lines,
  };
}

// draftBody parses the typed draft; it returns { error } for the first problem.
function draftBody(doc, d) {
  const lines = [];
  for (const [i, l] of d.lines.entries()) {
    const qty = parseQty(l.qty);
    const price = parseMoney(l.price, doc.currency);
    if (!l.description.trim() || qty === null || price === null) return { error: STRINGS.badLine(i + 1) };
    lines.push({ description: l.description, qty_h: qty, unit: l.unit, unit_price_minor: price, optional: l.optional, ticked: l.optional && l.ticked });
  }
  const deposit = { rule: d.depRule, percent: null, fixed_minor: null };
  if (d.depRule === "percent") {
    if (!/^\d{1,3}$/.test(d.depPercent) || Number(d.depPercent) > 100) return { error: STRINGS.badDeposit };
    deposit.percent = Number(d.depPercent);
  }
  if (d.depRule === "fixed") {
    const fixed = parseMoney(d.depFixed, doc.currency);
    if (fixed === null || fixed < 0) return { error: STRINGS.badDeposit };
    deposit.fixed_minor = fixed;
  }
  if (d.validUntil && !/^\d{4}-\d{2}-\d{2}$/.test(d.validUntil)) return { error: STRINGS.badDate };
  return { body: { rev: d.rev, valid_until: d.validUntil, deposit, lines } };
}

// sendHoldOffer says whether Send offers to hold the asked date, and if the box starts ticked.
function sendHoldOffer(r, resources) {
  if (!r || resources.length === 0 || !r.asked_date || !r.resource_slug || r.has_date) return null;
  return { checked: Boolean(r.hold_on_send), days: r.hold_days || 7 };
}

// sendBody is the body of POST /admin/quotes/{id}/send.
function sendBody(rev, r, hold) {
  return hold ? { rev, hold: { resource: r.resource_slug, date: r.asked_date } } : { rev };
}

// templateActions are the buttons that turn the enquiry into a held date and a proposal.
function templateActions(r) {
  const row = el("div", { className: "row" });
  if (state.resources.length > 0 && r.asked_date && r.resource_slug) {
    row.append(button(STRINGS.holdDate(shortDate(r.asked_date)), async () => {
      try {
        await api("POST", "/admin/dates/hold", { resource: r.resource_slug, date: r.asked_date, request_id: r.id });
        say(STRINGS.held);
      } catch (e) {
        say(e.status === 409 ? STRINGS.holdTaken : e.message, true);
      }
    }));
  }
  const slot = el("div", {});
  row.append(button(STRINGS.fromTemplate, () => openTemplatePicker(r, slot)));
  return el("div", {}, row, slot);
}

// applyTemplateTo makes the quote when the request has none, then fills it.
// A new quote starts as a draft at rev 1; the request still holds the old null.
async function applyTemplateTo(r, templateId) {
  let quoteId = r.quote ? r.quote.id : 0;
  let rev = r.quote && qs.draft ? qs.draft.rev : 0;
  if (!quoteId) {
    const made = await run(() => api("POST", `/admin/requests/${r.id}/quote`));
    if (!made) return;
    quoteId = made.id;
    rev = 1;
  }
  const doc = await run(() => api("POST", `/admin/quotes/${quoteId}/template`, { template_id: templateId, rev }));
  if (!doc) return;
  await openRequest(r.id);
  say(doc.unpriced > 0 ? STRINGS.unpriced : STRINGS.templateApplied, doc.unpriced > 0);
}

async function openTemplatePicker(r, slot) {
  const data = await run(() => api("GET", "/admin/templates"));
  if (!data) return;
  if (data.templates.length === 0) { slot.replaceChildren(p(STRINGS.noTemplates, "muted")); return; }
  const sel = el("select", {}, el("option", { value: "", textContent: STRINGS.pickTemplate }),
    ...data.templates.map((t) => el("option", { value: String(t.id), textContent: t.name })));
  const apply = async () => {
    if (!sel.value) { say(STRINGS.pickTemplate, true); return; }
    await applyTemplateTo(r, Number(sel.value));
  };
  const hasLines = Boolean(r.quote && qs.draft && qs.draft.lines.length > 0);
  slot.replaceChildren(el("div", { className: "row" }, sel,
    hasLines ? confirmButton(STRINGS.applyTemplate, STRINGS.applyArmed, STRINGS.applyHint, apply) : button(STRINGS.applyTemplate, apply, { className: "primary" })));
}

function quoteBox(r) {
  const box = el("div", { className: "panel-box quote-box" });
  if (!r.quote) {
    box.append(el("h2", { textContent: STRINGS.quote }),
      button(STRINGS.startQuote, async () => {
        if (await run(() => api("POST", `/admin/requests/${r.id}/quote`))) openRequest(r.id);
      }, { className: "primary" }));
    return box;
  }
  loadQuote(box, r.quote.id);
  return box;
}

async function loadQuote(box, quoteId) {
  const doc = await run(() => api("GET", `/admin/quotes/${quoteId}`));
  if (!doc) return;
  qs.doc = doc;
  qs.draft = draftFromDoc(doc);
  qs.dirty = false;
  qs.holdWanted = null;
  paintQuote(box);
}

function quoteTitle(doc) {
  if (doc.draft) {
    const sent = doc.latest ? STRINGS.nextVersion(doc.draft.version) : "";
    return `${STRINGS.quote} ${doc.ref} (${STRINGS.quoteDraft}${sent})`;
  }
  return `${STRINGS.quote} ${doc.ref} (${doc.latest ? STRINGS.quoteSent(doc.latest.version) : STRINGS.quoteDraft})`;
}

function depositSummary(doc, d) {
  const def = doc.defaults;
  const rule = d.depRule || def.deposit_rule;
  if (rule === "none") return STRINGS.depositText.none();
  if (rule === "fixed") {
    const minor = d.depRule === "fixed" ? parseMoney(d.depFixed, doc.currency) : def.deposit_fixed_minor;
    return STRINGS.depositText.fixed(formatMoney(minor ?? 0, doc.currency));
  }
  return STRINGS.depositText.percent(d.depRule === "percent" ? d.depPercent : def.deposit_percent);
}

// percentText shows basis points as a percentage (display only).
function percentText(bp) { return `${Number((bp / 100).toFixed(2))}%`; }

function paintQuote(box) {
  const { doc, draft } = qs;
  const touch = () => { qs.dirty = true; };
  const parts = [el("h2", { textContent: quoteTitle(doc) })];
  const mailedLatest = doc.mailed_at && doc.latest && doc.mailed_version === doc.latest.version;
  if (mailedLatest) parts.push(p(STRINGS.mailedAt(stamp(doc.mailed_at)), "muted"));
  else if (doc.latest && !doc.draft) parts.push(p(STRINGS.notMailed, "muted"));

  const valid = el("input", { type: "date", value: draft.validUntil });
  valid.addEventListener("input", () => { draft.validUntil = valid.value; touch(); });
  parts.push(el("div", { className: "row" }, labelled(STRINGS.validUntil, valid), el("span", { className: "muted", textContent: STRINGS.validDefault(doc.defaults.valid_days) })));

  const body = el("tbody");
  for (const [i, l] of draft.lines.entries()) body.append(quoteLineRow(box, l, i));
  const head = el("tr", {}, th(STRINGS.lineDesc), th(STRINGS.lineQty), th(STRINGS.lineUnit), th(STRINGS.linePrice), th(STRINGS.lineOptional), th(STRINGS.lineTicked), th(""));
  parts.push(el("div", { className: "table-scroll" }, el("table", { className: "quote-lines" }, el("thead", {}, head), body)));
  const add = button(STRINGS.addLine, () => {
    draft.lines.push({ description: "", qty: "1", unit: "", price: "", optional: false, ticked: false });
    touch();
    paintQuote(box);
  });
  add.disabled = draft.lines.length >= 50;
  if (add.disabled) add.title = STRINGS.maxLines;
  parts.push(el("div", { className: "row" }, add));
  if (state.resources.length > 0) parts.push(hireRow(doc, draft, () => { touch(); paintQuote(box); }));

  parts.push(depositRow(doc, draft, touch, box));
  parts.push(p(STRINGS.summary(doc.defaults.tax_rate_bp > 0 ? percentText(doc.defaults.tax_rate_bp) : "", doc.defaults.prices_include_tax, depositSummary(doc, draft)), "muted"));
  parts.push(totalsBlock(doc, doc.draft ? doc.draft.totals : null, doc.defaults.tax_rate_bp));
  if (doc.min_total_minor > 0) parts.push(p(STRINGS.minSpend(formatMoney(doc.min_total_minor, doc.currency)), "muted"));
  if (qs.dirty) parts.push(p(STRINGS.unsavedTotals, "muted"));
  parts.push(quoteButtons(box));
  parts.push(sentList(doc));
  box.replaceChildren(...parts);
}

function quoteLineRow(box, l, i) {
  const text = (key, cls, extra = {}) => {
    const input = el("input", { type: "text", value: l[key], className: cls, ...extra });
    input.addEventListener("input", () => { l[key] = input.value; qs.dirty = true; });
    return input;
  };
  const optional = el("input", { type: "checkbox", checked: l.optional });
  const ticked = el("input", { type: "checkbox", checked: l.ticked, disabled: !l.optional });
  optional.addEventListener("change", () => { l.optional = optional.checked; if (!l.optional) l.ticked = false; qs.dirty = true; paintQuote(box); });
  ticked.addEventListener("change", () => { l.ticked = ticked.checked; qs.dirty = true; });
  const remove = button(STRINGS.removeLine, () => { qs.draft.lines.splice(i, 1); qs.dirty = true; paintQuote(box); });
  return el("tr", {}, el("td", {}, text("description", "wide", { maxLength: 200 })), el("td", {}, text("qty", "short")),
    el("td", {}, text("unit", "short", { maxLength: 20 })), el("td", {}, text("price", "short")),
    el("td", {}, optional), el("td", {}, ticked), el("td", {}, remove));
}

function depositRow(doc, d, touch, box) {
  const select = el("select", {});
  for (const [value, label] of [["", STRINGS.depositSettings], ["none", STRINGS.depositNone], ["fixed", STRINGS.depositFixed], ["percent", STRINGS.depositPercent]]) {
    select.append(el("option", { value, textContent: label }));
  }
  select.value = d.depRule;
  select.addEventListener("change", () => { d.depRule = select.value; touch(); paintQuote(box); });
  const row = el("div", { className: "row" }, labelled(STRINGS.depositLabel, select));
  if (d.depRule === "percent" || d.depRule === "fixed") {
    const key = d.depRule === "percent" ? "depPercent" : "depFixed";
    const value = el("input", { type: "text", className: "short", value: d[key] });
    value.addEventListener("input", () => { d[key] = value.value; touch(); });
    row.append(value);
  }
  return row;
}

function totalsBlock(doc, t, taxBP) {
  if (!t) return p("");
  const cur = doc.currency;
  const rows = [[STRINGS.subtotal, t.subtotal_minor], [STRINGS.tax, t.tax_minor], [STRINGS.total, t.total_minor], [STRINGS.depositDue, t.deposit_minor]]
    .filter(([label]) => taxBP > 0 || label !== STRINGS.tax);
  const table = el("table", { className: "totals" }, el("tbody", {}, ...rows.map(([label, minor]) => el("tr", {}, td(label), td(formatMoney(minor, cur), "num")))));
  const out = [table];
  if (t.extras_minor > 0) out.push(p(STRINGS.extrasNote(formatMoney(t.extras_minor, cur)), "muted"));
  return el("div", {}, ...out);
}

async function saveQuote(box) {
  const parsed = draftBody(qs.doc, qs.draft);
  if (parsed.error) { say(parsed.error, true); return false; }
  const doc = await run(() => api("POST", `/admin/quotes/${qs.doc.id}`, parsed.body));
  if (!doc) return false;
  qs.doc = doc;
  qs.draft = draftFromDoc(doc);
  qs.dirty = false;
  paintQuote(box);
  say(STRINGS.quoteSaved);
  return true;
}

async function sendQuote(box) {
  const hold = Boolean(qs.holdBox && qs.holdBox.checked && sendHoldOffer(state.request, state.resources));
  if (qs.dirty && !(await saveQuote(box))) return;
  const reload = () => openRequest(state.request.id);
  try {
    const res = await api("POST", `/admin/quotes/${qs.doc.id}/send`, sendBody(qs.draft.rev, state.request, hold));
    await reload();
    say(res.hold === "taken" ? STRINGS.sentHoldTaken(res.version) : res.hold === "held" ? STRINGS.sentHeld(res.version) : STRINGS.sentOk(res.version));
  } catch (e) {
    say(e.message, true);
    // A mail failure still froze the version: show it so Send again is offered.
    if (e.status === 503) await loadQuote(box, qs.doc.id);
  }
}

function quoteButtons(box) {
  const { doc } = qs;
  const row = el("div", { className: "row" });
  row.append(button(STRINGS.saveQuote, () => saveQuote(box), { className: "primary" }));
  row.append(button(STRINGS.preview, () => openPreview(box)), button(STRINGS.print, () => openPreview(box)));
  const again = !doc.draft && !qs.dirty && Boolean(doc.latest);
  const send = confirmButton(again ? STRINGS.sendAgain : STRINGS.sendQuote, STRINGS.sendArmed, STRINGS.sendHint, () => sendQuote(box));
  send.disabled = !doc.can_send.ok && !qs.dirty;
  row.append(send);
  const offer = sendHoldOffer(state.request, state.resources);
  qs.holdBox = null;
  if (offer) {
    // The choice lives in qs, so a repaint (Add line, deposit rule) keeps it.
    if (qs.holdWanted == null) qs.holdWanted = offer.checked;
    qs.holdBox = el("input", { type: "checkbox", checked: qs.holdWanted });
    qs.holdBox.addEventListener("change", () => { qs.holdWanted = qs.holdBox.checked; });
    row.append(el("label", {}, qs.holdBox, ` ${STRINGS.holdOnSend(offer.days)}`));
  }
  if (send.disabled) row.append(el("span", { className: "muted", textContent: doc.can_send.reason }));
  return row;
}

function sentList(doc) {
  if (!doc.sent.length) return el("div");
  const list = el("ul", { className: "history" });
  for (const v of doc.sent) {
    list.append(el("li", { textContent: `v${v.version} · ${stamp(v.sent_at)} · ${formatMoney(v.total_minor, v.currency || doc.currency)} · ${v.hash.slice(0, 8)}` }));
  }
  return el("div", {}, el("b", { textContent: STRINGS.sentVersions }), list);
}

// openPreview shows the quote as the customer sees it, from the server's
// numbers: the saved draft, or the latest sent version when there is no draft.
function openPreview(box) {
  const { doc } = qs;
  const v = doc.draft || doc.latest;
  const cur = doc.latest && !doc.draft ? doc.latest.currency : doc.currency;
  const totals = doc.draft
    ? doc.draft.totals
    : { subtotal_minor: v.subtotal_minor, tax_minor: v.tax_minor, total_minor: v.total_minor, deposit_minor: v.deposit_minor, extras_minor: 0 };
  const lines = doc.draft ? doc.draft.lines : v.lines;
  const row = (l) => el("tr", {}, td(l.description), td(`${formatQty(l.qty_h)}${l.unit ? ` ${l.unit}` : ""}`, "num"),
    td(formatMoney(l.unit_price_minor, cur), "num"), td(formatMoney(l.line_total_minor, cur), "num"));
  const included = lines.filter((l) => !l.optional || l.ticked);
  const extras = lines.filter((l) => l.optional && !l.ticked);
  const out = [
    button(STRINGS.closePreview, () => { show("request"); }, { className: "link" }),
    el("h2", { textContent: STRINGS.previewTitle(doc.ref, doc.draft ? 0 : v.version) }),
    p(STRINGS.previewNote, "muted"),
    el("table", {}, el("tbody", {}, ...included.map(row))),
    totalsBlock({ currency: cur }, totals, doc.draft ? doc.defaults.tax_rate_bp : v.tax_rate_bp),
  ];
  if (extras.length) out.push(el("h3", { textContent: STRINGS.previewExtras }), el("table", {}, el("tbody", {}, ...extras.map(row))));
  const terms = doc.draft ? "" : v.terms;
  if (terms) out.push(el("p", { className: "pre", textContent: terms }));
  $("#panel-quote-preview").replaceChildren(...out);
  show("quote-preview");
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
    const box = el("div", { className: "panel-box csv-box" });
    if (typeof hatamoto.download === "function") {
      box.append(button(STRINGS.downloadCsv, () => {
        // The call must follow the click directly: no await before it.
        hatamoto.download({ path: "/admin/exports/customers.csv" })
          .then(() => { /* {ok:false}: core shows its own note, nothing to do. */ })
          .catch(() => say(STRINGS.downloadFailed, true));
      }));
    } else {
      box.append(copyField("/api/v1/p/quotes/admin/exports/customers.csv"), p(STRINGS.csvHint, "muted"));
    }
    root.append(box);
  }
}

// ---- Settings help

function openHelp() {
  show("help");
  $("#panel-help").replaceChildren(...STRINGS.help.map((t) => p(t)));
}

// ---- Startup

for (const tab of TABS) $(`#tab-${tab}`).addEventListener("click", () => showTab(tab));

// revealOptionalTabs shows the tabs whose route answers: a 404 means dates are off.
async function revealOptionalTabs() {
  try {
    const cal = await api("GET", "/admin/calendar");
    state.resources = (cal.resources || []).map((r) => ({ slug: r.slug, name: r.name }));
  } catch (e) {
    if (e.status !== 503) return;
  }
  for (const t of OPTIONAL_TABS) $(`#tab-${t}`).hidden = false;
}

const started = hatamoto.ready.then(async () => {
  await revealOptionalTabs();
  const want = typeof location !== "undefined" ? location.hash.slice(1) : "";
  const known = TABS.includes(want) && !(OPTIONAL_TABS.includes(want) && $(`#tab-${want}`).hidden);
  await showTab(known ? want : "inbox");
});

if (typeof module !== "undefined") {
  module.exports = { state, started, STRINGS, age, outward, photoLine, isUrgent, showTab, confirmButton, clashBadge, requestValues, applyTemplateTo, sendHoldOffer, sendBody, quoteButtons, qs };
}
