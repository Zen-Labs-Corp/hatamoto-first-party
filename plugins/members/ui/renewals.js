// Renewals tab (owner only): how many plans end soon, who they are and what
// the year's dues add up to. Loaded before app.js; it gets the page's helpers
// through mount(). Text is set with textContent, never as markup. The money
// format is the Dashboard's.
(function (root) {
  const STR = {
    empty: "No plans end soon.", member: "Member", type: "Type", ends: "Ends", paysBy: "Pays by", state: "State",
    dues: "Dues this year by type", noDues: "No invoice has been paid this year.",
    exportCsv: "Export CSV", csvHint: "The frame cannot download. Select the address, copy it and open it in a new tab.",
  };
  const ZERO_DECIMAL = ["BIF", "CLP", "DJF", "GNF", "JPY", "KMF", "KRW", "MGA", "PYG", "RWF", "UGX", "VND", "VUV", "XAF", "XOF", "XPF"];
  const THREE_DECIMAL = ["BHD", "JOD", "KWD", "OMR", "TND"];

  // ---- Pure helpers (also run by node)

  function fmtInt(n) { return new Intl.NumberFormat("en").format(Number(n) || 0); }

  function fmtMoney(minor, cur) {
    const c = String(cur || "").toUpperCase();
    const d = ZERO_DECIMAL.includes(c) ? 0 : THREE_DECIMAL.includes(c) ? 3 : 2;
    const unit = 10 ** d;
    const n = Number(minor) || 0;
    const places = n % unit === 0 ? 0 : d;
    return `${c} ${new Intl.NumberFormat("en", { minimumFractionDigits: places, maximumFractionDigits: places }).format(n / unit)}`.trim();
  }

  // summary is the line above the table.
  function summary(counts) {
    const c = counts || {};
    return `${fmtInt(c.due_30)} due in 30 days · ${fmtInt(c.due_60)} due in 60 days · ${fmtInt(c.due_90)} due in 90 days · ${fmtInt(c.grace)} in grace · ${fmtInt(c.lapsed_year)} lapsed this year`;
  }

  // stateLabel is "grace, 3 days left" for a plan in its grace.
  function stateLabel(row) {
    const left = Number(row.grace_days_left) || 0;
    if (row.state !== "grace" || !left) return row.state || "";
    return `grace, ${left} ${left === 1 ? "day" : "days"} left`;
  }

  function rowCells(row) {
    return [row.label || "", row.tier || "", row.ends || "", row.pays_by || "", stateLabel(row)];
  }

  function duesCells(list) {
    return (list || []).map((d) => [d.tier || "", fmtMoney(d.amount, d.currency)]);
  }

  const helpers = { fmtInt, fmtMoney, summary, stateLabel, rowCells, duesCells };

  function mount(panel, deps) {
    const { api, el, run, copyField, csvPath } = deps;
    const text = (t, className = "") => el("p", { textContent: t, className });
    const table = (heads, rows) => {
      const body = el("tbody");
      for (const cells of rows) body.append(el("tr", {}, ...cells.map((c) => el("td", { textContent: c }))));
      return el("div", { className: "table-scroll" }, el("table", {}, el("thead", {}, el("tr", {}, ...heads.map((h) => el("th", { textContent: h })))), body));
    };

    async function load() {
      const data = await run(() => api("GET", "/admin/members", null, { view: "renewals" }));
      if (!data) return;
      const csv = el("span");
      const exportBtn = el("button", { type: "button", textContent: STR.exportCsv });
      exportBtn.addEventListener("click", () => {
        csv.replaceChildren(copyField(csvPath), el("span", { className: "muted", textContent: STR.csvHint }));
      });
      const out = [text(summary(data.counts), "headline"), el("div", { className: "row" }, exportBtn, csv)];
      const rows = (data.rows || []).map(rowCells);
      out.push(rows.length ? table([STR.member, STR.type, STR.ends, STR.paysBy, STR.state], rows) : text(STR.empty, "muted"));
      const dues = duesCells(data.dues);
      out.push(el("h2", { textContent: STR.dues }), dues.length ? table([STR.type, "Paid"], dues) : text(STR.noDues, "muted"));
      panel.replaceChildren(...out);
    }

    return load();
  }

  root.membersRenewals = { mount, ...helpers };
  if (typeof module !== "undefined") module.exports = helpers;
})(typeof window !== "undefined" ? window : globalThis);
