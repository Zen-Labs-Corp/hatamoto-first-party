// Shop admin page, Collections tab: the list of collections and, for one, its
// rules or its hand-picked products. The owner edits; an editor sees the same
// screen without inputs or buttons that change anything. A hand-picked
// collection is ordered with Up and Down buttons, and products are added from a
// list of the shop's products. Text is set with textContent or value only.
const CollectionsTab = (() => {
  const LIST_HEADS = ["Collection", "Kind", "Products", "Status", ""];
  const RULE_FIELDS = [["term", "Category or tag"], ["brand", "Brand"], ["price", "Price"], ["on_sale", "On sale"], ["in_stock", "In stock"], ["newest", "Newest"]];
  const SORTS = [["new", "Newest"], ["price_asc", "Price, low to high"], ["price_desc", "Price, high to low"], ["title", "Title"]];
  const DEFAULT_LIMITS = { rules: 12, entries: 500, collections: 100 };

  const panel = () => $("#panel-collections");
  const named = (node, label) => { node.setAttribute("aria-label", label); return node; };
  const plural = (n, word) => `${n} ${word}${n === 1 ? "" : "s"}`;
  const slugify = (text) => text.toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-+|-+$/g, "").slice(0, 80);

  let data = { collections: [], limits: DEFAULT_LIMITS };

  async function load() {
    const res = await run(() => api("GET", "/admin/collections"));
    if (!res) return false;
    data = { collections: res.collections || [], limits: res.limits || DEFAULT_LIMITS };
    return true;
  }

  async function open() {
    if (await load()) list();
  }

  function priceText(r, cur) {
    const lo = r.min > 0 ? plainMoney(r.min, cur) : "";
    const hi = r.max > 0 ? plainMoney(r.max, cur) : "";
    if (lo && hi) return `price ${lo} to ${hi}`;
    if (hi) return `price up to ${hi}`;
    return lo ? `price from ${lo}` : "any price";
  }

  function ruleText(r) {
    switch (r.field) {
      case "term": return `${r.kind} = ${r.slug}`;
      case "brand": return `brand = ${r.value}`;
      case "price": return priceText(r, state.status && state.status.currency);
      case "on_sale": return "on sale";
      case "in_stock": return "in stock";
      case "newest": return `newest ${plural(r.days, "day")}`;
      default: return r.field;
    }
  }

  function summary(c) {
    if (c.builtin) return "built-in";
    if (c.kind === "manual") return `manual (${plural((c.entry_ids || []).length, "product")})`;
    const rules = (c.rules || []).map(ruleText).join("; ") || "every product";
    return `rules (${c.match}): ${rules}`;
  }

  function list() {
    const out = [el("div", { className: "row between" }, el("h2", { textContent: "Collections" }),
      isOwner() ? button("New collection", () => edit(null), { className: "primary" }) : el("span"))];
    const body = el("tbody");
    for (const c of data.collections) {
      const count = c.count == null ? "-" : plural(c.count, "product");
      const what = el("td", {}, c.title);
      what.append(el("br"), el("span", { className: "muted small", textContent: `/${c.slug}` }));
      body.append(labelRow(LIST_HEADS, what, cell(summary(c)), el("td", { className: "num", textContent: count }),
        cell(c.published ? "published" : "draft"),
        cell(named(button(isOwner() && !c.builtin ? "Edit" : "View", () => edit(c)), `${isOwner() && !c.builtin ? "Edit" : "View"} ${c.title}`))));
    }
    out.push(scrolling(el("table", { className: "stack" }, el("thead", {}, el("tr", {}, ...LIST_HEADS.map((h) => th(h, h === "Products" ? "num" : "")))), body)));
    if (!isOwner()) out.push(p("Only the shop owner can change collections.", "muted"));
    panel().replaceChildren(...out);
  }

  // products reads the shop's products for the picker and for names; a failure
  // leaves the ids as names.
  async function products() {
    try {
      return (await api("GET", "/admin/products")).products || [];
    } catch (e) {
      say(e.message, true);
      return [];
    }
  }

  // draftRule is the editable form of a rule: amounts are text until saved.
  function draftRule(r, cur) {
    return {
      field: r.field, kind: r.kind || "", slug: r.slug || "", value: r.value || "", days: r.days || 30,
      min: r.min > 0 ? plainMoney(r.min, cur) : "", max: r.max > 0 ? plainMoney(r.max, cur) : "",
    };
  }

  // ruleOf turns a draft rule into the rule the server takes, or a message.
  function ruleOf(d, cur) {
    switch (d.field) {
      case "term": return { field: "term", kind: d.kind.trim(), slug: d.slug.trim() };
      case "brand": return { field: "brand", value: d.value.trim() };
      case "price": {
        const min = d.min.trim() === "" ? 0 : parseMoney(d.min, cur);
        const max = d.max.trim() === "" ? 0 : parseMoney(d.max, cur);
        if (Number.isNaN(min) || Number.isNaN(max)) return "A price rule takes amounts like 12.50.";
        return { field: "price", min, max };
      }
      case "newest": return { field: "newest", days: Number(d.days) };
      default: return { field: d.field };
    }
  }

  async function edit(c) {
    const owner = isOwner() && !(c && c.builtin);
    const cur = state.status && state.status.currency;
    const limits = data.limits;
    const isNew = c === null;
    const d = {
      id: isNew ? 0 : c.id, was: isNew ? "" : c.updated_at, slug: isNew ? "" : c.slug, title: isNew ? "" : c.title,
      description: isNew ? "" : c.description, kind: isNew ? "rules" : c.kind, match: isNew ? "all" : c.match,
      sort: isNew ? "new" : c.sort, published: isNew ? false : c.published,
      rules: isNew ? [] : (c.rules || []).map((r) => draftRule(r, cur)), entries: isNew ? [] : [...(c.entry_ids || [])],
    };
    let slugTouched = !isNew;
    let known = [];
    if (d.kind === "manual" || owner) known = await products();
    const nameOf = (id) => (known.find((x) => x.id === id) || { name: id }).name;
    const msg = el("span", { className: "stock-warn" });
    msg.setAttribute("role", "alert");
    let focusOn = "";
    let focusFallback = "";
    let focusable = new Map(); // key -> control, rebuilt by every draw
    const box = el("div", { className: "panel-box" });

    function back() { return open(); }

    async function save() {
      msg.textContent = "";
      const rules = [];
      if (d.kind === "rules") {
        for (const r of d.rules) {
          const rule = ruleOf(r, cur);
          if (typeof rule === "string") { msg.textContent = rule; return; }
          rules.push(rule);
        }
      }
      const collection = {
        id: d.id, slug: d.slug.trim(), title: d.title.trim(), description: d.description, kind: d.kind, match: d.match,
        rules, entry_ids: d.kind === "manual" ? d.entries : [], sort: d.kind === "rules" && d.sort === "manual" ? "new" : d.sort,
        published: d.published,
      };
      let res;
      try {
        res = await api("POST", "/admin/collections", { op: "save", was: d.was, collection });
      } catch (e) {
        if (e.status === 409 && e.data && e.data.error === "changed") {
          say("This collection changed elsewhere; showing the saved list.", true);
          await open();
          return;
        }
        msg.textContent = e.message;
        return;
      }
      await open();
      say(res.count == null ? "Collection saved." : `Collection saved. It holds ${plural(res.count, "product")}.`);
    }

    async function remove() {
      try {
        await api("POST", "/admin/collections", { op: "delete", slug: d.slug });
      } catch (e) {
        if (e.status === 409 && e.data && e.data.error === "changed") {
          say("This collection changed elsewhere; showing the saved list.", true);
          await open();
          return;
        }
        msg.textContent = e.message;
        return;
      }
      await open();
      say("Collection deleted.");
    }

    function field(label, control) { return el("div", { className: "row" }, labelled(label, control)); }

    function details() {
      if (!owner) {
        const dl = el("dl", { className: "fields" });
        const add = (k, v) => dl.append(el("dt", { textContent: k }), el("dd", { textContent: v }));
        add("Title", d.title);
        add("Slug", `/${d.slug}`);
        if (d.description) add("Description", d.description);
        add("Status", d.published ? "published" : "draft");
        add("Kind", summary(c));
        return dl;
      }
      const title = named(el("input", { type: "text", value: d.title, maxLength: 120 }), "Collection title");
      title.addEventListener("input", () => {
        d.title = title.value;
        if (!slugTouched) { d.slug = slugify(d.title); slug.value = d.slug; }
      });
      const slug = named(el("input", { type: "text", className: "code slug", value: d.slug, maxLength: 80 }), "Collection slug");
      slug.addEventListener("input", () => { slugTouched = true; d.slug = slug.value; });
      const desc = named(el("textarea", { rows: 3, value: d.description, maxLength: 1000 }), "Collection description");
      desc.addEventListener("input", () => { d.description = desc.value; });
      const pub = named(el("input", { type: "checkbox", checked: d.published }), "Published");
      pub.addEventListener("change", () => { d.published = pub.checked; });
      const kind = named(select([["rules", "By rules"], ["manual", "Hand-picked"]], d.kind), "Kind");
      kind.addEventListener("change", () => { d.kind = kind.value; if (d.kind === "rules" && d.sort === "manual") d.sort = "new"; draw(); });
      const sorts = d.kind === "manual" ? [["manual", "Collection order"], ...SORTS] : SORTS;
      const sort = named(select(sorts, d.sort), "Default sort");
      sort.addEventListener("change", () => { d.sort = sort.value; });
      const rows = [field("Title", title), field("Slug", slug), field("Description", desc),
        el("div", { className: "row" }, labelled("Published", pub)), field("Kind", kind)];
      if (d.kind === "rules") {
        const match = named(select([["all", "all of these rules"], ["any", "any of these rules"]], d.match), "Match");
        match.addEventListener("change", () => { d.match = match.value; });
        rows.push(field("A product belongs when it matches", match));
      }
      rows.push(field("Default sort", sort));
      return el("div", {}, ...rows);
    }

    function ruleRow(r, i) {
      const heads = ["Rule", "Value", ""];
      const n = i + 1;
      const kind = named(select(RULE_FIELDS, r.field), `Rule ${n} field`);
      focusable.set(`rule:${i}`, kind);
      kind.addEventListener("change", () => { r.field = kind.value; draw(); });
      const inputs = [];
      const bind = (node, key) => { node.addEventListener("input", () => { r[key] = node.value; }); return node; };
      if (r.field === "term") {
        inputs.push(bind(named(el("input", { type: "text", className: "code", value: r.kind, placeholder: "category", maxLength: 100 }), `Rule ${n} term kind`), "kind"),
          bind(named(el("input", { type: "text", className: "code", value: r.slug, placeholder: "knitwear", maxLength: 100 }), `Rule ${n} term slug`), "slug"));
      } else if (r.field === "brand") {
        inputs.push(bind(named(el("input", { type: "text", value: r.value, maxLength: 80 }), `Rule ${n} brand`), "value"));
      } else if (r.field === "price") {
        inputs.push(bind(named(el("input", { type: "text", className: "money", value: r.min, placeholder: "from" }), `Rule ${n} lowest price`), "min"),
          bind(named(el("input", { type: "text", className: "money", value: r.max, placeholder: "up to" }), `Rule ${n} highest price`), "max"));
      } else if (r.field === "newest") {
        inputs.push(bind(named(el("input", { type: "number", min: 1, max: 365, step: 1, value: String(r.days) }), `Rule ${n} days`), "days"), " days");
      } else inputs.push(el("span", { className: "muted", textContent: "no value" }));
      const drop = named(button("Remove", () => { d.rules.splice(i, 1); draw(); }), `Remove rule ${n}`);
      return labelRow(heads, cell(kind), cell(...inputs), cell(drop));
    }

    function rulesBox() {
      const out = [el("h3", { textContent: "Rules" })];
      if (!owner) {
        const items = d.rules.map((r) => el("li", { textContent: ruleText(ruleOf(r, cur)) }));
        out.push(items.length ? el("ul", {}, ...items) : p("No rules: every product.", "muted"));
        return out;
      }
      if (!d.rules.length) out.push(p("No rules: every product belongs.", "muted"));
      else {
        out.push(scrolling(el("table", { className: "stack edit" }, el("thead", {}, el("tr", {}, th("Rule"), th("Value"), th(""))),
          el("tbody", {}, ...d.rules.map(ruleRow)))));
      }
      const full = d.rules.length >= limits.rules;
      out.push(el("div", { className: "row" }, named(button("Add rule", () => {
        d.rules.push(draftRule({ field: "term" }, cur));
        focusOn = `rule:${d.rules.length - 1}`;
        draw();
      }, { disabled: full }), "Add rule"), el("span", { className: "muted", textContent: `${d.rules.length} of ${limits.rules} rules` })));
      return out;
    }

    function move(i, by) {
      const j = i + by;
      [d.entries[i], d.entries[j]] = [d.entries[j], d.entries[i]];
      const id = d.entries[j];
      // keep the keyboard on the moved product; at the end of the list the other button is the live one
      focusOn = `${by < 0 ? "up" : "down"}:${id}`;
      focusFallback = `${by < 0 ? "down" : "up"}:${id}`;
      draw();
    }

    function entriesBox() {
      const out = [el("h3", { textContent: "Products" })];
      if (!d.entries.length) out.push(p("No products picked yet.", "muted"));
      const items = d.entries.map((id, i) => {
        const name = nameOf(id);
        const kids = [el("span", { textContent: `${i + 1}. ${name}` })];
        const st = (known.find((x) => x.id === id) || {}).status;
        if (st && st !== "published") kids.push(el("span", { className: "badge", textContent: st }));
        if (owner) {
          const up = named(button("Up", () => move(i, -1), { disabled: i === 0 }), `Move ${name} up`);
          const down = named(button("Down", () => move(i, 1), { disabled: i === d.entries.length - 1 }), `Move ${name} down`);
          focusable.set(`up:${id}`, up);
          focusable.set(`down:${id}`, down);
          kids.push(up, down, named(button("Remove", () => { d.entries.splice(i, 1); draw(); }), `Remove ${name}`));
        }
        return el("li", { className: "row" }, ...kids);
      });
      out.push(el("ul", { className: "entries" }, ...items));
      if (owner) {
        const picked = new Set(d.entries);
        const options = known.filter((x) => !picked.has(x.id)).map((x) => [x.id, x.status === "published" ? x.name : `${x.name} (${x.status})`]);
        const pick = named(select(options, options.length ? options[0][0] : ""), "Product to add");
        const full = d.entries.length >= limits.entries;
        out.push(el("div", { className: "row" }, pick, named(button("Add product", () => {
          if (!pick.value) return;
          d.entries.push(pick.value);
          draw();
        }, { disabled: full || !options.length }), "Add product"),
        el("span", { className: "muted", textContent: `${d.entries.length} of ${limits.entries} products` })));
      }
      return out;
    }

    function draw() {
      focusable = new Map();
      const kids = [el("div", { className: "row between" }, el("h2", { textContent: isNew ? "New collection" : d.title || d.slug }),
        named(button("Back to collections", back), "Back to collections")), details()];
      kids.push(...(d.kind === "manual" ? entriesBox() : rulesBox()));
      if (owner) {
        const row = el("div", { className: "row" }, named(button("Save collection", save, { className: "primary" }), "Save collection"));
        if (!isNew) row.append(confirmButton("Delete", "Delete: click again", `Delete ${d.title}? Its page stops showing; products stay.`, remove));
        row.append(msg);
        kids.push(row);
      } else if (c && c.builtin) kids.push(p("The built-in collection holds every published product and cannot be changed.", "muted"));
      else kids.push(p("Only the shop owner can change collections.", "muted"));
      box.replaceChildren(...kids);
      if (focusOn) {
        let target = focusable.get(focusOn);
        if (target && target.disabled) target = focusable.get(focusFallback);
        if (target) target.focus();
        focusOn = "";
        focusFallback = "";
      }
    }
    draw();
    panel().replaceChildren(box);
  }

  return { open, edit };
})();
