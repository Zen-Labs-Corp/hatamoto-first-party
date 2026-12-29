// Members admin page: the Members tab (search, labels, add, comp, CSV address);
// the Emails, Tiers, Renewals, Import and Dashboard tabs are in emails.js, tiers.js, renewals.js, import.js and dashboard.js, the Podcast tab in podcast.js. It runs in a sandboxed iframe and reaches the
// plugin only through the hatamoto bridge. Text is set with textContent or
// value, never as markup. The frame cannot download, so the CSV address is
// shown in a field that selects on click.
const $ = (sel) => document.querySelector(sel);

const BASE = "/api/v1/p/members";
const SEARCH_DEBOUNCE_MS = 300;
const MONTHS = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];
const DAY_MS = 24 * 60 * 60 * 1000;
const CONFIRM_MS = 4000;
const ARM_GUARD_MS = 400;

const STRINGS = {
  grantDb: "The plugin needs the database permission.",
  unavailable: "Members are unavailable right now.",
  search: "Search by email or name", allLabels: "All labels", allPlans: "All plans", plans: "Plan", labelFilter: "Label", csvLabel: "CSV address",
  member: "Member", plan: "Plan", since: "Since", source: "Source", emails: "Emails",
  noMembers: "No members match.", more: "Load more",
  exportCsv: "Export CSV", csvHint: "The frame cannot download. Select the address, copy it and open it in a new tab.",
  addMember: "Add member", email: "Email", name: "Name", note: "Note", labels: "Labels (comma separated)", add: "Add", cancel: "Cancel",
  added: "Member added.", exists: "That address is already a member.",
  comp: "Give a comp", compUntil: "Comp ends on", compTier: "Tier", compNoTier: "No tier (paid access only)", compNoEnd: "No end date", save: "Save", clear: "Clear", compSaved: "Comp saved.", compCleared: "Comp cleared.",
  del: "Delete", delArmed: "Click again to delete",
  delHint: "Deletes the member and all their data. This cannot be undone.", deleted: "Member deleted.",
};

const TABS = ["members", "people", "directory", "deliveries", "emails", "podcast", "tiers", "renewals", "courses", "import", "dashboard"]; // tiers, renewals, import and dashboard are owner only; courses shows while courses are on

const state = { me: null, tiers: [], tab: "", q: "", label: "", rows: [], labels: [], next: null, labelSelect: null };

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

async function run(fn) {
  try { return await fn(); } catch (e) { say(e.message, true); return undefined; }
}

// ---- Pure helpers (also run by node)

function emailsLabel(on, total) { return `${on} of ${total}`; }

function parseLabels(str) {
  const out = [];
  for (const part of String(str || "").split(",")) {
    const name = part.trim();
    if (name && !out.includes(name)) out.push(name);
  }
  return out;
}

// sinceLabel says how long ago iso was: today, yesterday, N days ago, else the date.
function sinceLabel(iso, nowIso) {
  const then = Date.parse(iso);
  const now = Date.parse(nowIso || new Date().toISOString());
  if (Number.isNaN(then) || Number.isNaN(now)) return "";
  const days = Math.floor((now - then) / DAY_MS);
  if (days < 1) return "today";
  if (days === 1) return "yesterday";
  if (days < 30) return `${days} days ago`;
  return new Date(then).toISOString().slice(0, 10);
}

// planLabel is the plan column of the Members tab: the subscription ("Pro,
// yearly"), else an active comp ("Comp, ends Apr 2" or "Comp" with no end),
// else "Free". It never shows an amount.
function planLabel(row, nowIso) {
  row = row || {};
  const now = Date.parse(nowIso || new Date().toISOString());
  const end = row.comp_until ? Date.parse(row.comp_until) : NaN;
  const periodEnd = row.current_period_end ? Date.parse(row.current_period_end) : NaN;
  const status = row.plan_status || "";
  const holds = status === "trialing" || status === "active" || (status === "canceled" && periodEnd > now);
  if (holds && (row.tier_name || row.tier_slug)) {
    const interval = { month: "monthly", quarter: "every 3 months", year: "yearly" }[row.plan_interval];
    return `${row.tier_name || row.tier_slug}${interval ? `, ${interval}` : ""}`;
  }
  if (status === "past_due" && (row.tier_name || row.tier_slug)) return `${row.tier_name || row.tier_slug}, payment failed`;
  if (!Number.isNaN(end) && end > now) {
    const d = new Date(end);
    return `Comp, ends ${MONTHS[d.getUTCMonth()]} ${d.getUTCDate()}`;
  }
  if (row.comp_tier && !row.comp_until) return "Comp";
  return "Free";
}

// canDelete: only the owner sees Delete (the server refuses everyone else).
function canDelete(me) { return Boolean(me && me.role === "owner"); }

function csvPath() { return `${BASE}/admin/members.csv`; }

// ---- Widgets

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
  }, { className: "danger" });
  return b;
}
function p(text, className = "") { return el("p", { textContent: text, className }); }
function th(text) { return el("th", { textContent: text }); }
function labelled(text, control) { return el("label", {}, `${text} `, control); }

function hiddenLabel(text, control) { return el("label", { htmlFor: control.id, className: "vh", textContent: text }); }

function copyField(value, label = STRINGS.csvLabel) {
  const input = el("input", { type: "text", className: "copy", readOnly: true, value });
  input.addEventListener("click", () => {
    input.select();
    say("Selected. Press Ctrl+C to copy.");
  });
  return el("label", { className: "copy-wrap" }, el("span", { className: "vh", textContent: label }), input);
}

// ---- Members tab

// signInNotice is true when the "sign-in is off" line shows: sign-in is off
// (a server that does not say counts as on) and the tab is one of the member tabs.
function signInNotice(me, tab) {
  return Boolean(me) && me.sign_in === false && ["members", "tiers", "emails"].includes(tab);
}

// siteAddressNotice is true when the server says the site address is not known
// (a server that does not say counts as known). It shows on every tab.
function siteAddressNotice(me) {
  return Boolean(me) && me.site_address === false;
}

function showTab(tab) {
  state.tab = tab;
  $("#site-address-off").hidden = !siteAddressNotice(state.me);
  $("#signin-off").hidden = !signInNotice(state.me, tab);
  for (const t of TABS) {
    $(`#tab-${t}`).classList.toggle("active", t === tab);
    $(`#panel-${t}`).hidden = t !== tab;
  }
  say("");
  if (tab === "tiers") return membersTiers.mount($("#panel-tiers"), api, say);
  if (tab === "renewals") return membersRenewals.mount($("#panel-renewals"), { api, el, say, run, copyField, csvPath: `${csvPath()}?view=renewals` });
  if (tab === "courses") return membersCourses.mount($("#panel-courses"), { api, el, say, run, confirmButton, owner: canDelete(state.me) });
  if (tab === "dashboard") return membersDashboard.mount($("#panel-dashboard"), { api, el, say, run });
  if (tab === "import") return membersImport.mount($("#panel-import"), { api, el, say, run, confirmButton, copyField, tiers: state.tiers });
  if (tab === "deliveries") return membersDeliveries.mount($("#panel-deliveries"), { api, el, say, run, copyField, csvPath: `${csvPath()}?view=deliveries` });
  if (tab === "podcast") return membersPodcast.mount($("#panel-podcast"), { api, el, say, run, copyField });
  if (tab === "people") return membersPeople.mount($("#panel-people"), { api, el, say, run, copyField, csvPath: `${csvPath()}?view=people`, tripPath: `${BASE}/admin/members?view=trip_sheet`, canOpen: Boolean(state.me && state.me.sensitive) });
  if (tab === "directory") return membersDirectory.mount($("#panel-directory"), { api, el, say, run, confirmButton, owner: canDelete(state.me) });
  if (tab === "members") {
    if (!state.labelSelect) $("#panel-members").replaceChildren(toolbar(), el("div", { id: "add-slot" }), el("div", { id: "results" }));
    return loadMembers(false);
  }
  return renderEmails($("#panel-emails"), { api, el, say, run });
}

let searchTimer = 0;

async function loadMembers(append) {
  const query = {};
  if (state.q) query.q = state.q;
  if (state.label) query.label = state.label;
  if (append && state.next) query.after = String(state.next);
  const data = await run(() => api("GET", "/admin/members", null, query));
  if (!data) return;
  state.rows = append ? state.rows.concat(data.members) : data.members;
  state.next = data.next || null;
  for (const r of data.members) for (const l of r.labels || []) if (!state.labels.includes(l)) state.labels.push(l);
  drawMembers();
}

function toolbar() {
  const q = el("input", { type: "search", id: "mb-search", placeholder: STRINGS.search, value: state.q });
  q.addEventListener("input", () => {
    clearTimeout(searchTimer);
    searchTimer = setTimeout(() => { state.q = q.value.trim(); loadMembers(false); }, SEARCH_DEBOUNCE_MS);
  });
  const plan = el("select", { id: "mb-plan" }, el("option", { value: "", textContent: STRINGS.allPlans })); // only "all" for now
  const label = el("select", { id: "mb-label" });
  label.addEventListener("change", () => { state.label = label.value; loadMembers(false); });
  state.labelSelect = label;
  const csv = el("span");
  const exportBtn = button(STRINGS.exportCsv, () => {
    csv.replaceChildren(copyField(csvPath()), el("span", { className: "muted", textContent: STRINGS.csvHint }));
  });
  return el("div", { className: "row" },
    hiddenLabel(STRINGS.search, q), q, hiddenLabel(STRINGS.plans, plan), plan, hiddenLabel(STRINGS.labelFilter, label), label, exportBtn, button(STRINGS.addMember, openAddForm), csv);
}

function drawLabels() {
  const select = state.labelSelect;
  select.replaceChildren(el("option", { value: "", textContent: STRINGS.allLabels }));
  for (const l of state.labels) select.append(el("option", { value: l, textContent: l, selected: l === state.label }));
}

function drawMembers() {
  drawLabels();
  const out = [];
  if (!state.rows.length) {
    out.push(p(STRINGS.noMembers, "muted"));
  } else {
    const head = el("tr", {}, ...[STRINGS.member, STRINGS.plan, STRINGS.since, STRINGS.source, STRINGS.emails, ""].map(th));
    const body = el("tbody");
    for (const r of state.rows) body.append(memberRow(r));
    out.push(el("div", { className: "table-scroll" }, el("table", {}, el("thead", {}, head), body)));
    if (state.next) out.push(button(STRINGS.more, () => loadMembers(true)));
  }
  $("#results").replaceChildren(...out);
}

function memberRow(r) {
  const who = el("td", {}, el("div", { textContent: r.name ? `${r.name} <${r.email}>` : r.email }));
  for (const l of r.labels || []) who.append(el("span", { className: "label-chip", textContent: l }));
  const actions = el("td", { className: "actions" });
  const tr = el("tr", {}, who,
    el("td", { textContent: planLabel(r) }), el("td", { textContent: sinceLabel(r.since) }),
    el("td", { textContent: r.source || "" }), el("td", { textContent: emailsLabel(r.lists_on, r.lists_total) }), actions);
  actions.append(button(STRINGS.comp, () => openComp(actions, r)));
  if (canDelete(state.me)) {
    actions.append(confirmButton(STRINGS.del, STRINGS.delArmed, STRINGS.delHint, async () => {
      const ok = await run(() => api("POST", `/admin/members/${r.id}/delete`, { confirm: true }));
      if (!ok) return;
      say(STRINGS.deleted);
      await loadMembers(false);
    }));
  }
  return tr;
}

function openComp(cell, r) {
  const oneYear = new Date(Date.now() + 365 * DAY_MS).toISOString().slice(0, 10);
  const date = el("input", { type: "date", value: r.comp_until ? r.comp_until.slice(0, 10) : oneYear });
  const tier = el("select", {}, el("option", { value: "", textContent: STRINGS.compNoTier }));
  for (const t of state.tiers) tier.append(el("option", { value: t.slug, textContent: t.name, selected: t.slug === r.comp_tier }));
  const noEnd = el("input", { type: "checkbox", checked: Boolean(r.comp_tier) && !r.comp_until });
  const send = async (body, done) => {
    const ok = await run(() => api("POST", `/admin/members/${r.id}/comp`, body));
    if (!ok) return;
    say(done);
    await loadMembers(false);
  };
  const save = () => {
    if (!tier.value && !date.value) return;
    send({ tier: tier.value, until: noEnd.checked && tier.value ? "" : date.value }, STRINGS.compSaved);
  };
  cell.replaceChildren(labelled(STRINGS.compTier, tier), labelled(STRINGS.compUntil, date), labelled(STRINGS.compNoEnd, noEnd),
    button(STRINGS.save, save),
    button(STRINGS.clear, () => send({ tier: "", until: "" }, STRINGS.compCleared)),
    button(STRINGS.cancel, () => drawMembers()));
}

function openAddForm() {
  const slot = $("#add-slot");
  if (slot.children.length) { slot.replaceChildren(); return; }
  const f = {
    email: el("input", { type: "email", className: "wide" }), name: el("input", { type: "text", className: "wide" }),
    note: el("input", { type: "text", className: "wide" }), labels: el("input", { type: "text", className: "wide" }),
  };
  const submit = async () => {
    const body = { email: f.email.value.trim(), name: f.name.value.trim(), note: f.note.value.trim(), labels: parseLabels(f.labels.value) };
    try {
      await api("POST", "/admin/members", body);
    } catch (e) {
      say(e.status === 409 ? STRINGS.exists : e.message, true);
      return;
    }
    say(STRINGS.added);
    slot.replaceChildren();
    await loadMembers(false);
  };
  const form = el("div", { id: "add-form", className: "panel-box" },
    el("div", { className: "fields" },
      labelled(STRINGS.email, f.email), labelled(STRINGS.name, f.name), labelled(STRINGS.note, f.note), labelled(STRINGS.labels, f.labels)),
    el("div", { className: "row" }, button(STRINGS.add, submit, { className: "primary" }), button(STRINGS.cancel, () => slot.replaceChildren())));
  slot.append(form);
}

// ---- Startup

if (typeof document !== "undefined" && typeof hatamoto !== "undefined") {
  for (const tab of TABS) $(`#tab-${tab}`).addEventListener("click", () => showTab(tab));

  hatamoto.ready.then(async () => {
    try {
      state.me = await api("GET", "/admin/me");
    } catch (e) {
      // A refused call (for example a missing capability) is reported like a 503.
      say(e.status === undefined || e.status === 503 ? STRINGS.grantDb : e.message || STRINGS.unavailable, true);
      for (const tab of TABS) $(`#tab-${tab}`).hidden = true;
      return;
    }
    // The Tiers, Renewals, Import and Dashboard tabs are the owner's: the server answers tabs without it for editors.
    const tabs = state.me.tabs || ["members", "directory", "emails"];
    for (const tab of TABS) $(`#tab-${tab}`).hidden = !tabs.includes(tab);
    // The Courses tab is for owner and editor, but only while courses are on: a 404 means off, with no notice.
    try {
      const c = await api("GET", "/admin/courses");
      $("#tab-courses").hidden = !(c && c.enabled);
    } catch (e) {
      $("#tab-courses").hidden = true;
    }
    if (tabs.includes("tiers")) {
      // The comp form offers the tiers; an editor gets none and gives a tier-less comp.
      const data = await run(() => api("GET", "/admin/tiers"));
      state.tiers = ((data && data.tiers) || []).filter((t) => !t.archived);
    }
    // Open the first tab the server lists that this page has (the owner's list starts with the dashboard).
    await showTab(tabs.find((t) => TABS.includes(t)) || "members");
  });
}

if (typeof module !== "undefined") {
  module.exports = { emailsLabel, sinceLabel, parseLabels, planLabel, csvPath, canDelete, confirmButton, STRINGS, TABS, toolbar, copyField, signInNotice, siteAddressNotice };
}
