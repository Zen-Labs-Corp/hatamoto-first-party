// Donations admin page: two figures, the month by designation, a form for
// offline gifts, a filtered gift list and, for the owner, the address of the
// CSV, plus the recurring gifts. It runs in a sandboxed iframe and reaches the plugin
// only through the hatamoto bridge. Text is set with textContent, never as
// markup. The frame cannot download, so the CSV address is shown as text.
const $ = (sel) => document.querySelector(sel);

const BASE = "/api/v1/p/donations";

const STRINGS = {
  today: "today",
  loadFailed: "Could not load the gifts. Try again.",
  saveFailed: "Could not save the gift. Try again.",
};

const METHODS = { cash: "Cash", cheque: "Cheque", bank: "Bank transfer" };

let nextBefore = null;

async function api(path, query) {
  const res = await hatamoto.route("GET", path, null, query);
  if (res.status >= 400) throw new Error(`HTTP ${res.status}`);
  return JSON.parse(res.body || "{}");
}

function say(text, isError) {
  const n = $("#notice");
  n.textContent = text || "";
  n.className = isError ? "notice error" : "notice";
  n.hidden = !text;
}

// filterQuery is the filter form as a query object without empty values.
function filterQuery() {
  const q = {};
  for (const [key, id] of [["from", "#f-from"], ["to", "#f-to"], ["status", "#f-status"], ["designation", "#f-designation"]]) {
    const v = $(id).value.trim();
    if (v) q[key] = v;
  }
  return q;
}

function rowFor(g) {
  const tr = document.createElement("tr");
  const how = METHODS[g.method] ? ` (${METHODS[g.method]})` : "";
  for (const text of [g.when, g.name, g.amount + how, g.to, g.status]) {
    const td = document.createElement("td");
    td.textContent = text;
    tr.appendChild(td);
  }
  return tr;
}

// loadGifts shows the first page, or appends the next one when more is true.
async function loadGifts(more) {
  const query = filterQuery();
  if (more && nextBefore !== null) query.before = String(nextBefore);
  let data;
  try {
    data = await api("/admin/gifts", query);
  } catch {
    say(STRINGS.loadFailed, true);
    return;
  }
  say("");
  const rows = $("#rows");
  if (!more) rows.replaceChildren();
  for (const g of data.gifts || []) rows.appendChild(rowFor(g));
  nextBefore = data.next_before ?? null;
  $("#more").hidden = nextBefore === null;
  const any = rows.children.length > 0;
  $("#gifts").hidden = !any;
  $("#empty").hidden = any;
}

async function loadSummary() {
  try {
    const s = await api("/admin/summary");
    $("#fig-today").textContent = `${s.today} ${STRINGS.today}`;
    $("#fig-month").textContent = `${s.month} ${s.month_name}`;
    if (s.site_address_missing) say(STRINGS.noSiteAddress, true);
    showByDesignation(s);
    fillDestinations(s.destinations || []);
    if (s.can_export) {
      const origin = typeof location !== "undefined" && location.origin && location.origin !== "null" ? location.origin : "";
      $("#csv-address").textContent = `${origin}${BASE}/admin/gifts.csv`;
      $("#export").hidden = false;
      if (s.giftaid_csv) {
        $("#fig-giftaid").textContent = s.giftaid_claim;
        $("#giftaid-address").textContent = `${origin}${BASE}${s.giftaid_csv}`;
        $("#giftaid").hidden = false;
      }
    }
  } catch {
    say(STRINGS.loadFailed, true);
  }
}

// showByDesignation writes the month's gifts per designation under the figures.
function showByDesignation(s) {
  const list = s.by_designation || [];
  const p = $("#by-designation");
  p.textContent = list.length
    ? `By designation, ${s.month_name}: ` + list.map((d) => `${d.label} ${d.gifts} ${d.gifts === 1 ? "gift" : "gifts"} ${d.total}`).join(" | ")
    : "";
  p.hidden = list.length === 0;
}

// fillDestinations sets the options of the To picker and keeps the choice.
function fillDestinations(list) {
  const sel = $("#o-for");
  const keep = sel.value;
  sel.replaceChildren();
  for (const d of list) {
    const o = document.createElement("option");
    o.value = d.for;
    o.textContent = d.label;
    sel.appendChild(o);
  }
  if (keep) sel.value = keep;
}

function today() {
  const d = new Date();
  const pad = (n) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
}

// saveOffline posts the form as JSON and reloads the figures and the list.
async function saveOffline() {
  if (!$("#offline").reportValidity()) return;
  const email = $("#o-email").value.trim();
  const body = {
    amount: $("#o-amount").value.trim(),
    date: $("#o-date").value,
    for: $("#o-other").value.trim() || $("#o-for").value,
    method: $("#o-method").value,
    email,
    send_receipt: email !== "" && $("#o-receipt").checked,
  };
  const save = $("#o-save");
  save.disabled = true;
  try {
    const res = await hatamoto.route("POST", "/admin/gifts/offline", JSON.stringify(body), null);
    const out = JSON.parse(res.body || "{}");
    if (res.status !== 201) {
      say(out.error || STRINGS.saveFailed, true);
      return;
    }
    const note = out.receipt === "queued" ? " The receipt could not be sent." : out.receipt === "sent" ? " Receipt sent." : "";
    say(`Gift ${out.id} added: ${out.amount} to ${out.to}.${note}`, out.receipt === "queued");
    $("#offline").reset();
    $("#o-date").value = today();
    $("#o-receipt").disabled = true;
    await loadSummary();
    await loadGifts(false);
  } catch {
    say(STRINGS.saveFailed, true);
  } finally {
    save.disabled = false;
  }
}

// loadRecurring shows the figures of running gifts and the list, failed
// payments first.
async function loadRecurring() {
  let data;
  try {
    data = await api("/admin/recurring");
  } catch {
    say(STRINGS.loadFailed, true);
    return;
  }
  $("#rec-figures").textContent =
    `${data.monthly_donors} monthly donors \u00b7 +${data.new_month} new monthly \u00b7 ${data.failed} failed payments`;
  const rows = $("#rec-rows");
  rows.replaceChildren();
  for (const s of data.rows || []) {
    const tr = document.createElement("tr");
    for (const text of [s.donor, `${s.amount} ${s.frequency}`, s.label, s.status, s.since, s.next, s.failed_at]) {
      const td = document.createElement("td");
      td.textContent = text || "";
      tr.appendChild(td);
    }
    rows.appendChild(tr);
  }
  const any = rows.children.length > 0;
  $("#rec").hidden = !any;
  $("#rec-empty").hidden = any;
}

// The plugin frame is sandboxed without allow-forms, so a native submit is
// blocked: both forms are driven by a button click and Enter in a field.
function onEnter(form, fn) {
  form.addEventListener("keydown", (e) => {
    if (e.key !== "Enter" || e.target.tagName === "BUTTON" || e.target.tagName === "TEXTAREA") return;
    e.preventDefault();
    fn();
  });
}
const showGifts = () => loadGifts(false);
$("#f-show").addEventListener("click", showGifts);
onEnter($("#filters"), showGifts);
$("#more").addEventListener("click", () => loadGifts(true));
$("#o-save").addEventListener("click", saveOffline);
onEnter($("#offline"), saveOffline);
$("#offline-open").addEventListener("click", () => {
  const form = $("#offline");
  form.hidden = !form.hidden;
  $("#offline-open").setAttribute("aria-expanded", String(!form.hidden));
  if (!form.hidden && !$("#o-date").value) $("#o-date").value = today();
});
$("#o-email").addEventListener("input", () => {
  const has = $("#o-email").value.trim() !== "";
  $("#o-receipt").disabled = !has;
  if (!has) $("#o-receipt").checked = false;
});

hatamoto.ready.then(async () => {
  await loadSummary();
  await loadGifts(false);
  await loadRecurring();
});
