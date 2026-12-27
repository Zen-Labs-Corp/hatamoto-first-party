// People tab: everyone on a membership, with filters, the sealed details the
// role may open, the trip sheet and the CSV address. Loaded before app.js; it
// gets the page's helpers through mount(). Text is set with textContent,
// never as markup. An opened value lives only in the cell it was opened in and
// is cleared by Hide and by leaving the tab (the panel is rebuilt on mount).
(function (root) {
  const STR = {
    search: "Search by person or payer", all: "All", unpaid: "Unpaid", noPhoto: "No photo consent",
    person: "Person", group: "Age group", tier: "Membership", payer: "Payer", paid: "Paid", details: "Details",
    empty: "No people match.", more: "Next page", prev: "Previous page",
    openMedical: "Open medical", openEmergency: "Open emergency", hide: "Hide", cannotOpen: "Cannot be opened on this site.",
    emergency: "Emergency", medical: "Medical",
    note: "Medical notes open only for the roles you choose, and each opening is logged.",
    tripSheet: "Trip sheet", tripHint: "Choose who goes, then select the address, copy it and open it in a new tab. Opening the sheet is logged.",
    everyone: "Everyone", exportCsv: "Export CSV", csvHint: "The frame cannot download. Select the address, copy it and open it in a new tab.",
  };

  // ---- Pure helpers (also run by node)

  const n = (v) => Number(v) || 0;

  // detailsLabel is the Details cell: what to look at, never the value.
  function detailsLabel(row) {
    const d = (row && row.details) || [];
    return d.length ? d.join(", ") : "complete";
  }

  // chipList is the filter chips: All, each age group, Unpaid, No photo consent.
  function chipList(counts) {
    const c = counts || {};
    const out = [{ label: STR.all, filter: "", count: n(c.all) }];
    for (const g of c.groups || []) out.push({ label: g.name, filter: g.name, count: n(g.count) });
    out.push({ label: STR.unpaid, filter: "unpaid", count: n(c.unpaid) }, { label: STR.noPhoto, filter: "no_photo", count: n(c.no_photo) });
    return out;
  }

  function chipText(chip) { return `${chip.label} ${chip.count}`; }

  // openedText is what an opened value shows: the contact for emergency, else the note.
  function openedText(res) {
    if (!res || res.state !== "open") return STR.cannotOpen;
    if (res.emergency) return [res.emergency.name, res.emergency.phone].filter(Boolean).join(" ") || res.value || "";
    return res.value || "";
  }

  // tripAddress is the address of the trip sheet for a filter value ("" = everyone).
  function tripAddress(base, kind, value) {
    return value ? `${base}&${kind}=${encodeURIComponent(value)}` : base;
  }

  // tiersOf is the distinct tiers on the page, by slug.
  function tiersOf(rows) {
    const seen = new Map();
    for (const r of rows || []) if (r.tier && !seen.has(r.tier)) seen.set(r.tier, r.tier_name || r.tier);
    return [...seen].map(([slug, name]) => ({ slug, name }));
  }

  const helpers = { detailsLabel, chipList, chipText, openedText, tripAddress, tiersOf, STR };

  function mount(panel, deps) {
    const { api, el, say, run, copyField, csvPath, tripPath, canOpen } = deps;
    const path = "/admin/members";
    const view = { view: "people" };
    const state = { q: "", filter: "", page: 1 };
    let timer = 0;

    const button = (label, onClick, props = {}) => {
      const b = el("button", { type: "button", textContent: label, ...props });
      b.addEventListener("click", onClick);
      return b;
    };
    const cell = (...kids) => el("td", {}, ...kids.map((k) => (typeof k === "string" ? el("span", { textContent: k }) : k)));

    // openCell opens one sealed detail in place; the value is not kept anywhere else.
    function openButton(row, field, label) {
      const out = el("span", { className: "muted" });
      const b = button(label, async () => {
        const res = await run(() => api("POST", path, { id: row.id, field }, { view: "person_open" }));
        if (!res) return;
        out.textContent = openedText(res);
        hide.hidden = false;
      });
      const hide = button(STR.hide, () => { out.textContent = ""; hide.hidden = true; }, { hidden: true });
      return el("span", { className: "row" }, b, out, hide);
    }

    function draw(data, results) {
      const rows = data.people || [];
      const chips = el("div", { className: "row" });
      for (const chip of chipList(data.counts)) {
        chips.append(button(chipText(chip), () => { state.filter = chip.filter; state.page = 1; load(); }, { className: chip.filter === state.filter ? "chip active" : "chip" }));
      }
      const out = [chips];
      if (!rows.length) {
        out.push(el("p", { className: "muted", textContent: STR.empty }));
      } else {
        const body = el("tbody");
        for (const r of rows) {
          const who = cell(el("div", { textContent: r.name }));
          if (canOpen && r.has_medical) who.append(openButton(r, "medical", STR.openMedical));
          if (canOpen && r.has_emergency) who.append(openButton(r, "emergency", STR.openEmergency));
          body.append(el("tr", {}, who, cell(r.group || ""), cell(r.tier_name || r.tier || ""), cell(r.payer || ""), cell(r.payment || ""), cell(detailsLabel(r))));
        }
        const head = el("tr", {}, ...[STR.person, STR.group, STR.tier, STR.payer, STR.paid, STR.details].map((t) => el("th", { textContent: t })));
        out.push(el("div", { className: "table-scroll" }, el("table", {}, el("thead", {}, head), body)));
      }
      const pager = el("div", { className: "row" });
      if (state.page > 1) pager.append(button(STR.prev, () => { state.page -= 1; load(); }));
      if (state.page * n(data.page_size || 50) < n(data.total)) pager.append(button(STR.more, () => { state.page += 1; load(); }));
      out.push(pager);
      results.replaceChildren(...out);
      return rows;
    }

    function tools(rows, groups) {
      const slot = el("span");
      const pick = el("select", { id: "trip-pick" }, el("option", { value: "", textContent: STR.everyone }));
      for (const g of groups) pick.append(el("option", { value: `group:${g}`, textContent: g }));
      for (const t of tiersOf(rows)) pick.append(el("option", { value: `tier:${t.slug}`, textContent: t.name }));
      const trip = button(STR.tripSheet, () => {
        const [kind, value] = pick.value ? pick.value.split(/:(.*)/s) : ["", ""];
        slot.replaceChildren(copyField(tripAddress(tripPath, kind, value), STR.tripSheet), el("span", { className: "muted", textContent: STR.tripHint }));
      });
      const csv = button(STR.exportCsv, () => {
        slot.replaceChildren(copyField(csvPath, STR.exportCsv), el("span", { className: "muted", textContent: STR.csvHint }));
      });
      return el("div", { className: "row" }, el("label", { htmlFor: "trip-pick", className: "vh", textContent: STR.tripSheet }), pick, ...(canOpen ? [trip] : []), csv, slot);
    }

    const results = el("div");
    const toolSlot = el("div");
    const search = el("input", { type: "search", id: "pp-search", placeholder: STR.search, value: state.q });
    search.addEventListener("input", () => {
      clearTimeout(timer);
      timer = setTimeout(() => { state.q = search.value.trim(); state.page = 1; load(); }, 300);
    });

    async function load() {
      const query = { ...view, page: String(state.page) };
      if (state.q) query.q = state.q;
      if (state.filter) query.filter = state.filter;
      const data = await run(() => api("GET", path, null, query));
      if (!data) return;
      const rows = draw(data, results);
      toolSlot.replaceChildren(tools(rows, (data.counts.groups || []).map((g) => g.name)));
    }

    panel.replaceChildren(el("div", { className: "row" }, el("label", { htmlFor: "pp-search", className: "vh", textContent: STR.search }), search), toolSlot, results,
      el("p", { className: "muted", textContent: STR.note }));
    say("");
    return load();
  }

  root.membersPeople = { mount, ...helpers };
  if (typeof module !== "undefined") module.exports = { mount, ...helpers };
})(typeof window !== "undefined" ? window : globalThis);
