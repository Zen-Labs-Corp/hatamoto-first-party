// Shop admin page, Reports tab (owner only): sales, orders, average order, refunds,
// discount codes, gift card balance owed and stock value at cost for a range of
// site-local days, with a bar per day (or per month for a long range) and a CSV download.
const ReportsTab = (() => {
  const RANGES = [["7", "Last 7 days"], ["30", "Last 30 days"], ["90", "Last 90 days"], ["365", "Last 12 months"], ["custom", "Custom"]];
  const DAY_BARS_MAX = 92;
  const CSV_HINT = "Copy it (Ctrl+C) into a spreadsheet. This page cannot download a file here.";

  const panel = () => $("#panel-reports");
  let range = "30";
  let query = {}; // from and to of the report on screen; empty is the last 30 days
  let today = ""; // the site-local date the last reply ended on
  let csvBox = el("div"); // the copy box of a host without downloads opens here

  const dayMs = 86400000;
  const shift = (day, n) => new Date(Date.parse(`${day}T00:00:00Z`) + n * dayMs).toISOString().slice(0, 10);
  const spanDays = (from, to) => Math.round((Date.parse(`${to}T00:00:00Z`) - Date.parse(`${from}T00:00:00Z`)) / dayMs) + 1;

  async function open() {
    range = "30";
    query = {};
    await load();
  }

  async function load() {
    const rep = await run(() => api("GET", "/admin/reports", null, query));
    if (!rep) return;
    if (!query.to) today = rep.to;
    render(rep);
  }

  function pick(value, from, to) {
    range = value;
    if (value === "custom") {
      query = { from: from.value, to: to.value };
    } else if (value === "30") {
      query = {};
    } else {
      query = { from: shift(today, -(Number(value) - 1)), to: today };
    }
    return load();
  }

  function controls(rep) {
    const from = el("input", { type: "date", value: rep.from });
    const to = el("input", { type: "date", value: rep.to });
    from.setAttribute("aria-label", "From");
    to.setAttribute("aria-label", "To");
    const sel = select(RANGES, range, {});
    sel.setAttribute("aria-label", "Range");
    sel.addEventListener("change", () => { if (sel.value !== "custom") pick(sel.value, from, to); else { range = "custom"; render(rep); } });
    const row = el("div", { className: "row" }, labelled("Range", sel));
    if (range === "custom") row.append(" ", labelled("From", from), " ", labelled("To", to), " ", button("Show", () => pick("custom", from, to)));
    row.append(" ", button("Download CSV", () => download(rep)));
    return row;
  }

  // download hands the CSV to the download bridge, or shows it to copy when the host has none.
  async function download(rep) {
    const q = { from: rep.from, to: rep.to };
    if (typeof hatamoto.download === "function") {
      const res = await run(() => hatamoto.download({ path: "/admin/reports.csv", query: q }));
      if (res && res.ok === false) say("The download was refused. Try again.", true);
      return;
    }
    const res = await run(async () => {
      const r = await hatamoto.route("GET", "/admin/reports.csv", null, q);
      if (r.status >= 400) {
        let msg = `HTTP ${r.status}`;
        try { msg = JSON.parse(r.body || "{}").error || msg; } catch { /* not JSON */ }
        throw new Error(msg);
      }
      return r;
    });
    if (!res) return;
    const box = el("textarea", { readOnly: true, rows: 8, value: res.body || "" });
    box.addEventListener("click", () => box.select());
    csvBox.replaceChildren(el("div", { className: "panel-box" }, p(CSV_HINT, "muted"), box));
    say("Report ready to copy.");
  }

  function figure(label, value) {
    return el("div", { className: "figure" }, el("span", { className: "muted", textContent: label }), " ", el("strong", { textContent: value }));
  }

  function bars(rep) {
    const long = spanDays(rep.from, rep.to) > DAY_BARS_MAX;
    const list = long ? rep.months : rep.days;
    const max = Math.max(1, ...list.map((b) => b.sales));
    const box = el("div", { className: "bars" });
    box.setAttribute("role", "img");
    box.setAttribute("aria-label", `Sales per ${long ? "month" : "day"}`);
    for (const b of list) {
      const bar = el("div", { className: "bar", title: `${b.key}: ${money(b.sales, rep.currency)}` });
      bar.setAttribute("aria-label", `${b.key}: ${money(b.sales, rep.currency)}`);
      bar.style.height = `${Math.round((b.sales / max) * 100)}%`;
      box.append(bar);
    }
    return box;
  }

  function table(heads, rows) {
    const body = el("tbody");
    for (const r of rows) body.append(labelRow(heads, ...r.map((v, i) => el("td", { className: i ? "num" : "", textContent: String(v) }))));
    return scrolling(el("table", { className: "stack" }, el("thead", {}, el("tr", {}, ...heads.map((h, i) => th(h, i ? "num" : "")))), body));
  }

  function render(rep) {
    const m = (v) => money(v, rep.currency);
    const label = RANGES.find(([v]) => v === range)[1].toLowerCase();
    csvBox = el("div");
    const out = [el("h2", { textContent: "Reports" }), controls(rep), csvBox];
    out.push(el("div", { className: "figures" },
      figure(`Sales, ${range === "custom" ? `${rep.from} to ${rep.to}` : label}`, m(rep.sales)),
      figure("Orders", String(rep.orders)),
      figure("Average order", m(rep.average)),
      figure("Discounts", m(rep.discounts)),
      figure("Refunds", `${m(rep.refunds.amount)} (${rep.refunds.count})`),
      figure("Net", m(rep.net)),
      figure("Gift card balance owed", m(rep.gift_card_owed))));
    if (rep.other_currency_orders > 0) out.push(p(`${rep.other_currency_orders} orders in another currency are not counted.`, "muted"));
    out.push(bars(rep));
    out.push(el("h3", { textContent: "Top products" }));
    out.push(rep.top_products.length ? table(["Product", "Sold", "Sales"], rep.top_products.map((t) => [t.name, t.qty, m(t.sales)])) : p("No sales in this range.", "muted"));
    out.push(el("h3", { textContent: "Discount codes used" }));
    out.push(rep.codes.length ? table(["Code", "Orders", "Discount"], rep.codes.map((c) => [c.code, c.uses, m(c.discount)])) : p("No codes used in this range.", "muted"));
    out.push(el("h3", { textContent: "Stock value at cost" }));
    out.push(p(m(rep.stock_value.value) + (rep.stock_value.missing_cost > 0 ? ` (${rep.stock_value.missing_cost} variants have no cost)` : ""), ""));
    out.push(p(rep.tz_fallback ? "This Hatamoto does not share the site time zone yet, so days are in UTC." : `Days follow the site time zone (${rep.time_zone}).`, "muted"));
    panel().replaceChildren(...out);
  }

  return { open };
})();
