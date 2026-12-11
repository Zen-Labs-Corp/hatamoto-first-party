// Shop admin page, Delivery tab (owner only): delivery zones with their rates
// and optional region rules, and up to three pickup places. The server
// validates everything and answers with every problem in `errors`; the checks
// here only save a round trip.
const DeliveryTab = (() => {
  const MAX_ZONES = 10;
  const MAX_RATES = 5;
  const MAX_BANDS = 8;
  const MAX_REGIONS = 50;
  const MAX_PICKUPS = 3;
  const KINDS = [["subdivision", "State"], ["postcode", "Postcode"]];
  const MODES = [["include", "Include"], ["exclude", "Exclude"]];
  const PRICE_BY = [["flat", "Flat price"], ["weight", "Weight"], ["value", "Order value"]];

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
    const rates = ((z && z.rates) || [{ name: "Standard", amount: 0, free_over: 0, days_min: 2, days_max: 4 }]).map((r) => ({
      ...r, kind: r.kind || "flat", bands: (r.bands || []).map((b) => ({ ...b })), postcodes: r.postcodes || [], min_order: r.min_order || 0,
    }));
    const regions = ((z && z.regions) || []).map((r) => ({ ...r }));
    const rateBox = el("div", { className: "table-scroll" });
    const regionBox = el("div", { className: "table-scroll" });
    const errors = el("div");

    const named = (node, label) => { node.setAttribute("aria-label", label); return node; };

    // band limits are grams for a weight rate and money for an order value rate
    const limitText = (kind, v) => (Number.isNaN(v) ? "" : kind === "weight" ? String(v) : plainMoney(v, cur));
    const parseLimit = (kind, text) => {
      const t = String(text).trim();
      return kind === "weight" ? (/^\d{1,9}$/.test(t) ? Number(t) : NaN) : parseMoney(t, cur);
    };

    const bandsRow = (r, k) => {
      const body = el("tbody");
      r.bands.forEach((b, j) => {
        const n = j + 1;
        const from = named(el("input", { type: "text", className: "money", value: limitText(r.kind, b.from) }), `Rate ${k} band ${n} from`);
        const isLast = j === r.bands.length - 1;
        const to = named(el("input", { type: "text", className: "money", value: !isLast && b.to ? limitText(r.kind, b.to) : "", placeholder: isLast ? "no limit" : "", disabled: isLast }), `Rate ${k} band ${n} to`);
        const price = named(el("input", { type: "text", className: "money", value: plainMoney(Number.isNaN(b.price) ? 0 : b.price, cur) }), `Rate ${k} band ${n} price`);
        b.read = () => ({ from: from.value, to: to.value, price: price.value });
        body.append(el("tr", {}, cell(from), cell(to), cell(price), cell(named(button("Remove", () => { keep(); r.bands.splice(j, 1); drawRates(); }), `Remove rate ${k} band ${n}`))));
      });
      const add = named(button("Add band", () => {
        keep();
        const last = r.bands[r.bands.length - 1];
        r.bands.push({ from: last ? (last.to || last.from) : 0, to: 0, price: 0 });
        drawRates();
      }), `Rate ${k} add band`);
      add.disabled = r.bands.length >= MAX_BANDS;
      const unit = r.kind === "weight" ? "grams" : "money";
      return el("tr", {}, el("td", { colSpan: 9 },
        p(`Price by ${r.kind === "weight" ? "total weight" : "order value"}: the first band starts at 0, each band starts where the one before ends, and the last band's "To" is left empty for no limit (${unit}).`, "muted"),
        el("table", { className: "bands" }, el("thead", {}, el("tr", {}, th("From"), th("To"), th("Price"), th(""))), body), add));
    };

    const drawRates = () => {
      const body = el("tbody");
      rates.forEach((r, i) => {
        const k = i + 1;
        const nm = named(el("input", { type: "text", value: r.name, maxLength: 60 }), `Rate ${k} name`);
        const kind = named(select(PRICE_BY, r.kind), `Rate ${k} price by`);
        kind.addEventListener("change", () => {
          keep();
          r.kind = kind.value;
          r.bands = r.kind === "flat" ? [] : [{ from: 0, to: 0, price: Number.isNaN(r.amount) ? 0 : r.amount }];
          drawRates();
        });
        const amount = r.kind === "flat" ? named(el("input", { type: "text", className: "money", value: plainMoney(r.amount, cur) }), `Rate ${k} price`) : null;
        const free = named(el("input", { type: "text", className: "money", value: r.free_over ? plainMoney(r.free_over, cur) : "" }), `Rate ${k} free over`);
        const minOrder = named(el("input", { type: "text", className: "money", value: r.min_order ? plainMoney(r.min_order, cur) : "" }), `Rate ${k} minimum order`);
        const postcodes = named(el("input", { type: "text", value: r.postcodes.join(", ") }), `Rate ${k} local delivery postcodes`);
        const min = named(el("input", { type: "number", min: 0, max: 60, step: 1, value: String(r.days_min ?? 0) }), `Rate ${k} days from`);
        const max = named(el("input", { type: "number", min: 0, max: 60, step: 1, value: String(r.days_max ?? 0) }), `Rate ${k} days to`);
        r.read = () => ({ name: nm.value, amount: amount ? amount.value : undefined, free: free.value, minOrder: minOrder.value, postcodes: postcodes.value, min: min.value, max: max.value });
        body.append(el("tr", {}, cell(nm), cell(kind), cell(amount || el("span", { className: "muted", textContent: "by band" })), cell(free), cell(minOrder), cell(postcodes), cell(min), cell(max),
          cell(named(button("Remove", () => { keep(); rates.splice(i, 1); drawRates(); }), `Remove rate ${k}`))));
        if (r.kind !== "flat") body.append(bandsRow(r, k));
      });
      rateBox.replaceChildren(el("table", { className: "edit" },
        el("thead", {}, el("tr", {}, th("Rate"), th("Price by"), th("Price"), th("Free over"), th("Minimum order"), th("Local delivery postcodes"), th("Days from"), th("to"), th(""))), body));
      addRate.disabled = rates.length >= MAX_RATES;
    };
    const addRate = button("Add rate", () => {
      keep();
      rates.push({ name: "", amount: 0, free_over: 0, days_min: 0, days_max: 0, kind: "flat", bands: [], postcodes: [], min_order: 0 });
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
      for (const r of rates) {
        if (!r.read) continue;
        const v = r.read();
        Object.assign(r, {
          name: v.name, free_over: v.free === "" ? 0 : parseMoney(v.free, cur), min_order: v.minOrder.trim() === "" ? 0 : parseMoney(v.minOrder, cur),
          postcodes: v.postcodes.split(",").map((s) => s.trim()).filter(Boolean), days_min: Number(v.min), days_max: Number(v.max),
        });
        if (v.amount !== undefined) r.amount = parseMoney(v.amount, cur);
        for (const b of r.bands) {
          if (!b.read) continue;
          const x = b.read();
          Object.assign(b, { from: parseLimit(r.kind, x.from), to: x.to.trim() === "" ? 0 : parseLimit(r.kind, x.to), price: parseMoney(x.price, cur) });
        }
      }
      for (const r of regions) if (r.read) Object.assign(r, r.read());
    };

    // rateBody is what the server stores of a rate: the optional keys only when used.
    const rateBody = (r) => {
      const out = { key: r.key || "", name: r.name, amount: r.amount, free_over: r.free_over, days_min: r.days_min, days_max: r.days_max };
      if (r.kind !== "flat") { out.kind = r.kind; out.bands = r.bands.map((b) => ({ from: b.from, to: b.to, price: b.price })); }
      if (r.postcodes.length) out.postcodes = r.postcodes;
      if (r.min_order > 0) out.min_order = r.min_order;
      return out;
    };

    const submit = () => {
      keep();
      for (const r of rates) {
        if (Number.isNaN(r.amount) || Number.isNaN(r.free_over) || Number.isNaN(r.min_order)) { errors.replaceChildren(p("Enter prices like 4.95.", "notice error")); return Promise.resolve(); }
        if (r.bands.some((b) => Number.isNaN(b.from) || Number.isNaN(b.to) || Number.isNaN(b.price))) {
          errors.replaceChildren(p("Enter band limits and prices as plain numbers, like 500 grams or 4.95.", "notice error"));
          return Promise.resolve();
        }
      }
      const body = {
        name: name.value,
        countries: countries.value.split(/[\s,]+/).filter(Boolean).map((c) => c.toUpperCase()),
        rates: rates.map(rateBody),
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
      el("h2", { textContent: "Rates" }),
      p("A rate can be priced by weight or order value in bands. Add local delivery postcode starts (like LS1, LS2) to offer a rate only there, and a minimum order to hide it below that subtotal.", "muted"),
      rateBox, addRate,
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
