// Donations admin page: two figures, a filtered gift list and, for the owner,
// the address of the CSV, plus the recurring gifts. It runs in a sandboxed iframe and reaches the plugin
// only through the hatamoto bridge. Text is set with textContent, never as
// markup. The frame cannot download, so the CSV address is shown as text.
const $ = (sel) => document.querySelector(sel);

const BASE = "/api/v1/p/donations";

const STRINGS = {
  today: "today",
  loadFailed: "Could not load the gifts. Try again.",
};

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
  for (const text of [g.when, g.name, g.amount, g.to, g.status]) {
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
    if (s.can_export) {
      const origin = typeof location !== "undefined" && location.origin && location.origin !== "null" ? location.origin : "";
      $("#csv-address").textContent = `${origin}${BASE}/admin/gifts.csv`;
      $("#export").hidden = false;
    }
  } catch {
    say(STRINGS.loadFailed, true);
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

$("#filters").addEventListener("submit", (e) => {
  e.preventDefault();
  loadGifts(false);
});
$("#more").addEventListener("click", () => loadGifts(true));

hatamoto.ready.then(async () => {
  await loadSummary();
  await loadGifts(false);
  await loadRecurring();
});
