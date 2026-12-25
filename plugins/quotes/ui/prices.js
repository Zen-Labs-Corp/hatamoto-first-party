// Prices tab (seasons x day groups per resource, special dates) and the hire
// line of the quote editor. Amounts are integer minor units end to end: the
// page parses what the owner types and the server prices every day. The pure
// helpers at the top are tested in prices_test.js; the screen below uses the
// helpers of app.js (el, api, run, say, button, ...) when called. Text is set
// with textContent or value, never as markup.

const money = typeof module !== "undefined" ? require("./money.js") : { parseMoney, decimalAmount };

const PRICES = {
  tab: "Prices", year: "Year", prev: "Previous year", next: "Next year",
  seasons: "Seasons", seasonName: "Name", seasonFrom: "From", seasonTo: "To", addSeason: "+ Add season", remove: "Remove",
  noSeasons: "No seasons for this year yet. Add one, then set a price per day group.",
  noResources: "No resources yet. Publish an entry of the resource type first.",
  specials: "Special dates", specialDate: "Date", specialResource: "Resource", allResources: "All resources",
  specialKind: "Rule", kindAmount: "Price", kindGroup: "Day group", kindClosed: "Closed", specialLabel: "Label", addSpecial: "+ Add special date",
  save: "Save prices", saved: "Prices saved.",
  badSeason: (n) => `Check season ${n}: it needs a name and a start and end date.`,
  badPrice: (res, season, group) => `Check the price for ${res}, ${season}, ${group}.`,
  badSpecial: (n) => `Check special date ${n}: it needs a date inside the year and a rule.`,
  hireLine: "Add hire line", hireResource: "Resource", hireDate: "Date", hireAdd: "Add",
  hireNone: "No price for that day. Check the Prices tab.", hireClosed: "That day is closed.", hireAdded: "Hire line added. Save the quote to keep it.",
  hireNeeds: "Pick a resource and a date.",
};

// cellKey is the key of one price input.
function cellKey(resource, seasonIdx, group) { return `${resource}|${seasonIdx}|${group}`; }

// bodyToGrid turns the server view into the editable state: prices become
// typed text, seasons keep their ids.
function bodyToGrid(view) {
  const cur = view.currency;
  const idx = new Map(view.seasons.map((s, i) => [s.id, i]));
  const cells = {};
  for (const p of view.prices) {
    if (idx.has(p.season_id)) cells[cellKey(p.resource, idx.get(p.season_id), p.day_group)] = money.decimalAmount(p.amount_minor, cur);
  }
  return {
    year: view.year, currency: cur, groups: view.groups, resources: view.resources,
    seasons: view.seasons.map((s) => ({ id: s.id, name: s.name, from: s.from, to: s.to })),
    cells,
    specials: view.specials.map((s) => ({
      date: s.date, resource: s.resource || "", label: s.label || "",
      kind: s.closed ? "closed" : s.day_group ? "group" : "amount",
      amount: s.amount_minor === null || s.amount_minor === undefined ? "" : money.decimalAmount(s.amount_minor, cur),
      group: s.day_group || "",
    })),
  };
}

const DAY_RE = /^\d{4}-\d{2}-\d{2}$/;

// gridToBody parses the typed state into the POST body; it returns { error }
// for the first problem. Empty price inputs are left out.
function gridToBody(grid) {
  const seasons = [];
  for (const [i, s] of grid.seasons.entries()) {
    if (!s.name.trim() || !DAY_RE.test(s.from) || !DAY_RE.test(s.to) || s.to < s.from) return { error: PRICES.badSeason(i + 1) };
    const row = { name: s.name.trim(), from: s.from, to: s.to };
    if (s.id) row.id = s.id;
    seasons.push(row);
  }
  const prices = [];
  for (const r of grid.resources) {
    for (const [i, s] of grid.seasons.entries()) {
      for (const g of grid.groups) {
        const text = (grid.cells[cellKey(r.slug, i, g.key)] || "").trim();
        if (text === "") continue;
        const amount = money.parseMoney(text, grid.currency);
        if (amount === null || amount < 0) return { error: PRICES.badPrice(r.name, s.name, g.label) };
        prices.push({ resource: r.slug, season_index: i, day_group: g.key, amount_minor: amount });
      }
    }
  }
  const specials = [];
  for (const [i, s] of grid.specials.entries()) {
    if (!DAY_RE.test(s.date) || Number(s.date.slice(0, 4)) !== grid.year) return { error: PRICES.badSpecial(i + 1) };
    const row = { date: s.date, resource: s.resource, label: s.label };
    if (s.kind === "closed") {
      row.closed = true;
    } else if (s.kind === "group") {
      if (!s.group) return { error: PRICES.badSpecial(i + 1) };
      row.day_group = s.group;
    } else {
      const amount = money.parseMoney(s.amount, grid.currency);
      if (amount === null || amount < 0) return { error: PRICES.badSpecial(i + 1) };
      row.amount_minor = amount;
    }
    specials.push(row);
  }
  return { body: { year: grid.year, seasons, prices, specials } };
}

// hireLineDraft turns the server's quote line into a draft line of the editor.
function hireLineDraft(line, currency) {
  return {
    description: line.description, qty: String(line.qty_h / 100).replace(/\.0+$/, ""), unit: line.unit || "",
    price: money.decimalAmount(line.unit_price_minor, currency), optional: false, ticked: false,
  };
}

// ---- Screen

const pr = { year: 0, grid: null };

async function openPrices() {
  show("prices");
  const data = await run(() => api("GET", "/admin/prices", null, pr.year ? { year: String(pr.year) } : undefined));
  if (!data) return;
  pr.year = data.year;
  pr.grid = bodyToGrid(data);
  renderPrices();
}

function priceInput(value, onInput) {
  const input = el("input", { type: "text", value, className: "short", inputMode: "decimal" });
  input.addEventListener("input", () => onInput(input.value));
  return input;
}

function renderPrices() {
  const g = pr.grid;
  const out = [el("div", { className: "row" },
    button(PRICES.prev, () => { pr.year -= 1; openPrices(); }), el("b", { textContent: String(g.year) }),
    button(PRICES.next, () => { pr.year += 1; openPrices(); }))];
  out.push(el("h2", { textContent: PRICES.seasons }), seasonsTable(g));
  if (g.resources.length === 0) out.push(p(PRICES.noResources, "muted"));
  if (g.seasons.length === 0) out.push(p(PRICES.noSeasons, "muted"));
  else for (const r of g.resources) out.push(el("h3", { textContent: r.name }), resourceGrid(g, r));
  out.push(el("h2", { textContent: PRICES.specials }), specialsTable(g));
  out.push(el("div", { className: "row" }, button(PRICES.save, savePrices, { className: "primary" })));
  $("#panel-prices").replaceChildren(...out);
}

function seasonsTable(g) {
  const body = el("tbody");
  for (const [i, s] of g.seasons.entries()) {
    const name = el("input", { type: "text", value: s.name, maxLength: 80 });
    const from = el("input", { type: "date", value: s.from });
    const to = el("input", { type: "date", value: s.to });
    name.addEventListener("input", () => { s.name = name.value; });
    from.addEventListener("input", () => { s.from = from.value; });
    to.addEventListener("input", () => { s.to = to.value; });
    body.append(el("tr", {}, el("td", {}, name), el("td", {}, from), el("td", {}, to),
      el("td", {}, button(PRICES.remove, () => dropSeason(g, i)))));
  }
  const head = el("tr", {}, th(PRICES.seasonName), th(PRICES.seasonFrom), th(PRICES.seasonTo), th(""));
  return el("div", {}, el("div", { className: "table-scroll" }, el("table", {}, el("thead", {}, head), body)),
    el("div", { className: "row" }, button(PRICES.addSeason, () => {
      g.seasons.push({ id: 0, name: "", from: `${g.year}-01-01`, to: `${g.year}-12-31` });
      renderPrices();
    })));
}

// dropSeason removes season i and moves the typed prices of the later ones up.
function dropSeason(g, i) {
  g.seasons.splice(i, 1);
  const next = {};
  for (const [k, v] of Object.entries(g.cells)) {
    const [res, idx, group] = k.split("|");
    const n = Number(idx);
    if (n === i) continue;
    next[cellKey(res, n > i ? n - 1 : n, group)] = v;
  }
  g.cells = next;
  renderPrices();
}

function resourceGrid(g, r) {
  const head = el("tr", {}, th(""), ...g.groups.map((x) => th(x.label)));
  const rows = g.seasons.map((s, i) => el("tr", {}, td(s.name || `#${i + 1}`),
    ...g.groups.map((x) => el("td", {}, priceInput(g.cells[cellKey(r.slug, i, x.key)] || "", (v) => { g.cells[cellKey(r.slug, i, x.key)] = v; })))));
  return el("div", { className: "table-scroll" }, el("table", {}, el("thead", {}, head), el("tbody", {}, ...rows)));
}

function specialsTable(g) {
  const body = el("tbody");
  for (const [i, s] of g.specials.entries()) {
    const date = el("input", { type: "date", value: s.date });
    const res = el("select", {}, el("option", { value: "", textContent: PRICES.allResources }),
      ...g.resources.map((r) => el("option", { value: r.slug, textContent: r.name })));
    res.value = s.resource;
    const kind = el("select", {}, el("option", { value: "amount", textContent: PRICES.kindAmount }),
      el("option", { value: "group", textContent: PRICES.kindGroup }), el("option", { value: "closed", textContent: PRICES.kindClosed }));
    kind.value = s.kind;
    const amount = priceInput(s.amount, (v) => { s.amount = v; });
    const group = el("select", {}, el("option", { value: "", textContent: "" }), ...g.groups.map((x) => el("option", { value: x.key, textContent: x.label })));
    group.value = s.group;
    const label = el("input", { type: "text", value: s.label, maxLength: 80 });
    const sync = () => { amount.hidden = s.kind !== "amount"; group.hidden = s.kind !== "group"; };
    date.addEventListener("input", () => { s.date = date.value; });
    res.addEventListener("input", () => { s.resource = res.value; });
    kind.addEventListener("input", () => { s.kind = kind.value; sync(); });
    group.addEventListener("input", () => { s.group = group.value; });
    label.addEventListener("input", () => { s.label = label.value; });
    sync();
    body.append(el("tr", {}, el("td", {}, date), el("td", {}, res), el("td", {}, kind, amount, group), el("td", {}, label),
      el("td", {}, button(PRICES.remove, () => { g.specials.splice(i, 1); renderPrices(); }))));
  }
  const head = el("tr", {}, th(PRICES.specialDate), th(PRICES.specialResource), th(PRICES.specialKind), th(PRICES.specialLabel), th(""));
  return el("div", {}, el("div", { className: "table-scroll" }, el("table", {}, el("thead", {}, head), body)),
    el("div", { className: "row" }, button(PRICES.addSpecial, () => {
      g.specials.push({ date: `${g.year}-01-01`, resource: "", kind: "amount", amount: "", group: "", label: "" });
      renderPrices();
    })));
}

async function savePrices() {
  const parsed = gridToBody(pr.grid);
  if (parsed.error) { say(parsed.error, true); return; }
  const res = await run(() => api("POST", "/admin/prices", parsed.body));
  if (!res) return;
  pr.grid = bodyToGrid(res.prices);
  say(PRICES.saved);
  renderPrices();
}

// ---- Hire line in the quote editor

// hireRow is the "Add hire line" controls; it asks the server for the line, so
// the page never prices a day itself.
function hireRow(doc, draft, onAdded) {
  const res = el("select", {}, el("option", { value: "", textContent: PRICES.hireResource }),
    ...state.resources.map((r) => el("option", { value: r.slug, textContent: r.name })));
  const date = el("input", { type: "date" });
  const add = button(PRICES.hireAdd, async () => {
    if (!res.value || !date.value) { say(PRICES.hireNeeds, true); return; }
    const r = await run(() => api("GET", "/admin/prices", null, { resource: res.value, date: date.value }));
    if (!r) return;
    if (!r.line) { say(r.closed ? PRICES.hireClosed : PRICES.hireNone, true); return; }
    draft.lines.push(hireLineDraft(r.line, doc.currency));
    onAdded();
    say(PRICES.hireAdded);
  });
  return el("div", { className: "row" }, el("b", { textContent: PRICES.hireLine }), res, date, add);
}

if (typeof module !== "undefined") {
  module.exports = { PRICES, cellKey, bodyToGrid, gridToBody, hireLineDraft };
}
