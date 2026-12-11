// Shop admin page, Delivery tab (owner only): delivery zones with their rates
// and optional region rules, and up to three pickup places. The server
// validates everything and answers with every problem in `errors`; the checks
// here only save a round trip.
const DeliveryTab = (() => {
  const MAX_ZONES = 10;
  const MAX_RATES = 5;
  const MAX_REGIONS = 50;
  const MAX_PICKUPS = 3;
  const KINDS = [["subdivision", "State"], ["postcode", "Postcode"]];
  const MODES = [["include", "Include"], ["exclude", "Exclude"]];

  const panel = () => $("#panel-delivery");

  async function open() {
    if (!isOwner()) {
      panel().replaceChildren(p("Only the shop owner can change delivery."));
      return;
    }
    const zones = await run(() => api("GET", "/admin/zones"));
    const pickups = zones && await run(() => api("GET", "/admin/pickups"));
    if (!zones || !pickups) return;
    listing(zones.zones || [], pickups.pickups || []);
  }

  function listing(zones, pickups) {
    const out = [el("div", { className: "row between" }, el("h2", { textContent: "Delivery zones" }),
      button("Add zone", () => zoneForm(null, zones.length), { className: "primary", disabled: zones.length >= MAX_ZONES }))];
    if (!zones.length) out.push(p("No zones yet: nobody can choose delivery.", "muted"));
    for (const z of zones) {
      const rates = z.rates || [];
      const regions = z.regions || [];
      out.push(el("div", { className: "zone-card row between" },
        el("span", {}, el("strong", { textContent: z.name }),
          ` ${(z.countries || []).join(", ")} \u00b7 ${rates.length} ${rates.length === 1 ? "rate" : "rates"} \u00b7 ${regions.length} ${regions.length === 1 ? "region rule" : "region rules"}${z.active ? "" : " \u00b7 off"}`),
        button("Edit", () => zoneForm(z, zones.length))));
    }
    out.push(el("div", { className: "row between" }, el("h2", { textContent: "Pickup places" }),
      button("Add pickup place", () => pickupForm(null), { className: "primary", disabled: pickups.length >= MAX_PICKUPS })));
    if (!pickups.length) out.push(p("No pickup places: nobody can choose collection.", "muted"));
    for (const k of pickups) {
      out.push(el("div", { className: "zone-card row between" },
        el("span", {}, el("strong", { textContent: k.name }), ` ${k.address || ""}${k.active ? "" : " \u00b7 off"}`),
        button("Edit", () => pickupForm(k))));
    }
    panel().replaceChildren(...out);
  }

  // save posts a zone or pickup and returns to the list; every `errors` line of a refusal is shown in `box`.
  async function save(path, body, box, done) {
    box.replaceChildren();
    try {
      await api("POST", path, body);
    } catch (e) {
      const lines = e.data && Array.isArray(e.data.errors) && e.data.errors.length ? e.data.errors : [e.message];
      box.replaceChildren(...lines.map((l) => p(l, "notice error")));
      return;
    }
    await open();
    say(done);
  }

  function field(label, props) {
    const input = el("input", { type: "text", className: "wide", ...props });
    return [input, el("div", {}, labelled(label, input))];
  }

  // ---- Zones

  function zoneForm(z, count) {
    const cur = currency();
    const [name, nameRow] = field("Name", { maxLength: 80, value: z ? z.name : "" });
    const [countries, countriesRow] = field("Countries (two-letter codes, comma separated)", { value: z ? (z.countries || []).join(", ") : "" });
    const active = el("input", { type: "checkbox", checked: z ? z.active : true });
    const rates = ((z && z.rates) || [{ name: "Standard", amount: 0, free_over: 0, days_min: 2, days_max: 4 }]).map((r) => ({ ...r }));
    const regions = ((z && z.regions) || []).map((r) => ({ ...r }));
    const rateBox = el("div", { className: "table-scroll" });
    const regionBox = el("div", { className: "table-scroll" });
    const errors = el("div");

    const named = (node, label) => { node.setAttribute("aria-label", label); return node; };

    const drawRates = () => {
      const body = el("tbody");
      rates.forEach((r, i) => {
        const k = i + 1;
        const nm = named(el("input", { type: "text", value: r.name, maxLength: 60 }), `Rate ${k} name`);
        const amount = named(el("input", { type: "text", className: "money", value: plainMoney(r.amount, cur) }), `Rate ${k} price`);
        const free = named(el("input", { type: "text", className: "money", value: r.free_over ? plainMoney(r.free_over, cur) : "" }), `Rate ${k} free over`);
        const min = named(el("input", { type: "number", min: 0, max: 60, step: 1, value: String(r.days_min ?? 0) }), `Rate ${k} days from`);
        const max = named(el("input", { type: "number", min: 0, max: 60, step: 1, value: String(r.days_max ?? 0) }), `Rate ${k} days to`);
        r.read = () => ({ name: nm.value, amount: amount.value, free: free.value, min: min.value, max: max.value });
        body.append(el("tr", {}, cell(nm), cell(amount), cell(free), cell(min), cell(max), cell(named(button("Remove", () => { rates.splice(i, 1); drawRates(); }), `Remove rate ${k}`))));
      });
      rateBox.replaceChildren(el("table", { className: "edit" },
        el("thead", {}, el("tr", {}, th("Rate"), th("Price"), th("Free over"), th("Days from"), th("to"), th(""))), body));
      addRate.disabled = rates.length >= MAX_RATES;
    };
    const addRate = button("Add rate", () => {
      keep();
      rates.push({ name: "", amount: 0, free_over: 0, days_min: 0, days_max: 0 });
      drawRates();
    });

    const drawRegions = () => {
      const body = el("tbody");
      regions.forEach((r, i) => {
        const k = i + 1;
        const kind = named(select(KINDS, r.kind), `Region rule ${k} type`);
        const code = named(el("input", { type: "text", className: "code", value: r.code, maxLength: 10 }), `Region rule ${k} code`);
        const mode = named(select(MODES, r.mode), `Region rule ${k} mode`);
        r.read = () => ({ kind: kind.value, code: code.value.trim().toUpperCase(), mode: mode.value });
        body.append(el("tr", {}, cell(kind), cell(code), cell(mode), cell(named(button("Remove", () => { regions.splice(i, 1); drawRegions(); }), `Remove region rule ${k}`))));
      });
      regionBox.replaceChildren(...(regions.length ? [el("table", { className: "edit" }, body)] : []));
      addRegion.disabled = regions.length >= MAX_REGIONS;
    };
    const addRegion = button("Add region rule", () => {
      keep();
      regions.push({ kind: "subdivision", code: "", mode: "include" });
      drawRegions();
    });

    // keep copies what is typed into the row objects before a redraw.
    const keep = () => {
      for (const r of rates) if (r.read) { const v = r.read(); Object.assign(r, { name: v.name, amount: parseMoney(v.amount, cur), free_over: v.free === "" ? 0 : parseMoney(v.free, cur), days_min: Number(v.min), days_max: Number(v.max) }); }
      for (const r of regions) if (r.read) Object.assign(r, r.read());
    };

    const submit = () => {
      keep();
      for (const r of rates) {
        if (Number.isNaN(r.amount) || Number.isNaN(r.free_over)) { errors.replaceChildren(p("Enter prices like 4.95.", "notice error")); return Promise.resolve(); }
      }
      const body = {
        name: name.value,
        countries: countries.value.split(/[\s,]+/).filter(Boolean).map((c) => c.toUpperCase()),
        rates: rates.map((r) => ({ key: r.key || "", name: r.name, amount: r.amount, free_over: r.free_over, days_min: r.days_min, days_max: r.days_max })),
        regions: regions.map((r) => ({ kind: r.kind, code: r.code, mode: r.mode })),
        position: z ? z.position : count,
        active: active.checked,
      };
      if (z) body.id = z.id;
      return save("/admin/zones", body, errors, "Zone saved.");
    };

    const actions = el("div", { className: "row" }, button("Save", submit, { className: "primary" }), button("Cancel", () => open()));
    if (z) {
      actions.append(confirmButton("Delete zone", "Confirm delete", "Click Confirm delete to remove this zone.",
        () => save("/admin/zones", { id: z.id, delete: true }, errors, "Zone deleted.")));
    }
    drawRates();
    drawRegions();
    panel().replaceChildren(el("h2", { textContent: z ? "Edit zone" : "New zone" }), nameRow, countriesRow,
      el("div", {}, labelled("Active", active)),
      el("h2", { textContent: "Rates" }), rateBox, addRate,
      el("h2", { textContent: "Only these regions" }),
      p("Optional. Add state codes (like US-CA) or postcode starts, each included or excluded. Orders outside them are flagged for a check.", "muted"),
      regionBox, addRegion, errors, actions);
  }

  // ---- Pickup places

  function pickupForm(k) {
    const [name, nameRow] = field("Name", { maxLength: 80, value: k ? k.name : "" });
    const [address, addressRow] = field("Address", { maxLength: 300, value: k ? k.address : "" });
    const [hours, hoursRow] = field("Opening hours", { maxLength: 200, value: k ? k.hours : "" });
    const [instructions, instructionsRow] = field("Instructions", { maxLength: 500, value: k ? k.instructions : "" });
    const [ready, readyRow] = field("Ready in (text)", { maxLength: 120, value: k ? k.ready_text : "" });
    const active = el("input", { type: "checkbox", checked: k ? k.active : true });
    const errors = el("div");
    const actions = el("div", { className: "row" },
      button("Save", () => save("/admin/pickups", {
        ...(k ? { id: k.id } : {}), name: name.value, address: address.value, hours: hours.value,
        instructions: instructions.value, ready_text: ready.value, active: active.checked,
      }, errors, "Pickup place saved."), { className: "primary" }),
      button("Cancel", () => open()));
    if (k) {
      actions.append(confirmButton("Delete place", "Confirm delete", "Click Confirm delete to remove this pickup place.",
        () => save("/admin/pickups", { id: k.id, delete: true }, errors, "Pickup place deleted.")));
    }
    panel().replaceChildren(el("h2", { textContent: k ? "Edit pickup place" : "New pickup place" }),
      nameRow, addressRow, hoursRow, instructionsRow, readyRow, el("div", {}, labelled("Active", active)), errors, actions);
  }

  return { open };
})();
