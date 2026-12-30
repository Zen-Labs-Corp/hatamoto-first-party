// Listings admin page: the Inventory, Enquiries, Map, Alerts, Claims, Contributors, Edits, Submissions, Reviews, Reports, Featured spots and Plans tabs.
// It runs in a sandboxed iframe and reaches the plugin only through the
// hatamoto bridge. Text is set with textContent or value, never as markup.
// The frame cannot download, so the CSV address is shown in a field that
// selects on click.
const $ = (sel) => document.querySelector(sel);

const BASE = "/api/v1/p/listings";

const STRINGS = {
  dash: "-",
  allKinds: "All kinds",
  was: "was",
  showing: (n, m) => `Showing ${n} of ${m}`,
  reconciled: "index last reconciled",
  never: "Not reconciled yet: the index fills within a few minutes or after an import",
  csvHint: "The frame cannot download. Select the address, copy it and open it in a new tab.",
  editHint: "Open this entry in Content. Entry id:",
  noAlerts: "No alerts yet.",
  alertCounts: (p, a) => `${a} active, ${p} waiting for confirmation`,
  deleteWord: "Delete",
  deleted: "Alert deleted",
  empty: "No entries in the index yet.",
  noMatch: "No entries match.",
  previous: "Previous",
  next: "Next",
  page: (n, m) => `Page ${n} of ${m}`,
  selected: "Selected. Press Ctrl+C to copy.",
  edit: "Edit",
  exportCsv: "Export CSV",
  noEnquiries: "No enquiries yet.",
  noEnquiriesMatch: "No enquiries match.",
  saved: "Saved",
  confirmWord: (w) => `Confirm ${w}`,
  bookTime: "Book a time",
  appointment: "Appointment",
  appointmentBooked: "Appointment booked",
  confirmedColumn: "Confirmed",
  save: "Save",
  pickTime: "Pick a date and time.",
  confirmSent: "Confirmation sent",
  confirmNoAddress: "Saved; no valid address to mail",
  confirmNoMail: "Saved; mail is not configured",
  confirmNoLink: "set the site address for the calendar link",
  idHint: "Open Forms > submissions and find this id",
  gone: "submission no longer kept",
  mailUnavailable: "mail not configured",
  mailLimited: "mail quota reached",
  replyLimited: "daily limit for this address reached",
  mailNone: "not mailed",
  ownerMissing: "Set the owner address in Settings: enquiries without a contact person are stored but not mailed.",
  mailDown: "Mail is not configured: enquiries are stored, no mail was sent.",
  today: "Today",
  yesterday: "Yesterday",
  question: "Question",
  offer: "Offer",
  geocoderLine: (g, key, host) => `Geocoder: ${g}${g === "off" ? "" : key ? ", key set" : ", no key"}${host ? `, requests identify ${host}` : ""}`,
  mapCounts: (q, w, m, o) => `${q} queued, ${w} waiting for a retry, ${m} not found. Office: ${o}.`,
  mapEmpty: "Nothing is waiting.",
  retry: "Retry",
  queueAll: "Queue all",
  queuedN: (n) => `Queued ${n}`,
  noClaims: "No claims here.",
  noPlacements: "No featured spots here.",
  noPlans: "No plans yet.",
  stripeOff: "Stripe keys are not set: nobody can pay for a spot yet.",
  testMode: "Stripe test mode is on.",
  placementCounts: (a, e, h) => `Active ${a} \u00b7 Ending soon ${e} \u00b7 Held ${h}`,
  revenueLine: (month, amounts, n) => `${month}: ${amounts} from ${n} ${n === 1 ? "spot" : "spots"}`,
  siteScope: "Site front page",
  scopeKinds: { category: "Category", area: "Area", site: "Site front page" },
  placementFilters: { active: "Active", ending: "Ending soon", held: "Held", past: "Past", all: "All" },
  datesRange: (a, b) => `${a} to ${b}`,
  heldFor: (n) => `held ${n} min`,
  freesAt: (t) => `checkout frees ${t}`,
  endsIn: (d) => `ends in ${d} d`,
  compWord: "comp",
  paidNotPlaced: "paid, not placed",
  refund: "Refund",
  refundAsk: "Refund the whole payment on Stripe?",
  cancelPlacement: "Cancel",
  cancelAsk: "Cancel this spot?",
  placementDone: { refund: "Refunded", cancel: "Cancelled" },
  compTitle: "Give a free spot",
  compAdd: "Give spot",
  compDone: "Spot given",
  needComp: "Choose a plan and type the scope id and the entry id.",
  planSaved: "Plan saved",
  planDeleted: "Plan deleted",
  planDelete: "Delete",
  planDeleteAsk: "Delete this plan? Its placements stay in the books.",
  planAdd: "Add plan",
  needPlan: "Enter a title and a price such as 29.00.",
  planCols: { title: "Title", kind: "Where", ids: "Scope ids (comma list)", days: "Days", price: "Price", currency: "Currency", spots: "Spots", active: "On sale" },
  noContributors: "No contributors yet.",
  noCreditPlans: "No credit plans yet.",
  noSales: "No sales yet.",
  creditPlanCols: { title: "Title", credits: "Entries", days: "Days", featured: "Featured days", price: "Price", currency: "Currency", sort: "Order", active: "On sale" },
  creditSummary: (month, amounts, n, live, featured) => `${amounts ? `${month}: ${amounts} from ${n} ${n === 1 ? "sale" : "sales"}` : `${month}: no sales`} \u00b7 ${live} live \u00b7 ${featured} featured \u00b7 - responses`,
  saleStatus: { open: "Awaiting payment", paid: "Paid", expired: "Expired", cancelled: "Cancelled" },
  creditsUsed: (used, n) => `${used} of ${n} used`,
  removeCredits: "Remove credits",
  removeCreditsAsk: "Remove all unused credits of this account? Spent credits stay spent.",
  creditsRemoved: "Credits removed",
  switchWord: { waiting: "Waiting", approved: "Approved", rejected: "Rejected" },
  methods: { listed_code: "Code to listed email", domain_code: "Code to website domain", manual: "Manual", submission: "Added the entry" },
  noEdits: "No suggested edits here.",
  noSubs: "No new entries here.",
  editsOff: "Suggested edits are off on this site: open the entry and copy the changes.",
  openWord: "Open",
  doneWord: "Done",
  stage: "Stage for review",
  stageAgain: "Stage again",
  staged: "Started. Review it under Changes when the run ends.",
  runFailed: "The run could not start. Use Open in editor.",
  openEditor: "Open in editor",
  decline: "Mark declined",
  declineAsk: "Why? The contributor reads this.",
  noteMissing: "Write a note for the contributor.",
  declined: "Marked declined",
  sameEntry: (name) => `Same as ${name}`,
  sameSub: (id) => `Same as submission #${id}`,
  tooBig: "Too big to stage: use Open in editor.",
  noWaiting: "Nothing is waiting for you.",
  approve: "Approve",
  reject: "Reject",
  rejected: "Rejected.",
  approved: "Approved. It goes live in a few minutes.",
  reviewInChanges: "Review in Changes",
  tooBigPost: "Too big to stage: ask the contributor to shorten it.",
  waitingWhy: {
    first_post: "first entry · new contributor",
    all_posts: "every entry is checked",
    link: "has an outside link, or a link to a site not linked before",
    text_edit: "text edited after going live",
    not_auto: "not published automatically",
    not_covered: "type not covered by the standing rule",
    not_staged: "not staged · slug was taken",
  },
  waitingTab: (n) => (n ? `Waiting for you (${n})` : "Waiting for you"),
  approve: "Approve",
  reject: "Reject",
  revoke: "Revoke",
  transfer: "Transfer",
  yes: "Yes",
  cancel: "Cancel",
  auto: "approved automatically",
  decided: { approve: "Claim approved", reject: "Claim rejected", revoke: "Claim ended", transfer: "Claim transferred" },
  transferAsk: "Make this the only manager of the entry?",
  deleteAsk: "Delete this account with its sessions and claims?",
  contributorDeleted: "Account deleted",
  states: { queued: "Queued", waiting: "Waiting", missed: "Not found" },
  noReviews: "No review waits for a check.",
  noReports: "No reports here.",
  publish: "Publish",
  removeWord: "Remove",
  removeReview: "Remove, tell the reviewer why",
  keepBoth: "Keep, tell both why",
  removeBoth: "Remove, tell both why",
  askProof: "Ask the reviewer for proof",
  reasonsHint: "Reasons (sent by email)",
  reasonsShort: "Write the reasons first (10 to 2000 characters).",
  reportSwitch: { open: "Open", decided: "Decided" },
  reportDecided: { keep: "Report decided, review kept", remove: "Report decided, removed", "ask-proof": "The reviewer was asked for proof" },
  reviewPublished: "Review published",
  reviewRemoved: "Review removed",
  byBusiness: "reported by the business",
  byVisitor: "reported by a visitor",
  reasonWords: { fake: "Not a real visitor", conflict: "Conflict of interest", offensive: "Offensive", personal_data: "Personal data", illegal: "Illegal content", other: "Other" },
  replyWord: "Reply",
  reviewWord: "Review",
  askedWord: "Proof asked",
};

const STATUS_LABELS = { new: "New", contacted: "Contacted", booked: "Booked", closed: "Closed" };
const DAYS = ["Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"];
const MONTHS = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];

const COLUMNS = 8;

const state = { q: "", status: "", market: "", page: 1 };
const enq = { status: "", entry: "", kind: "", page: 1 };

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

// enquiriesCell is the count, with a line per kind when the entry has any.
function enquiriesCell(it) {
  const td = cell(String(it.enquiries ?? STRINGS.dash));
  const kinds = Object.entries(it.kinds || {}).sort((a, b) => b[1] - a[1] || (a[0] < b[0] ? -1 : 1));
  if (kinds.length) {
    td.append(el("br", {}), el("small", { textContent: kinds.map(([k, n]) => `${kindLabel(k, "Viewing")} ${n}`).join(", ") }));
  }
  return td;
}

function rowFor(it, currency) {
  const edit = el("td", {});
  edit.append(button(STRINGS.edit, () => {
    say(`${STRINGS.editHint} ${it.id}`);
    edit.replaceChildren(copyField(it.id));
  }));
  const days = it.days_listed === null || it.days_listed === undefined ? STRINGS.dash : String(it.days_listed);
  return el("tr", {},
    cell(it.name || it.id), cell(label(it.status)), cell(priceCell(it, currency)), cell(days),
    enquiriesCell(it), cell(String(it.booked ?? STRINGS.dash)), cell(String(it.alert_matches ?? STRINGS.dash)), edit);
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
  for (const t of ["alerts", "claims", "contributors", "edits", "submissions", "waiting", "reviews", "reports", "sales", "featured", "plans"]) $(`#tab-${t}`).hidden = data.role !== "owner";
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

// ---- Enquiries tab ----

function humanKind(k) {
  const s = String(k).replace(/_/g, " ");
  return s.charAt(0).toUpperCase() + s.slice(1);
}

function kindLabel(kind, visit) {
  if (kind === "viewing") return visit || STRINGS.dash;
  if (kind === "info") return STRINGS.question;
  if (kind === "offer") return STRINGS.offer;
  return kind ? humanKind(kind) : STRINGS.dash;
}

const two = (n) => String(n).padStart(2, "0");
const clock = (d) => `${two(d.getHours())}:${two(d.getMinutes())}`;

// received is the list time in the browser's zone: "Today 09:12", "Yesterday
// 17:40", a weekday within six days, else the date.
function received(iso, nowDate = new Date()) {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return STRINGS.dash;
  const midnight = (x) => new Date(x.getFullYear(), x.getMonth(), x.getDate()).getTime();
  const days = Math.round((midnight(nowDate) - midnight(d)) / 86400000);
  if (days === 0) return `${STRINGS.today} ${clock(d)}`;
  if (days === 1) return `${STRINGS.yesterday} ${clock(d)}`;
  if (days > 1 && days <= 6) return `${DAYS[d.getDay()]} ${clock(d)}`;
  return `${d.getDate()} ${MONTHS[d.getMonth()]}`;
}

// zonedLabel formats d in the time zone zone, "" when the zone is unusable.
function zonedLabel(d, zone) {
  try {
    const parts = {};
    new Intl.DateTimeFormat("en-GB", {
      timeZone: zone, weekday: "short", day: "numeric", month: "short", hour: "2-digit", minute: "2-digit", hourCycle: "h23",
    }).formatToParts(d).forEach((p) => { parts[p.type] = p.value; });
    return `${parts.weekday} ${parts.day} ${parts.month} ${parts.hour}:${parts.minute}`;
  } catch {
    return "";
  }
}

// whenLabel shows iso in the site's time zone when zone is given, else in the browser's.
function whenLabel(iso, zone) {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return STRINGS.dash;
  const zoned = zone ? zonedLabel(d, zone) : "";
  if (zoned) return zoned;
  return `${DAYS[d.getDay()]} ${d.getDate()} ${MONTHS[d.getMonth()]} ${clock(d)}`;
}

let enquiriesLoaded = false;

function enquiryQuery() {
  const query = {};
  for (const k of ["status", "entry", "kind"]) if (enq[k]) query[k] = enq[k];
  return query;
}

function enquiryCsvPath() {
  const qs = Object.entries(enquiryQuery()).map(([k, v]) => `${k}=${encodeURIComponent(v)}`).join("&");
  return `${BASE}/admin/enquiries.csv${qs ? `?${qs}` : ""}`;
}

function mailNote(mail) {
  return { unavailable: STRINGS.mailUnavailable, rate_limited: STRINGS.mailLimited, none: STRINGS.mailNone }[mail] || "";
}

function confirmMessage(ans) {
  const parts = [];
  if (ans.confirm_mail === "sent") parts.push(STRINGS.confirmSent);
  else if (ans.confirm_mail === "none") parts.push(STRINGS.confirmNoAddress);
  else if (ans.confirm_mail === "unavailable") parts.push(STRINGS.confirmNoMail);
  else parts.push(STRINGS.saved);
  if (ans.ics_link === false) parts.push(STRINGS.confirmNoLink);
  return parts.join("; ");
}

async function act(promise, after) {
  try {
    const ans = await promise;
    await loadEnquiries();
    if (after) say(after(ans));
  } catch (e) {
    say(e.message, true);
  }
}

function bookedLabel(realty) {
  return realty ? STRINGS.appointmentBooked : STATUS_LABELS.booked;
}

function statusSelect(it, realty) {
  const sel = el("select", {});
  for (const v of ["new", "contacted", "booked", "closed"]) {
    sel.append(el("option", { value: v, textContent: v === "booked" ? bookedLabel(realty) : STATUS_LABELS[v], disabled: v === "booked" }));
  }
  sel.value = it.status;
  sel.addEventListener("change", () => act(api("POST", `/admin/enquiries/${it.id}/status`, { status: sel.value })));
  return sel;
}

// visitKinds keep "Confirm <visit>"; realtyKinds are the kinds the plugin's own forms send.
const realtyKinds = new Set(["viewing", "info", "offer"]);
const visitKinds = new Set(["", ...realtyKinds]);

// hasRealty is true when the enquiries carry a kind the plugin's own forms
// send; only then do the viewing and appointment words apply.
function hasRealty(data) {
  return Object.keys(data.kinds || {}).some((k) => realtyKinds.has(k))
    || (data.items || []).some((it) => visitKinds.has(it.kind || ""));
}

function visitCell(it, visit, realty, zone) {
  const td = cell();
  if (it.confirmed_at) {
    td.append(whenLabel(it.confirmed_at, zone));
    return td;
  }
  if (it.kind === "info") return td; // a question books no time
  if (it.kind !== "viewing" && it.status === "closed") return td;
  if (!visitKinds.has(it.kind || "") && !realty) return td;
  const word = visitKinds.has(it.kind || "") ? STRINGS.confirmWord(visit.toLowerCase()) : STRINGS.bookTime;
  td.append(button(word, () => {
    const when = el("input", { type: "datetime-local" });
    const save = button(STRINGS.save, () => {
      const at = when.value || null;
      if (!at) {
        say(STRINGS.pickTime, true);
        return;
      }
      return act(api("POST", `/admin/enquiries/${it.id}/confirm`, { at }), confirmMessage);
    });
    td.replaceChildren(when, save);
  }));
  return td;
}

function enquiryRows(it, visit, realty, zone) {
  const main = el("tr", {},
    cell(received(it.created_at)), cell(it.entry_name || STRINGS.dash), cell(kindLabel(it.kind, visit)),
    cell(statusSelect(it, realty)), visitCell(it, visit, realty, zone));
  const detail = cell(`${it.name || STRINGS.dash} | ${it.email || STRINGS.dash} | `);
  detail.colSpan = 5;
  detail.append(copyField(it.submission_id), " ", it.found ? STRINGS.idHint : it.unknown ? STRINGS.dash : STRINGS.gone);
  const note = mailNote(it.staff_mail);
  if (note) detail.append(" | ", note);
  if (it.reply_mail === "rate_limited") detail.append(" | ", STRINGS.replyLimited);
  return [main, el("tr", { className: "detail" }, detail)];
}

function enquiryPager(data) {
  const pages = Math.max(1, Math.ceil(data.total / (data.per_page || 50)));
  const prev = button(STRINGS.previous, () => goEnquiries(enq.page - 1), { disabled: enq.page <= 1 });
  const next = button(STRINGS.next, () => goEnquiries(enq.page + 1), { disabled: enq.page >= pages });
  $("#enq-pager").replaceChildren(prev, el("span", { className: "muted", textContent: STRINGS.page(enq.page, pages) }), next);
}

function goEnquiries(page) {
  enq.page = page;
  return loadEnquiries();
}

async function loadEnquiries() {
  let data;
  try {
    const query = enquiryQuery();
    if (enq.page > 1) query.page = String(enq.page);
    data = await api("GET", "/admin/enquiries", null, query);
  } catch (e) {
    say(e.message, true);
    return;
  }
  enquiriesLoaded = true;
  say("");
  const visit = data.visit_label || "Viewing";
  const realty = hasRealty(data);
  const other = Object.keys(data.kinds || {}).some((k) => !realtyKinds.has(k));
  $("#enq-visit").textContent = !realty ? STRINGS.confirmedColumn : other ? STRINGS.appointment : visit;
  for (const o of Array.from($("#enq-status").children || [])) {
    if (o.value === "booked") o.textContent = bookedLabel(realty);
  }
  const entries = $("#enq-entry");
  if (!entries.filled) {
    entries.filled = true;
    for (const e of data.entries || []) entries.append(el("option", { value: e.id, textContent: e.name || e.id }));
  }
  const kinds = Object.entries(data.kinds || {}).sort((a, b) => b[1] - a[1] || (a[0] < b[0] ? -1 : 1));
  const kindSelect = $("#enq-kind");
  kindSelect.replaceChildren(
    el("option", { value: "", textContent: STRINGS.allKinds }),
    ...kinds.map(([k, n]) => el("option", { value: k, textContent: `${kindLabel(k, visit)} (${n})` })),
  );
  kindSelect.value = enq.kind || "";
  const notes = [];
  if (data.owner_email_set === false) notes.push(STRINGS.ownerMissing);
  if (data.mail_unavailable) notes.push(STRINGS.mailDown);
  const notice = $("#enq-notice");
  notice.textContent = notes.join(" ");
  notice.hidden = notes.length === 0;
  const owner = data.role === "owner";
  $("#enq-export").hidden = !owner;
  if (!owner) $("#enq-csv").hidden = true;
  const items = data.items || [];
  if (items.length) {
    $("#enq-rows").replaceChildren(...items.flatMap((it) => enquiryRows(it, visit, realty, data.time_zone || "")));
  } else {
    const text = enq.status || enq.entry || enq.kind ? STRINGS.noEnquiriesMatch : STRINGS.noEnquiries;
    $("#enq-rows").replaceChildren(el("tr", {}, el("td", { colSpan: 5, className: "muted", textContent: text })));
  }
  enquiryPager(data);
}

function setEnquiryFilter(key, value) {
  enq[key] = value;
  enq.page = 1;
  $("#enq-csv").hidden = true;
  return loadEnquiries();
}

$("#enq-status").addEventListener("change", () => setEnquiryFilter("status", $("#enq-status").value));
$("#enq-kind").addEventListener("change", () => setEnquiryFilter("kind", $("#enq-kind").value));
$("#enq-entry").addEventListener("change", () => setEnquiryFilter("entry", $("#enq-entry").value));
$("#enq-export").addEventListener("click", () => {
  if ($("#enq-export").hidden) return;
  $("#enq-csv").replaceChildren(copyField(enquiryCsvPath()), el("span", { className: "muted", textContent: STRINGS.csvHint }));
  $("#enq-csv").hidden = false;
});

// ---- Alerts tab (owner) ----

const alertsView = { page: 1, loaded: false };

function alertRow(it) {
  const when = (iso) => (iso ? whenLabel(iso) : STRINGS.dash);
  const del = el("td", {});
  del.append(button(STRINGS.deleteWord, async () => {
    try {
      await api("POST", `/admin/alerts/${it.id}/delete`);
      await loadAlerts();
      say(STRINGS.deleted);
    } catch (e) {
      say(e.message, true);
    }
  }));
  return el("tr", {},
    cell(it.email), cell(it.title || STRINGS.dash), cell(label(it.frequency)), cell(label(it.status)),
    cell(when(it.created_at)), cell(when(it.confirmed_at)), cell(when(it.last_sent_at)), del);
}

async function loadAlerts() {
  let data;
  try {
    data = await api("GET", "/admin/alerts", null, alertsView.page > 1 ? { page: String(alertsView.page) } : undefined);
  } catch (e) {
    say(e.message, true);
    return;
  }
  alertsView.loaded = true;
  say("");
  const counts = data.counts || {};
  $("#alerts-counts").textContent = STRINGS.alertCounts(counts.pending || 0, counts.active || 0);
  const rows = data.rows || [];
  if (rows.length) {
    $("#alerts-rows").replaceChildren(...rows.map(alertRow));
  } else {
    $("#alerts-rows").replaceChildren(el("tr", {}, el("td", { colSpan: 8, className: "muted", textContent: STRINGS.noAlerts })));
  }
  const pages = Math.max(1, Math.ceil(data.total / (data.per_page || 50)));
  const go = (p) => { alertsView.page = p; return loadAlerts(); };
  $("#alerts-pager").replaceChildren(
    button(STRINGS.previous, () => go(alertsView.page - 1), { disabled: alertsView.page <= 1 }),
    el("span", { className: "muted", textContent: STRINGS.page(alertsView.page, pages) }),
    button(STRINGS.next, () => go(alertsView.page + 1), { disabled: alertsView.page >= pages }));
}

// ---- Claims and Contributors tabs (owner) ----

const claimsView = { status: "waiting", page: 1 };
const contributorsView = { page: 1 };

// askFirst is a button that, once pressed, asks the question in the page and
// runs onYes only after Yes: the sandboxed frame has no modal dialogs.
function askFirst(text, question, onYes) {
  const box = el("span", {});
  const ask = button(text, () => {
    box.replaceChildren(
      el("span", { className: "muted", textContent: question + " " }),
      button(STRINGS.yes, onYes),
      button(STRINGS.cancel, () => box.replaceChildren(ask)));
  });
  box.append(ask);
  return box;
}

async function decideClaim(it, action) {
  try {
    await api("POST", `/admin/claims/${it.id}/${action}`);
    await loadClaims();
    say(STRINGS.decided[action]);
  } catch (e) {
    say(e.message, true);
  }
}

function claimRow(it) {
  const check = (STRINGS.methods[it.method] || label(it.method)) + (it.status === "approved" ? " \u2713" : "");
  const note = el("td", { className: "claim-note" });
  note.textContent = it.note || STRINGS.dash;
  const next = el("td", {});
  if (it.status === "waiting") {
    next.append(button(STRINGS.approve, () => decideClaim(it, "approve")), button(STRINGS.reject, () => decideClaim(it, "reject")));
  } else if (it.status === "approved") {
    if (it.auto) next.append(el("span", { className: "muted", textContent: STRINGS.auto + " " }));
    next.append(button(STRINGS.revoke, () => decideClaim(it, "revoke")),
      askFirst(STRINGS.transfer, STRINGS.transferAsk, () => decideClaim(it, "transfer")));
  } else {
    next.append(label(it.status));
  }
  return el("tr", {}, cell(it.entry || it.entity_id), cell(it.email), cell(check), note, next);
}

function claimsSwitch(counts) {
  return ["waiting", "approved", "rejected"].map((k) => button(`${STRINGS.switchWord[k]} ${counts[k] || 0}`, () => {
    claimsView.status = k;
    claimsView.page = 1;
    return loadClaims();
  }, { className: claimsView.status === k ? "active" : "" }));
}

function pageControls(view, box, total, perPage, reload) {
  const pages = Math.max(1, Math.ceil(total / (perPage || 50)));
  const go = (p) => { view.page = p; return reload(); };
  box.replaceChildren(
    button(STRINGS.previous, () => go(view.page - 1), { disabled: view.page <= 1 }),
    el("span", { className: "muted", textContent: STRINGS.page(view.page, pages) }),
    button(STRINGS.next, () => go(view.page + 1), { disabled: view.page >= pages }));
}

async function loadClaims() {
  let data;
  try {
    const query = { status: claimsView.status };
    if (claimsView.page > 1) query.page = String(claimsView.page);
    data = await api("GET", "/admin/claims", null, query);
  } catch (e) {
    say(e.message, true);
    return;
  }
  say("");
  $("#claims-switch").replaceChildren(...claimsSwitch(data.counts || {}));
  const rows = data.rows || [];
  if (rows.length) {
    $("#claims-rows").replaceChildren(...rows.map(claimRow));
  } else {
    $("#claims-rows").replaceChildren(el("tr", {}, el("td", { colSpan: 5, className: "muted", textContent: STRINGS.noClaims })));
  }
  pageControls(claimsView, $("#claims-pager"), data.total, data.per_page, loadClaims);
}

function contributorRow(it) {
  const when = (iso) => (iso ? whenLabel(iso) : STRINGS.dash);
  const del = askFirst(STRINGS.deleteWord, STRINGS.deleteAsk, async () => {
    try {
      await api("POST", `/admin/contributors/${it.id}/delete`);
      await loadContributors();
      say(STRINGS.contributorDeleted);
    } catch (e) {
      say(e.message, true);
    }
  });
  const actions = cell(del);
  if (it.credits > 0) {
    actions.append(askFirst(STRINGS.removeCredits, STRINGS.removeCreditsAsk, async () => {
      try {
        await api("POST", `/admin/contributors/${it.id}/remove_credits`);
        await loadContributors();
        say(STRINGS.creditsRemoved);
      } catch (e) {
        say(e.message, true);
      }
    }));
  }
  return el("tr", {}, cell(it.email), cell(when(it.created_at)), cell(when(it.last_signin_at)), cell(String(it.claims ?? 0)), cell(String(it.credits ?? 0)), actions);
}

async function loadContributors() {
  let data;
  try {
    data = await api("GET", "/admin/contributors", null, contributorsView.page > 1 ? { page: String(contributorsView.page) } : undefined);
  } catch (e) {
    say(e.message, true);
    return;
  }
  say("");
  const rows = data.rows || [];
  if (rows.length) {
    $("#contributors-rows").replaceChildren(...rows.map(contributorRow));
  } else {
    $("#contributors-rows").replaceChildren(el("tr", {}, el("td", { colSpan: 6, className: "muted", textContent: STRINGS.noContributors })));
  }
  pageControls(contributorsView, $("#contributors-pager"), data.total, data.per_page, loadContributors);
}

// ---- Edits and Submissions tabs (owner) ----

const editsView = { status: "open", page: 1 };
const subsView = { status: "open", page: 1 };

function openInEditor(id) {
  if (typeof hatamoto.openAdmin !== "function" || !id) return null;
  return button(STRINGS.openEditor, () => hatamoto.openAdmin({ screen: "entity.edit", id }));
}

// stageButton starts the run from the click, with nothing awaited before it:
// the payload is the server's string, passed on unchanged.
function stageButton(it, kind, reload) {
  return button(it.status === "sent" ? STRINGS.stageAgain : STRINGS.stage, async () => {
    let r;
    try {
      r = await hatamoto.runInputs("stage_suggestion", { payload: it.payload });
    } catch {
      say(STRINGS.runFailed, true);
      return;
    }
    if (r === "cancelled" || (r && r.error === "cancelled")) return;
    if (!r || !r.ok) {
      say((r && r.error) || STRINGS.runFailed, true);
      return;
    }
    try {
      // a suggestion is staged only if it is still the version the run was started with
      await api("POST", `/admin/${kind}/${it.id}/stage`, null, kind === "suggestions" ? { v: it.created_at } : undefined);
      await reload();
      say(STRINGS.staged);
    } catch (e) {
      say(e.message, true);
    }
  });
}

// declineBox is the "Mark declined" button: it opens a required note, and the
// decline is sent only with one.
function declineBox(it, kind, reload) {
  const box = el("span", {});
  const open = button(STRINGS.decline, () => {
    const note = el("textarea", { maxLength: 1000, required: true, placeholder: STRINGS.declineAsk });
    box.replaceChildren(note, button(STRINGS.decline, async () => {
      const text = note.value.trim();
      if (!text) {
        say(STRINGS.noteMissing, true);
        return;
      }
      try {
        await api("POST", `/admin/${kind}/${it.id}/decline`, { note: text });
        await reload();
        say(STRINGS.declined);
      } catch (e) {
        const msg = e.message;
        await reload();
        say(msg, true);
      }
    }), button(STRINGS.cancel, () => box.replaceChildren(open)));
  });
  box.append(open);
  return box;
}

function diffCell(diff) {
  const td = el("td", { className: "diff" });
  for (const d of diff || []) {
    td.append(
      el("div", { className: "diff-old", textContent: `- ${d.label || d.field}: ${d.current}` }),
      el("div", { className: "diff-new", textContent: `+ ${d.label || d.field}: ${d.suggested}` }));
  }
  return td;
}

function sentCell(it) {
  const when = it.decided_at || it.sent_at || it.created_at;
  return cell(`${label(it.status)} ${when ? whenLabel(when) : ""}`.trim());
}

function actionsCell(it, kind, canStage, entityID, reload) {
  const td = el("td", {});
  if (it.status === "open" || it.status === "sent") {
    if (canStage && it.payload) td.append(stageButton(it, kind, reload));
    else if (it.too_big) td.append(el("span", { className: "muted", textContent: STRINGS.tooBig + " " }));
    const editor = openInEditor(entityID);
    if (editor) td.append(editor);
    td.append(declineBox(it, kind, reload));
  }
  return td;
}

function simpleSwitch(view, counts, reload) {
  return [["open", STRINGS.openWord], ["done", STRINGS.doneWord]].map(([k, word]) => button(`${word} ${counts[k] || 0}`, () => {
    view.status = k;
    view.page = 1;
    return reload();
  }, { className: view.status === k ? "active" : "" }));
}

function morePager(view, box, more, reload) {
  const go = (p) => { view.page = p; return reload(); };
  box.replaceChildren(
    button(STRINGS.previous, () => go(view.page - 1), { disabled: view.page <= 1 }),
    el("span", { className: "muted", textContent: STRINGS.page(view.page, more ? view.page + 1 : view.page) }),
    button(STRINGS.next, () => go(view.page + 1), { disabled: !more }));
}

async function fetchList(path, view) {
  const query = { status: view.status };
  if (view.page > 1) query.page = String(view.page);
  try {
    const data = await api("GET", path, null, query);
    say("");
    return data;
  } catch (e) {
    say(e.message, true);
    return null;
  }
}

function emptyRow(text) {
  return el("tr", {}, el("td", { colSpan: 5, className: "muted", textContent: text }));
}

function editRow(it, editsOn) {
  return el("tr", {}, cell(it.entry || it.entity_id), diffCell(it.diff), cell(it.email), sentCell(it),
    actionsCell(it, "suggestions", editsOn, it.entity_id, loadEdits));
}

async function loadEdits() {
  const data = await fetchList("/admin/suggestions", editsView);
  if (!data) return;
  const off = data.edits_on === false;
  $("#edits-off").textContent = off ? STRINGS.editsOff : "";
  $("#edits-off").hidden = !off;
  $("#edits-switch").replaceChildren(...simpleSwitch(editsView, data.counts || {}, loadEdits));
  const rows = data.rows || [];
  $("#edits-rows").replaceChildren(...(rows.length ? rows.map((it) => editRow(it, !off)) : [emptyRow(STRINGS.noEdits)]));
  morePager(editsView, $("#edits-pager"), data.more, loadEdits);
}

function dupCell(dup) {
  const td = el("td", {});
  if (!dup) return td;
  if (dup.submission) {
    td.append(el("span", { textContent: STRINGS.sameSub(dup.submission) }));
    return td;
  }
  td.append(el("span", { textContent: STRINGS.sameEntry(dup.name || dup.entity) + " " }));
  const editor = dup.edit ? openInEditor(dup.entity) : null;
  if (editor) td.append(editor);
  return td;
}

function subRow(it) {
  const details = el("td", { className: "diff" });
  for (const a of it.attrs || []) details.append(el("div", { textContent: `${a.label}: ${a.value}` }));
  return el("tr", {}, cell(it.name), details, dupCell(it.duplicate), cell(it.email),
    actionsCell(it, "submissions", true, "", loadSubmissions));
}

async function loadSubmissions() {
  const data = await fetchList("/admin/submissions", subsView);
  if (!data) return;
  $("#subs-switch").replaceChildren(...simpleSwitch(subsView, data.counts || {}, loadSubmissions));
  const rows = data.rows || [];
  $("#subs-rows").replaceChildren(...(rows.length ? rows.map(subRow) : [emptyRow(STRINGS.noSubs)]));
  morePager(subsView, $("#subs-pager"), data.more, loadSubmissions);
}

// ---- Waiting for you tab (owner): posts held for review ----

const waitingView = { page: 1 };

// postStageButton starts the run from the click, with nothing awaited before
// it: the payload parts are the server's strings, passed on unchanged.
function postStageButton(it) {
  const inputs = {};
  it.payload.forEach((part, i) => { inputs[i === 0 ? "payload" : `payload_${i + 1}`] = part; });
  return button(it.state === "staged" ? STRINGS.stageAgain : STRINGS.stage, async () => {
    let r;
    try {
      r = await hatamoto.runInputs("stage_suggestion", inputs);
    } catch {
      say(STRINGS.runFailed, true);
      return;
    }
    if (r === "cancelled" || (r && r.error === "cancelled")) return;
    if (!r || !r.ok) {
      say((r && r.error) || STRINGS.runFailed, true);
      return;
    }
    await postAction(it, "post_stage", STRINGS.staged);
  });
}

async function postAction(it, action, done) {
  try {
    await api("POST", `/admin/submissions/${it.id}/${action}`);
    await loadWaiting();
    say(done);
  } catch (e) {
    const msg = e.message;
    await loadWaiting();
    say(msg, true);
  }
}

function waitingRow(it) {
  const entry = el("td", { className: "diff" }, el("div", { textContent: it.name }));
  for (const a of it.attrs || []) entry.append(el("div", { textContent: `${a.label}: ${a.value}` }));
  const actions = el("td", {});
  if (it.can_queue) actions.append(button(STRINGS.approve, () => postAction(it, "post_approve", STRINGS.approved)));
  if (it.payload) actions.append(postStageButton(it));
  if (it.too_big) actions.append(el("span", { className: "muted", textContent: STRINGS.tooBigPost + " " }));
  if (it.state === "staged") actions.append(el("span", { className: "muted", textContent: STRINGS.reviewInChanges + " " }));
  actions.append(button(STRINGS.reject, () => postAction(it, "post_reject", STRINGS.rejected)));
  return el("tr", {}, entry, cell(it.contributor), cell(STRINGS.waitingWhy[it.reason] || label(it.reason)), actions);
}

async function loadWaiting() {
  let data;
  try {
    data = await api("GET", "/admin/submissions", null, waitingView.page > 1 ? { view: "posts", page: String(waitingView.page) } : { view: "posts" });
  } catch (e) {
    say(e.message, true);
    return;
  }
  $("#tab-waiting").textContent = STRINGS.waitingTab(data.count);
  const rows = data.rows || [];
  $("#waiting-rows").replaceChildren(...(rows.length ? rows.map(waitingRow) : [emptyRow(STRINGS.noWaiting)]));
  morePager(waitingView, $("#waiting-pager"), data.more, loadWaiting);
}

// ---- Reviews and Reports tabs (owner) ----

const reviewsView = { page: 1 };
const reportsView = { status: "open", page: 1 };

function starsLine(n) {
  const full = Math.max(0, Math.min(5, Number(n) || 0));
  return "\u2605".repeat(full) + "\u2606".repeat(5 - full);
}

// reasonsAction is a button that, once pressed, shows a reasons input and
// sends the reasons only when they are 10 to 2000 characters.
function reasonsAction(text, onSend) {
  const box = el("span", {});
  const open = button(text, () => {
    const input = el("input", { type: "text", className: "reasons", maxLength: 2000, placeholder: STRINGS.reasonsHint });
    box.replaceChildren(input, button(text, () => {
      const reasons = input.value.trim();
      if (reasons.length < 10 || reasons.length > 2000) return say(STRINGS.reasonsShort, true);
      return onSend(reasons);
    }), button(STRINGS.cancel, () => box.replaceChildren(open)));
  });
  box.append(open);
  return box;
}

async function reviewAction(it, action, body, done) {
  try {
    await api("POST", `/admin/reviews/${it.id}/${action}`, body);
    await loadReviews();
    say(done);
  } catch (e) {
    say(e.message, true);
  }
}

function reviewItem(it) {
  const head = `${starsLine(it.stars)} ${it.name || STRINGS.dash} on ${it.entry || it.entity_id} \u00b7 ${it.month || STRINGS.dash}`;
  const quote = el("p", { className: "quote" });
  quote.textContent = it.body || "";
  const next = el("p", {}, button(STRINGS.publish, () => reviewAction(it, "publish", null, STRINGS.reviewPublished)),
    reasonsAction(STRINGS.removeReview, (reasons) => reviewAction(it, "remove", { reasons }, STRINGS.reviewRemoved)));
  return el("div", { className: "item" }, el("p", { textContent: head }), quote, next);
}

async function loadReviews() {
  let data;
  try {
    data = await api("GET", "/admin/reviews", null, reviewsView.page > 1 ? { page: String(reviewsView.page) } : undefined);
  } catch (e) {
    say(e.message, true);
    return;
  }
  say("");
  const rows = data.rows || [];
  if (rows.length) {
    $("#reviews-rows").replaceChildren(...rows.map(reviewItem));
  } else {
    $("#reviews-rows").replaceChildren(el("p", { className: "muted", textContent: STRINGS.noReviews }));
  }
  pageControls(reviewsView, $("#reviews-pager"), data.total, data.per_page, loadReviews);
}

async function reportAction(it, action, body) {
  try {
    await api("POST", `/admin/reports/${it.id}/${action}`, body);
    await loadReports();
    say(STRINGS.reportDecided[action]);
  } catch (e) {
    say(e.message, true);
  }
}

function reportItem(it) {
  const by = it.from_manager ? STRINGS.byBusiness : STRINGS.byVisitor;
  const said = it.details || STRINGS.reasonWords[it.reason] || label(it.reason);
  const head = `${starsLine(it.stars)} ${it.name || STRINGS.dash} on ${it.entry || STRINGS.dash} \u00b7 ${by}: "${said}"`;
  const quote = el("p", { className: "quote" });
  quote.textContent = `${it.target === "reply" ? STRINGS.replyWord : STRINGS.reviewWord}: ${it.text || ""}`;
  const item = el("div", { className: "item" }, el("p", { textContent: head }), quote);
  if (it.status === "open" || it.status === "asked") {
    const next = el("p", {}, reasonsAction(STRINGS.keepBoth, (reasons) => reportAction(it, "keep", { reasons })));
    if (it.status === "open") next.append(button(STRINGS.askProof, () => reportAction(it, "ask-proof")));
    next.append(reasonsAction(STRINGS.removeBoth, (reasons) => reportAction(it, "remove", { reasons })));
    if (it.status === "asked") next.append(el("span", { className: "muted", textContent: ` ${STRINGS.askedWord}` }));
    item.append(next);
  } else {
    item.append(el("p", { className: "muted", textContent: `${label(it.status)}: ${it.reasons || STRINGS.dash}` }));
  }
  return item;
}

function reportsSwitch(counts) {
  return ["open", "decided"].map((k) => button(`${STRINGS.reportSwitch[k]} ${counts[k] || 0}`, () => {
    reportsView.status = k;
    reportsView.page = 1;
    return loadReports();
  }, { className: reportsView.status === k ? "active" : "" }));
}

async function loadReports() {
  let data;
  try {
    const query = { status: reportsView.status };
    if (reportsView.page > 1) query.page = String(reportsView.page);
    data = await api("GET", "/admin/reports", null, query);
  } catch (e) {
    say(e.message, true);
    return;
  }
  say("");
  $("#reports-switch").replaceChildren(...reportsSwitch(data.counts || {}));
  const rows = data.rows || [];
  if (rows.length) {
    $("#reports-rows").replaceChildren(...rows.map(reportItem));
  } else {
    $("#reports-rows").replaceChildren(el("p", { className: "muted", textContent: STRINGS.noReports }));
  }
  pageControls(reportsView, $("#reports-pager"), data.total, data.per_page, loadReports);
}

// ---- Map tab ----

let mapLoaded = false;

async function queueGeocode(id) {
  try {
    const ans = await api("POST", `/admin/geocode/${id}`);
    say(STRINGS.queuedN(ans.queued));
    await loadMap();
  } catch (e) {
    say(e.message, true);
  }
}

async function loadMap() {
  let data;
  try {
    data = await api("GET", "/admin/geocode");
  } catch (e) {
    say(e.message, true);
    return;
  }
  mapLoaded = true;
  $("#map-geocoder").textContent = STRINGS.geocoderLine(data.geocoder, data.key_set, data.ua_host);
  $("#map-counts").textContent = STRINGS.mapCounts(data.queued, data.waiting, data.missed, data.office);
  const rows = data.rows || [];
  if (rows.length === 0) {
    $("#map-rows").replaceChildren(el("tr", {}, el("td", { colSpan: 5, className: "muted", textContent: STRINGS.mapEmpty })));
    return;
  }
  $("#map-rows").replaceChildren(...rows.map((r) => el("tr", {},
    cell(r.name || r.entity_id),
    cell(STRINGS.states[r.state] || r.state),
    cell(String(r.attempts)),
    cell(r.next_at ? whenLabel(r.next_at) : STRINGS.dash),
    cell(button(STRINGS.retry, () => queueGeocode(r.entity_id))),
  )));
}

$("#map-queue-all").addEventListener("click", () => queueGeocode("all"));

// ---- Featured spots and Plans tabs (owner) ----

const featuredView = { status: "active", page: 1 };

const shortDay = (iso) => `${new Date(iso).getDate()} ${MONTHS[new Date(iso).getMonth()]}`;

function scopeWord(id) { return id === "site" ? STRINGS.siteScope : id; }

// placementStatus is the status cell text of a placement row.
function placementStatus(it, nowDate) {
  if (it.paid_not_placed) return STRINGS.paidNotPlaced;
  if (it.status === "held") return STRINGS.freesAt(clock(new Date(it.hold_until)));
  if (it.status === "active" && it.ends_at) return STRINGS.endsIn(Math.max(0, Math.ceil((new Date(it.ends_at) - nowDate) / 86400000)));
  return label(it.status);
}

function placementDates(it, nowDate) {
  if (it.status === "held") return STRINGS.heldFor(Math.max(0, Math.round((new Date(it.hold_until) - nowDate) / 60000)));
  if (it.starts_at && it.ends_at) return STRINGS.datesRange(shortDay(it.starts_at), shortDay(it.ends_at));
  return STRINGS.dash;
}

async function placementAction(it, action) {
  try {
    await api("POST", `/admin/placements/${it.id}/${action}`);
    await loadFeatured();
    say(STRINGS.placementDone[action]);
  } catch (e) {
    say(e.message, true);
  }
}

// featuredRow is one placement: place, spot, dates, paid, status and the
// buttons the row allows. A refund or a cancel asks first.
function featuredRow(it, nowDate = new Date()) {
  const next = el("td", {});
  if (it.refundable) next.append(askFirst(STRINGS.refund, STRINGS.refundAsk, () => placementAction(it, "refund")));
  if (it.status === "held" || it.status === "active") {
    next.append(askFirst(STRINGS.cancelPlacement, STRINGS.cancelAsk, () => placementAction(it, "cancel")));
  }
  const paid = it.comp ? STRINGS.compWord : it.amount_minor > 0 ? money(it.amount_minor, it.currency) : STRINGS.dash;
  return el("tr", {},
    cell(it.entry || it.entity_id), cell(`${scopeWord(it.scope_id)} ${it.slot}/${it.spots}`),
    cell(placementDates(it, nowDate)), cell(paid), cell(placementStatus(it, nowDate)), next);
}

function revenueText(revenue, nowDate = new Date()) {
  if (!revenue.length) return "";
  const amounts = revenue.map((r) => money(r.amount_minor, r.currency)).join(", ");
  const n = revenue.reduce((sum, r) => sum + r.count, 0);
  return STRINGS.revenueLine(new Date(nowDate).toLocaleString("en", { month: "long" }), amounts, n);
}

function featuredSwitch() {
  return Object.keys(STRINGS.placementFilters).map((k) => button(STRINGS.placementFilters[k], () => {
    featuredView.status = k;
    featuredView.page = 1;
    return loadFeatured();
  }, { className: featuredView.status === k ? "active" : "" }));
}

// compForm gives an entry a free spot of a plan.
function compForm(plans) {
  const plan = el("select", { name: "plan" }, ...plans.map((p) => el("option", { value: String(p.id), textContent: p.title })));
  const scope = el("input", { type: "text", name: "scope", maxLength: 64, placeholder: STRINGS.planCols.ids.split(" (")[0] });
  const entry = el("input", { type: "text", name: "entry", maxLength: 64, placeholder: "Entry id" });
  const add = button(STRINGS.compAdd, async () => {
    const body = { plan_id: Number(plan.value), scope_id: scope.value.trim(), entity_id: entry.value.trim() };
    if (!body.plan_id || !body.scope_id || !body.entity_id) {
      say(STRINGS.needComp, true);
      return;
    }
    try {
      await api("POST", "/admin/placements", body);
      await loadFeatured();
      say(STRINGS.compDone);
    } catch (e) {
      say(e.message, true);
    }
  });
  return el("div", { className: "row" }, el("strong", { textContent: STRINGS.compTitle }), plan, scope, entry, add);
}

async function loadFeatured() {
  let data;
  let plans = [];
  try {
    const query = { status: featuredView.status };
    if (featuredView.page > 1) query.page = String(featuredView.page);
    data = await api("GET", "/admin/placements", null, query);
    plans = ((await api("GET", "/admin/plans")).plans || []).filter((p) => p.active);
  } catch (e) {
    say(e.message, true);
    return;
  }
  say("");
  const c = data.counts || {};
  $("#featured-notes").replaceChildren(
    ...[data.test_mode ? STRINGS.testMode : "", data.stripe_ready ? "" : STRINGS.stripeOff].filter(Boolean).map((t) => el("p", { className: "muted", textContent: t })));
  $("#featured-summary").textContent = STRINGS.placementCounts(c.active || 0, c.ending || 0, c.held || 0);
  $("#featured-revenue").textContent = revenueText(data.revenue || []);
  $("#featured-switch").replaceChildren(...featuredSwitch(),
    button(STRINGS.exportCsv, () => {
      $("#featured-csv").replaceChildren(copyField(`${BASE}/admin/placements.csv`), el("span", { className: "muted", textContent: STRINGS.csvHint }));
      $("#featured-csv").hidden = false;
    }));
  $("#featured-comp").replaceChildren(compForm(plans));
  const rows = data.rows || [];
  if (rows.length) {
    $("#featured-rows").replaceChildren(...rows.map((r) => featuredRow(r)));
  } else {
    $("#featured-rows").replaceChildren(el("tr", {}, el("td", { colSpan: 6, className: "muted", textContent: STRINGS.noPlacements })));
  }
  pageControls(featuredView, $("#featured-pager"), data.total, data.per_page, loadFeatured);
}

// priceToMinor turns "29.00" into 2900; null when it is not a price.
function priceToMinor(text) {
  const t = String(text).trim();
  if (!/^\d{1,8}(\.\d{1,2})?$/.test(t)) return null;
  const minor = Math.round(parseFloat(t) * 100);
  return minor >= 1 ? minor : null;
}

// planForm is the add or edit form of one plan; onSaved runs after a save.
function planForm(plan, defaults, onSaved) {
  const p = plan || { id: 0, title: "", scope_kind: "category", scope_ids: [], days: 30, price_minor: 0, currency: defaults.currency, spots: 3, active: true };
  const title = el("input", { type: "text", name: "title", maxLength: 80, value: p.title });
  const kind = el("select", { name: "kind" }, ...Object.keys(STRINGS.scopeKinds).map((k) => el("option", { value: k, textContent: STRINGS.scopeKinds[k] })));
  kind.value = p.scope_kind;
  const ids = el("input", { type: "text", name: "ids", value: (p.scope_ids || []).join(", ") });
  const days = el("input", { type: "number", name: "days", min: 1, max: 366, value: String(p.days) });
  const price = el("input", { type: "text", name: "price", value: p.price_minor ? (p.price_minor / 100).toFixed(2) : "" });
  const currency = el("input", { type: "text", name: "currency", maxLength: 3, value: p.currency });
  const spots = el("input", { type: "number", name: "spots", min: 1, max: 20, value: String(p.spots) });
  const active = el("input", { type: "checkbox", name: "active", checked: p.active });
  const save = button(plan ? STRINGS.save : STRINGS.planAdd, async () => {
    const minor = priceToMinor(price.value);
    if (!title.value.trim() || minor === null) {
      say(STRINGS.needPlan, true);
      return;
    }
    const scopeIds = kind.value === "site" ? [] : ids.value.split(",").map((x) => x.trim()).filter(Boolean);
    const body = { plan: { id: p.id, title: title.value.trim(), scope_kind: kind.value, scope_ids: scopeIds, days: Number(days.value), price_minor: minor, currency: currency.value.trim().toUpperCase(), spots: Number(spots.value), active: active.checked } };
    try {
      await api("POST", "/admin/plans", body);
      say(STRINGS.planSaved);
      await onSaved();
    } catch (e) {
      say(e.message, true);
    }
  });
  const field = (word, input) => el("label", {}, `${word} `, input);
  const root = el("div", { className: "row" },
    field(STRINGS.planCols.title, title), field(STRINGS.planCols.kind, kind), field(STRINGS.planCols.ids, ids),
    field(STRINGS.planCols.days, days), field(STRINGS.planCols.price, price), field(STRINGS.planCols.currency, currency),
    field(STRINGS.planCols.spots, spots), field(STRINGS.planCols.active, active), save);
  root.fields = { title, kind, ids, days, price, currency, spots, active, save };
  return root;
}

async function deletePlan(p) {
  try {
    await api("POST", "/admin/plans", { delete: p.id });
    await loadPlans();
    say(STRINGS.planDeleted);
  } catch (e) {
    say(e.message, true);
  }
}

function planRow(p) {
  const edit = el("td", {});
  edit.append(button(STRINGS.edit, () => edit.replaceChildren(planForm(p, { currency: p.currency }, loadPlans))), askFirst(STRINGS.planDelete, STRINGS.planDeleteAsk, () => deletePlan(p)));
  const where = STRINGS.scopeKinds[p.scope_kind] + (p.scope_ids && p.scope_ids.length ? `: ${p.scope_ids.join(", ")}` : "");
  return el("tr", {}, cell(p.title), cell(where), cell(String(p.days)), cell(money(p.price_minor, p.currency)),
    cell(`${p.live}/${p.spots}`), cell(p.active ? STRINGS.dash : label("off")), edit);
}

async function loadPlans() {
  let data;
  try {
    data = await api("GET", "/admin/plans");
  } catch (e) {
    say(e.message, true);
    return;
  }
  say("");
  const plans = data.plans || [];
  if (plans.length) {
    $("#plans-rows").replaceChildren(...plans.map(planRow));
  } else {
    $("#plans-rows").replaceChildren(el("tr", {}, el("td", { colSpan: 7, className: "muted", textContent: STRINGS.noPlans })));
  }
  $("#plans-form").replaceChildren(planForm(null, { currency: "" }, loadPlans));
}

// ---- Credits and sales tab (owner) ----

const salesView = { page: 1 };
const CREDITS_KIND = { kind: "credits" };

// creditPlanForm is the add or edit form of one credit plan; onSaved runs after a save.
function creditPlanForm(plan, defaults, onSaved) {
  const p = plan || { id: 0, title: "", price_minor: 0, currency: defaults.currency, credits: 1, days: 30, featured_days: 0, sort: 0, active: true };
  const cols = STRINGS.creditPlanCols;
  const title = el("input", { type: "text", name: "title", maxLength: 80, value: p.title });
  const credits = el("input", { type: "number", name: "credits", min: 0, max: 100, value: String(p.credits) });
  const days = el("input", { type: "number", name: "days", min: 1, max: 365, value: String(p.days) });
  const featured = el("input", { type: "number", name: "featured_days", min: 0, max: 366, value: String(p.featured_days) });
  const price = el("input", { type: "text", name: "price", value: p.price_minor ? (p.price_minor / 100).toFixed(2) : "" });
  const currency = el("input", { type: "text", name: "currency", maxLength: 3, value: p.currency });
  const sort = el("input", { type: "number", name: "sort", min: 0, max: 999, value: String(p.sort) });
  const active = el("input", { type: "checkbox", name: "active", checked: p.active });
  const save = button(plan ? STRINGS.save : STRINGS.planAdd, async () => {
    const minor = priceToMinor(price.value);
    if (!title.value.trim() || minor === null) {
      say(STRINGS.needPlan, true);
      return;
    }
    const body = { plan: { id: p.id, title: title.value.trim(), price_minor: minor, currency: currency.value.trim().toUpperCase(), credits: Number(credits.value), days: Number(days.value), featured_days: Number(featured.value), sort: Number(sort.value), active: active.checked } };
    try {
      await api("POST", "/admin/plans", body, CREDITS_KIND);
      say(STRINGS.planSaved);
      await onSaved();
    } catch (e) {
      say(e.message, true);
    }
  });
  const field = (word, input) => el("label", {}, `${word} `, input);
  const root = el("div", { className: "row" },
    field(cols.title, title), field(cols.credits, credits), field(cols.days, days), field(cols.featured, featured),
    field(cols.price, price), field(cols.currency, currency), field(cols.sort, sort), field(cols.active, active), save);
  root.fields = { title, credits, days, featured, price, currency, sort, active, save };
  return root;
}

async function deleteCreditPlan(p) {
  try {
    await api("POST", "/admin/plans", { delete: p.id }, CREDITS_KIND);
    await loadSales();
    say(STRINGS.planDeleted);
  } catch (e) {
    say(e.message, true);
  }
}

function creditPlanRow(p) {
  const edit = el("td", {});
  edit.append(button(STRINGS.edit, () => edit.replaceChildren(creditPlanForm(p, { currency: p.currency }, loadSales))), askFirst(STRINGS.planDelete, STRINGS.planDeleteAsk, () => deleteCreditPlan(p)));
  return el("tr", {}, cell(p.title), cell(money(p.price_minor, p.currency)), cell(String(p.credits)), cell(String(p.days)),
    cell(String(p.featured_days)), cell(String(p.sold ?? 0)), cell(p.active ? STRINGS.dash : label("off")), edit);
}

function saleRow(it) {
  const paid = it.paid_minor === null || it.paid_minor === undefined ? STRINGS.dash : money(it.paid_minor, it.currency);
  const when = it.paid_at || it.created_at;
  return el("tr", {}, cell(when ? whenLabel(when) : STRINGS.dash), cell(it.plan), cell(paid), cell(STRINGS.saleStatus[it.status] || label(it.status)),
    cell(STRINGS.creditsUsed(it.used || 0, it.credits || 0)));
}

async function loadSales() {
  let plans;
  let sales;
  try {
    plans = await api("GET", "/admin/plans", null, CREDITS_KIND);
    sales = await api("GET", "/admin/placements", null, salesView.page > 1 ? { ...CREDITS_KIND, page: String(salesView.page) } : CREDITS_KIND);
  } catch (e) {
    say(e.message, true);
    return;
  }
  say("");
  $("#sales-notes").replaceChildren(
    ...[plans.test_mode ? STRINGS.testMode : "", plans.stripe_ready ? "" : STRINGS.stripeOff].filter(Boolean).map((t) => el("p", { className: "muted", textContent: t })));
  const revenue = plans.revenue || [];
  const amounts = revenue.map((r) => money(r.amount_minor, r.currency)).join(", ");
  const n = revenue.reduce((sum, r) => sum + r.count, 0);
  $("#sales-summary").textContent = STRINGS.creditSummary(new Date().toLocaleString("en", { month: "long" }), amounts, n, plans.live || 0, plans.featured || 0);
  const list = plans.plans || [];
  if (list.length) {
    $("#cplans-rows").replaceChildren(...list.map(creditPlanRow));
  } else {
    $("#cplans-rows").replaceChildren(el("tr", {}, el("td", { colSpan: 8, className: "muted", textContent: STRINGS.noCreditPlans })));
  }
  $("#cplans-form").replaceChildren(creditPlanForm(null, { currency: "" }, loadSales));
  $("#sales-csv").replaceChildren(copyField(`${BASE}/admin/placements.csv?kind=credits`), el("span", { className: "muted", textContent: STRINGS.csvHint }));
  const rows = sales.rows || [];
  if (rows.length) {
    $("#sales-rows").replaceChildren(...rows.map(saleRow));
  } else {
    $("#sales-rows").replaceChildren(el("tr", {}, el("td", { colSpan: 5, className: "muted", textContent: STRINGS.noSales })));
  }
  pageControls(salesView, $("#sales-pager"), sales.total, sales.per_page, loadSales);
}

// ---- Tabs ----

function showTab(name) {
  for (const t of ["inventory", "enquiries", "map", "alerts", "claims", "contributors", "edits", "submissions", "waiting", "reviews", "reports", "sales", "featured", "plans"]) {
    $(`#panel-${t}`).hidden = t !== name;
    $(`#tab-${t}`).classList.toggle("active", t === name);
  }
  say("");
  if (name === "enquiries" && !enquiriesLoaded) return loadEnquiries();
  if (name === "map" && !mapLoaded) return loadMap();
  if (name === "alerts") return loadAlerts();
  if (name === "claims") return loadClaims();
  if (name === "contributors") return loadContributors();
  if (name === "edits") return loadEdits();
  if (name === "submissions") return loadSubmissions();
  if (name === "waiting") return loadWaiting();
  if (name === "reviews") return loadReviews();
  if (name === "reports") return loadReports();
  if (name === "sales") return loadSales();
  if (name === "featured") return loadFeatured();
  if (name === "plans") return loadPlans();
}

$("#tab-inventory").addEventListener("click", () => showTab("inventory"));
$("#tab-enquiries").addEventListener("click", () => showTab("enquiries"));
$("#tab-map").addEventListener("click", () => showTab("map"));
$("#tab-alerts").addEventListener("click", () => showTab("alerts"));
$("#tab-claims").addEventListener("click", () => showTab("claims"));
$("#tab-contributors").addEventListener("click", () => showTab("contributors"));
$("#tab-edits").addEventListener("click", () => showTab("edits"));
$("#tab-submissions").addEventListener("click", () => showTab("submissions"));
$("#tab-waiting").addEventListener("click", () => showTab("waiting"));
$("#tab-reviews").addEventListener("click", () => showTab("reviews"));
$("#tab-reports").addEventListener("click", () => showTab("reports"));
$("#tab-sales").addEventListener("click", () => showTab("sales"));
$("#tab-featured").addEventListener("click", () => showTab("featured"));
$("#tab-plans").addEventListener("click", () => showTab("plans"));

const started = hatamoto.ready.then(load);

if (typeof module !== "undefined") {
  module.exports = { started, label, money, priceCell, csvPath, STRINGS, state, kindLabel, humanKind, received, whenLabel, STATUS_LABELS, hasRealty, enq, loadEnquiries, loadAlerts, loadClaims, loadContributors, claimRow, claimsSwitch, claimsView, loadEdits, loadSubmissions, loadWaiting, loadFeatured, loadPlans, loadSales, contributorRow, loadReviews, loadReports, reviewItem, reportItem, featuredRow, planForm, priceToMinor };
}
