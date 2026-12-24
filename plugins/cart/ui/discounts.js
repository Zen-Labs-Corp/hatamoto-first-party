// Shop admin page, Discounts tab: discount codes and automatic offers, owner
// only. The list shows what each one does and how often it was used; the form
// creates or edits one. Percentages and amounts are typed as text and turned
// into basis points and minor units without floating point. Dates are UTC
// until the shop's own time zone is reachable. Text is set with textContent or
// value only.
const DiscountsTab = (() => {
  const LIST_HEADS = ["Discount", "Type and value", "Applies to", "Minimum", "Limits", "Dates (UTC)", "Status", "Used", ""];
  const TYPES = [["percent", "Percent off"], ["fixed", "Amount off"], ["free_shipping", "Free delivery"]];
  const SCOPES = [["order", "Whole order"], ["products", "Products"], ["collections", "Collections"]];
  const ACCESS = [["", "Anyone"], ["members", "Members"], ["paid", "Paid members"]];
  const PERCENT_RE = /^(\d{1,3})(?:\.(\d{1,2}))?$/;
  const LOCAL_RE = /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}$/;

  const panel = () => $("#panel-discounts");
  const named = (node, label) => { node.setAttribute("aria-label", label); return node; };
  const plural = (n, word) => `${n} ${word}${n === 1 ? "" : "s"}`;

  let data = { discounts: [], collections: [], currency: "" };

  async function load() {
    const res = await run(() => api("GET", "/admin/discounts"));
    if (!res) return false;
    data = { discounts: res.discounts || [], collections: res.collections || [], currency: res.currency || "" };
    return true;
  }

  async function open() {
    if (await load()) list();
  }

  // parsePercentBP turns "12.5" into 1250 basis points; NaN when it is not a
  // percentage of 0.01 to 100. Strings only, no floats.
  function parsePercentBP(text) {
    const m = PERCENT_RE.exec(String(text).trim().replace(",", "."));
    if (!m) return NaN;
    const bp = Number(m[1]) * 100 + Number(((m[2] || "") + "00").slice(0, 2));
    return bp >= 1 && bp <= 10000 ? bp : NaN;
  }

  // percentText is basis points as typed text: 1250 -> "12.5", 1000 -> "10".
  function percentText(bp) {
    const frac = String(bp % 100).padStart(2, "0").replace(/0$/, "");
    return `${Math.floor(bp / 100)}${bp % 100 ? `.${frac}` : ""}`;
  }

  // localToUTC turns a datetime-local value ("2026-12-20T09:00") into an RFC 3339 UTC time; "" stays "".
  function localToUTC(text) {
    return text === "" ? "" : `${text}:00Z`;
  }

  // utcToLocal is the datetime-local value of a server time, read as UTC.
  function utcToLocal(iso) {
    if (!iso) return "";
    const d = new Date(iso);
    return Number.isNaN(d.getTime()) ? "" : d.toISOString().slice(0, 16);
  }

  function valueText(d, cur) {
    if (d.type === "percent") return `${percentText(d.value)}%`;
    if (d.type === "fixed") return money(d.value, cur);
    return "Free delivery";
  }

  function scopeText(d) {
    if (d.scope === "products") return plural((d.scope_ids || []).length, "product");
    if (d.scope === "collections") {
      return (d.scope_ids || []).map((id) => (data.collections.find((c) => String(c.id) === id) || { title: `#${id}` }).title).join(", ");
    }
    return "Whole order";
  }

  function minimumText(d, cur) {
    const parts = [];
    if (d.min_spend > 0) parts.push(`spend ${money(d.min_spend, cur)}`);
    if (d.min_qty > 0) parts.push(plural(d.min_qty, "item"));
    return parts.join(", ") || "none";
  }

  function limitsText(d) {
    const parts = [];
    if (d.max_uses > 0) parts.push(`${d.used + d.held} of ${d.max_uses} uses`);
    if (d.once_per_email) parts.push("once per email");
    if (d.access_level || (d.access_tiers || []).length) parts.push(`Members: ${membersText(d)}`);
    return parts.join(", ") || "none";
  }

  // membersText is who may use the discount: "anyone", or the level and tiers.
  function membersText(d) {
    const parts = [];
    if (d.access_level) parts.push(`level ${d.access_level}`);
    if ((d.access_tiers || []).length) parts.push(`tiers ${d.access_tiers.join(", ")}`);
    return parts.join(" / ") || "anyone";
  }

  function datesText(d) {
    const from = d.starts_at ? when(d.starts_at) : "";
    const to = d.ends_at ? when(d.ends_at) : "";
    if (from && to) return `${from} to ${to}`;
    if (from) return `from ${from}`;
    return to ? `until ${to}` : "always";
  }

  function usedText(d, cur) {
    const parts = [`Used ${plural(d.used, "time")}`];
    if (d.held > 0) parts.push(`${d.held} in checkout`);
    parts.push(`${money(d.amount_off, cur)} off`);
    return parts.join(" · ");
  }

  function list() {
    const cur = data.currency;
    const out = [el("div", { className: "row between" }, el("h2", { textContent: "Discounts" }),
      button("New discount", () => edit(null), { className: "primary" }))];
    if (!data.discounts.length) out.push(p("No discounts yet. A code is typed in the cart; an offer with no code applies by itself.", "muted"));
    const body = el("tbody");
    for (const d of data.discounts) {
      const name = d.code ? d.code : `Automatic: ${d.title}`;
      const what = el("td", {}, name);
      if (d.code && d.title) what.append(el("br"), el("span", { className: "muted small", textContent: d.title }));
      body.append(labelRow(LIST_HEADS, what, cell(valueText(d, cur)), cell(scopeText(d)), cell(minimumText(d, cur)), cell(limitsText(d)),
        cell(datesText(d)), cell(d.active ? "on" : "off"), cell(usedText(d, cur)),
        cell(named(button("Edit", () => edit(d)), `Edit ${name}`))));
    }
    if (data.discounts.length) {
      out.push(scrolling(el("table", { className: "stack" }, el("thead", {}, el("tr", {}, ...LIST_HEADS.map((h) => th(h)))), body)));
    }
    panel().replaceChildren(...out);
  }

  function edit(d) {
    const cur = data.currency;
    const isNew = d === null;
    const f = {
      id: isNew ? 0 : d.id, was: isNew ? "" : d.updated_at, code: isNew ? "" : d.code || "", title: isNew ? "" : d.title,
      type: isNew ? "percent" : d.type,
      value: isNew ? "" : d.type === "percent" ? percentText(d.value) : d.type === "fixed" ? plainMoney(d.value, cur) : "",
      scope: isNew ? "order" : d.scope, ids: isNew ? [] : [...(d.scope_ids || [])],
      minSpend: isNew || !d.min_spend ? "" : plainMoney(d.min_spend, cur), minQty: isNew || !d.min_qty ? "" : String(d.min_qty),
      maxUses: isNew || !d.max_uses ? "" : String(d.max_uses), once: isNew ? false : d.once_per_email,
      access: isNew ? "" : d.access_level || "", tiers: isNew ? "" : (d.access_tiers || []).join(", "),
      starts: isNew ? "" : utcToLocal(d.starts_at), ends: isNew ? "" : utcToLocal(d.ends_at), active: isNew ? true : d.active,
    };
    const msg = el("span", { className: "stock-warn" });
    msg.setAttribute("role", "alert");
    const box = el("div", { className: "panel-box" });

    function discount() {
      const out = { id: f.id, code: f.code.trim(), title: f.title.trim(), type: f.type, scope: f.type === "free_shipping" ? "order" : f.scope };
      if (f.type === "percent") out.value = parsePercentBP(f.value);
      else if (f.type === "fixed") out.value = parseMoney(f.value, cur);
      else out.value = 0;
      if (Number.isNaN(out.value)) return f.type === "percent" ? "A percentage is like 10 or 12.5." : "Enter an amount like 5.00.";
      out.scope_ids = out.scope === "order" ? [] : out.scope === "products" ? f.ids.map((s) => s.trim()).filter(Boolean) : f.ids;
      out.min_spend = f.minSpend.trim() === "" ? 0 : parseMoney(f.minSpend, cur);
      if (Number.isNaN(out.min_spend)) return "The minimum spend is an amount like 50.00.";
      out.min_qty = f.minQty.trim() === "" ? 0 : Number(f.minQty);
      out.max_uses = f.maxUses.trim() === "" ? 0 : Number(f.maxUses);
      if (!Number.isInteger(out.min_qty) || !Number.isInteger(out.max_uses)) return "Quantities and uses are whole numbers.";
      for (const [key, text, label] of [["starts_at", f.starts, "start"], ["ends_at", f.ends, "end"]]) {
        if (text !== "" && !LOCAL_RE.test(text)) return `Enter the ${label} date and time.`;
        out[key] = localToUTC(text);
      }
      out.access_level = f.access;
      out.access_tiers = f.tiers.split(",").map((s) => s.trim()).filter(Boolean);
      out.once_per_email = f.once && out.code !== "";
      out.active = f.active;
      return out;
    }

    async function save() {
      msg.textContent = "";
      const discountBody = discount();
      if (typeof discountBody === "string") { msg.textContent = discountBody; return; }
      try {
        await api("POST", "/admin/discounts", { action: "save", discount: discountBody, updated_at: f.was });
      } catch (e) {
        if (e.status === 409 && /reload/.test(e.message)) {
          say(e.message, true);
          await open();
          return;
        }
        msg.textContent = e.message;
        return;
      }
      await open();
      say("Discount saved.");
    }

    async function remove() {
      try {
        await api("POST", "/admin/discounts", { action: "delete", discount: { id: f.id } });
      } catch (e) {
        msg.textContent = e.message;
        return;
      }
      await open();
      say("Discount deleted.");
    }

    function field(label, control) { return el("div", { className: "row" }, labelled(label, control)); }
    function bound(label, node, key, event = "input") {
      node.addEventListener(event, () => { f[key] = node.type === "checkbox" ? node.checked : node.value; });
      return named(node, label);
    }

    function draw() {
      const code = named(el("input", { type: "text", className: "code", value: f.code, maxLength: 32 }), "Code");
      const once = bound("Once per email", el("input", { type: "checkbox", checked: f.once, disabled: f.code.trim() === "" }), "once", "change");
      code.addEventListener("input", () => { f.code = code.value; once.disabled = f.code.trim() === ""; if (once.disabled) { once.checked = false; f.once = false; } });
      const title = bound("Title", el("input", { type: "text", value: f.title, maxLength: 80 }), "title");
      const type = named(select(TYPES, f.type), "Type");
      type.addEventListener("change", () => { f.type = type.value; draw(); });
      const rows = [field("Code (empty = automatic offer)", code), field("Title", title), field("Type", type)];
      if (f.type !== "free_shipping") {
        rows.push(field(f.type === "percent" ? "Percent off" : "Amount off", bound("Value", el("input", { type: "text", className: "money", value: f.value }), "value")));
        const scope = named(select(SCOPES, f.scope), "Applies to");
        scope.addEventListener("change", () => { f.scope = scope.value; f.ids = []; draw(); });
        rows.push(field("Applies to", scope));
        if (f.scope === "products") {
          const ids = named(el("textarea", { rows: 4, value: f.ids.join("\n"), placeholder: "one product id per line" }), "Product ids");
          ids.addEventListener("input", () => { f.ids = ids.value.split("\n"); });
          rows.push(field("Product ids", ids));
        } else if (f.scope === "collections") {
          if (!data.collections.length) rows.push(p("There are no collections yet.", "muted"));
          for (const c of data.collections) {
            const id = String(c.id);
            const tick = named(el("input", { type: "checkbox", checked: f.ids.includes(id) }), `Collection ${c.title}`);
            tick.addEventListener("change", () => { f.ids = f.ids.filter((x) => x !== id); if (tick.checked) f.ids.push(id); });
            rows.push(el("div", { className: "row" }, labelled(c.title, tick)));
          }
        }
      }
      rows.push(field("Minimum spend", bound("Minimum spend", el("input", { type: "text", className: "money", value: f.minSpend }), "minSpend")),
        field("Minimum quantity", bound("Minimum quantity", el("input", { type: "number", min: 0, max: 9999, step: 1, value: f.minQty }), "minQty")),
        field("Total uses (empty = no limit)", bound("Total uses", el("input", { type: "number", min: 0, max: 1000000, step: 1, value: f.maxUses }), "maxUses")),
        el("div", { className: "row" }, labelled("Once per email", once)),
        field("Members", bound("Members", select(ACCESS, f.access), "access", "change")),
        field("Tiers (optional, comma-separated slugs)", bound("Tiers (optional)", el("input", { type: "text", value: f.tiers }), "tiers")),
        field("Starts (UTC)", bound("Starts (UTC)", el("input", { type: "datetime-local", value: f.starts }), "starts")),
        field("Ends (UTC)", bound("Ends (UTC)", el("input", { type: "datetime-local", value: f.ends }), "ends")),
        el("div", { className: "row" }, labelled("Active", bound("Active", el("input", { type: "checkbox", checked: f.active }), "active", "change"))));
      const row = el("div", { className: "row" }, named(button("Save discount", save, { className: "primary" }), "Save discount"));
      if (!isNew) row.append(confirmButton("Delete", "Delete: click again", `Delete ${d.code || d.title}? Only a discount no order used can go.`, remove));
      row.append(msg);
      box.replaceChildren(el("div", { className: "row between" }, el("h2", { textContent: isNew ? "New discount" : d.code || d.title }),
        named(button("Back to discounts", open), "Back to discounts")), ...rows, row);
    }
    draw();
    panel().replaceChildren(box);
  }

  return { open, edit, parsePercentBP };
})();
