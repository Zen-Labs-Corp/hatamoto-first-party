// Shop admin page, Tax tab (owner only): the tax table used when the tax mode
// is "table". The mode and the VAT number switch are settings, shown here and
// changed in Settings. The server validates everything and answers with every
// problem in `errors`; the checks here only save a round trip.
const TaxTab = (() => {
  const MAX_PLACES = 100;
  const MODE_NAMES = { flat: "One rate", table: "Tax table", stripe: "Stripe Tax" };
  const HEADS = ["Country", "Region", "Standard %", "Reduced %", "Zero %", "Shipping taxed", ""];

  const panel = () => $("#panel-tax");
  const named = (node, label) => { node.setAttribute("aria-label", label); return node; };

  async function open() {
    if (!isOwner()) {
      panel().replaceChildren(p("Only the shop owner can see tax.", "muted"));
      return;
    }
    const data = await run(() => api("GET", "/admin/tax"));
    if (data) draw(data);
  }

  // percent text <-> basis points: "5.5" is 550; NaN when it is not a rate from 0 to 100.
  const toBP = (text) => {
    const t = String(text).trim().replace(",", ".");
    if (t === "") return 0;
    if (!/^\d{1,3}(\.\d{1,2})?$/.test(t)) return NaN;
    const bp = Math.round(parseFloat(t) * 100);
    return bp > 10000 ? NaN : bp;
  };
  const fromBP = (bp) => String((bp || 0) / 100);

  function draw(data) {
    const places = (data.places || []).map((x) => ({ ...x }));
    const box = el("div", { className: "table-scroll" });
    const errors = el("div");

    const drawTable = () => {
      const body = el("tbody");
      places.forEach((x, i) => {
        const k = i + 1;
        const country = named(el("input", { type: "text", className: "code", maxLength: 2, value: x.country }), `Place ${k} country`);
        const region = named(el("input", { type: "text", className: "code", maxLength: 6, value: x.region }), `Place ${k} region`);
        const std = named(el("input", { type: "text", className: "pct", value: fromBP(x.standard) }), `Place ${k} standard rate`);
        const red = named(el("input", { type: "text", className: "pct", value: fromBP(x.reduced) }), `Place ${k} reduced rate`);
        const ship = named(el("input", { type: "checkbox", checked: x.shipping_taxed }), `Place ${k} shipping taxed`);
        x.read = () => ({ country: country.value, region: region.value, standard: std.value, reduced: red.value, shipping_taxed: ship.checked });
        body.append(el("tr", {}, cell(country), cell(region), cell(std), cell(red), cell("0"), cell(ship),
          cell(named(button("Remove", () => { keep(); places.splice(i, 1); drawTable(); }), `Remove place ${k}`))));
      });
      box.replaceChildren(...(places.length ? [el("table", { className: "edit" }, el("thead", {}, el("tr", {}, ...HEADS.map((h) => th(h)))), body)] : []));
      add.disabled = places.length >= MAX_PLACES;
    };

    // keep copies what is typed into the row objects before a redraw.
    const keep = () => {
      for (const x of places) {
        if (!x.read) continue;
        const v = x.read();
        Object.assign(x, { country: v.country, region: v.region, standard: toBP(v.standard), reduced: toBP(v.reduced), shipping_taxed: v.shipping_taxed });
      }
    };

    const add = button("Add place", () => {
      keep();
      places.push({ country: "", region: "", standard: 0, reduced: 0, zero: 0, shipping_taxed: true });
      drawTable();
    });

    const submit = async () => {
      keep();
      errors.replaceChildren();
      if (places.some((x) => Number.isNaN(x.standard) || Number.isNaN(x.reduced))) {
        errors.replaceChildren(p("Enter rates like 20 or 5.5, from 0 to 100.", "notice error"));
        return;
      }
      const body = {
        places: places.map((x) => ({
          country: x.country.trim().toUpperCase(), region: x.region.trim().toUpperCase(),
          standard: x.standard, reduced: x.reduced, zero: 0, shipping_taxed: x.shipping_taxed,
        })),
      };
      try {
        await api("POST", "/admin/tax", body);
      } catch (e) {
        const lines = e.data && Array.isArray(e.data.errors) && e.data.errors.length ? e.data.errors : [e.message];
        errors.replaceChildren(...lines.map((l) => p(l, "notice error")));
        return;
      }
      await open();
      say("Tax saved.");
    };

    const out = [
      el("h2", { textContent: "Tax" }),
      p(`Tax mode: ${MODE_NAMES[data.mode] || data.mode}`),
      p(`VAT number field at payment: ${data.tax_id_collection ? "on" : "off"}`),
      p(`Prices ${data.prices_include_tax ? "include" : "do not include"} tax. Change these in Settings.`, "muted"),
    ];
    if (data.mode !== "table") out.push(p("The table below is used only when the tax mode is Tax table.", "muted"));
    if (data.virtual) out.push(p("Copied from your one tax rate; save to keep it.", "notice"));
    out.push(p("One row per country, or per state with a state code like CN. Zero rated goods are never taxed. A state row is used only when the delivery zone asks for the state.", "muted"));
    out.push(box, add, errors, el("div", { className: "row" }, button("Save", submit, { className: "primary" })));
    drawTable();
    panel().replaceChildren(...out);
  }

  return { open };
})();
