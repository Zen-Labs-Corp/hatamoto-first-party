// Shop admin page, Customers tab: one row per email address, built from the
// orders. The owner can export one person's data (JSON and CSV in boxes to
// copy) and erase it (the same anonymising retention does, typed confirm).
// The address of an export or erase travels in the request body, never in a
// query. Only the search box of the list is a query.
const CustomersTab = (() => {
  const HEADS = ["Email", "Orders", "Spent", "Last order", "Consent"];
  const OWNER_HEAD = "Actions"; // the Export and Erase column, owner only
  const NO_FLAGS = "none recorded";
  const panel = () => $("#panel-customers");
  let query = "";
  let extraBox = el("div"); // export and erase forms open here

  async function open(q = "") {
    query = q;
    const data = await run(() => api("GET", "/admin/customers", null, q ? { q } : undefined));
    if (!data) return;
    const search = el("input", { type: "text", className: "wide", maxLength: 100, value: q });
    const go = () => open(search.value.trim());
    const form = el("div", { className: "row" }, labelled("Search email", search), button("Search", go, { className: "primary" }));
    const body = el("tbody");
    const rows = data.rows || [];
    const out = [form];
    if (!rows.length) out.push(p("No customers yet.", "muted"));
    else {
      fill(body, rows);
      out.push(scrolling(el("table", { className: "stack" }, el("thead", {}, el("tr", {}, ...heads().map((h) => th(h, h === "Orders" || h === "Spent" ? "num" : "")))), body)));
      if (data.next) out.push(moreButton(body, data.next));
    }
    extraBox = el("div");
    out.push(extraBox);
    panel().replaceChildren(...out);
  }

  const heads = () => (isOwner() ? [...HEADS, OWNER_HEAD] : HEADS);

  function fill(body, rows) {
    for (const r of rows) body.append(row(r));
  }

  function named(text, email, onClick) {
    const b = button(text, onClick);
    b.setAttribute("aria-label", `${text} ${email}`);
    return b;
  }

  function row(r) {
    const first = el("td", { className: "order-cell" }, el("span", { textContent: r.email }));
    const flags = (r.flags || []).length ? r.flags.join(", ") : NO_FLAGS;
    const tr = labelRow(heads(), first, el("td", { className: "num", textContent: String(r.orders) }),
      el("td", { className: "num", textContent: money(r.spent, r.currency) }), cell(when(r.last_order)), cell(flags));
    if (isOwner()) {
      const actions = el("td", {}, named("Export", r.email, () => exportOne(r.email)), " ", named("Erase", r.email, () => eraseForm(r.email)));
      actions.setAttribute("data-label", OWNER_HEAD);
      tr.append(actions);
    }
    return tr;
  }

  function moreButton(body, next) {
    const b = button("More", async () => {
      const data = await run(() => api("GET", "/admin/customers", null, { ...(query ? { q: query } : {}), page: String(next) }));
      if (!data) return;
      fill(body, data.rows || []);
      if (data.next) next = data.next;
      else b.hidden = true;
    });
    return b;
  }

  async function exportOne(email) {
    const res = await run(() => api("POST", "/admin/customers/export", { email }));
    if (!res) return;
    const json = JSON.stringify({ customer: res.customer, orders: res.orders, notes: res.notes }, null, 2);
    extraBox.replaceChildren(el("div", { className: "panel-box" },
      p(`Data of ${email}. Copy each box (Ctrl+C); the page cannot download a file.`, "muted"),
      el("div", {}, labelled("JSON", copyField(json))),
      el("div", {}, labelled("CSV", copyField(res.csv || "")))));
    say("Export ready to copy.");
  }

  // eraseForm asks for the address again before anything is anonymised.
  function eraseForm(email) {
    const typed = el("input", { type: "text", className: "wide", autocomplete: "off" });
    const act = confirmButton("Erase", "Erase now", "Click Erase now to anonymise every order of this address. It cannot be undone.", async () => {
      if (typed.value.trim().toLowerCase() !== email.toLowerCase()) { say("Type the email address exactly to confirm.", true); return; }
      const res = await run(() => api("POST", "/admin/customers/erase", { email, confirm: typed.value.trim() }));
      if (!res) return;
      await open(query);
      say(`Erased ${res.count} ${res.count === 1 ? "order" : "orders"}.`);
    });
    extraBox.replaceChildren(el("div", { className: "panel-box" },
      p(`Erase ${email}: every order of this address is anonymised now, as the retention job does.`),
      el("div", {}, labelled("Type the email to confirm", typed)), act));
  }

  return { open };
})();
