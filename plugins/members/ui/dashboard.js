// Dashboard tab (owner only): the headline numbers, the 12-week bars, signups
// per post, email opens and where members came from. Loaded before app.js; it
// gets the page's helpers through mount(). Text is set with textContent, the
// chart is built with SVG attributes, never as markup or inline style. The
// money formats mirror the plugin's own tables of zero- and three-decimal
// currencies.
(function (root) {
  const ZERO_DECIMAL = ["BIF", "CLP", "DJF", "GNF", "JPY", "KMF", "KRW", "MGA", "PYG", "RWF", "UGX", "VND", "VUV", "XAF", "XOF", "XPF"];
  const THREE_DECIMAL = ["BHD", "JOD", "KWD", "OMR", "TND"];
  const SVG_NS = "http://www.w3.org/2000/svg";
  const BAR_STEP = 10;
  const BAR_WIDTH = 8;
  const CHART_HEIGHT = 100;
  const SOURCE_NOTE = "Page traffic lives in Analytics.";
  const SOURCE_NAMES = { newsletter: "other newsletters", shared: "shared links", added: "added by you", "on-site": "on-site forms" };

  const STR = {
    empty: "No members yet.", chart: "Members, last 12 weeks (dark part = paid)", emails: "Emails",
    post: "Post", signups: "Signups", paid: "Paid", opens: "Opens", issue: "Issue", sent: "Sent", opened: "Opened", clicked: "Clicked",
    noPosts: "No posts with signups yet.", noChart: "The chart fills in from the first daily snapshot.",
  };

  // ---- Pure helpers (also run by node)

  function fmtInt(n) { return new Intl.NumberFormat("en").format(Number(n) || 0); }

  // fmtSigned is "+214" or "-3"; null and undefined give "".
  function fmtSigned(n) {
    if (n === null || n === undefined) return "";
    return `${n < 0 ? "-" : "+"}${fmtInt(Math.abs(n))}`;
  }

  // fmtPct is one decimal at most ("1.9%", "61%"); null gives "-".
  function fmtPct(p) {
    if (p === null || p === undefined) return "-";
    return `${Number(Number(p).toFixed(1))}%`;
  }

  function fmtSignedPct(p) {
    if (p === null || p === undefined) return "";
    return `${p < 0 ? "-" : "+"}${fmtPct(Math.abs(p))}`;
  }

  function decimals(cur) {
    const c = String(cur || "").toUpperCase();
    if (ZERO_DECIMAL.includes(c)) return 0;
    if (THREE_DECIMAL.includes(c)) return 3;
    return 2;
  }

  // fmtMoney shows minor units as "EUR 8,940": whole units, with the places
  // of the currency only when there is a remainder.
  function fmtMoney(minor, cur) {
    const d = decimals(cur);
    const unit = 10 ** d;
    const n = Number(minor) || 0;
    const places = n % unit === 0 ? 0 : d;
    const text = new Intl.NumberFormat("en", { minimumFractionDigits: places, maximumFractionDigits: places }).format(n / unit);
    return `${String(cur || "").toUpperCase()} ${text}`.trim();
  }

  // headline is the five lines above the chart.
  function headline(ins) {
    ins = ins || {};
    const first = (ins.mrr || [])[0];
    const mrr = first ? `${fmtMoney(first.minor, first.currency)} MRR` : "0 MRR";
    const mrrParts = [mrr, fmtSignedPct(ins.mrr_change_pct)];
    if (first && first.estimated) mrrParts.push("estimated");
    const members = [`${fmtInt(ins.members)} members`, fmtSigned(ins.members_30d) && `${fmtSigned(ins.members_30d)} in 30 d`];
    const churn = ins.churn_pct === null || ins.churn_pct === undefined
      ? "- monthly churn (history begins at install)"
      : `${fmtPct(ins.churn_pct)} monthly churn`;
    return [
      members.filter(Boolean).join(" "),
      [`${fmtInt(ins.paid)} paid`, fmtSigned(ins.paid_delta)].filter(Boolean).join(" "),
      mrrParts.filter(Boolean).join(" "),
      churn,
      `${fmtPct(ins.free_to_paid_pct)} free to paid, 90 days`,
    ];
  }

  // otherCurrencies are the MRR lines after the first currency.
  function otherCurrencies(ins) {
    return ((ins && ins.mrr) || []).slice(1).map((r) => `${fmtMoney(r.minor, r.currency)} MRR, not converted${r.estimated ? " (estimated)" : ""}`);
  }

  // sourcesLine is the sentence under the posts, for both modes of the server.
  function sourcesLine(src) {
    const list = ((src && src.sources) || []).filter((s) => s.n > 0);
    if (!list.length) return `Signup sources: none yet. ${SOURCE_NOTE}`;
    const parts = list.map((s) => `${SOURCE_NAMES[s.key] || s.key} ${Math.round(s.pct)}%`);
    return `Signup sources: ${parts.join(", ")}. ${SOURCE_NOTE}`;
  }

  // bars scales the weekly rows to 0..100: h is the whole bar, hPaid its dark part.
  function bars(weeks) {
    const list = weeks || [];
    const max = Math.max(0, ...list.map((w) => w.members || 0));
    const scale = (v) => (max === 0 ? 0 : Math.round(((v || 0) / max) * CHART_HEIGHT));
    return list.map((w, i) => ({ x: i * BAR_STEP, h: scale(w.members), hPaid: Math.min(scale(w.paid), scale(w.members)) }));
  }

  // hasBars is false until some week has members, so the chart can say why it is empty.
  function hasBars(weeks) { return (weeks || []).some((w) => (w.members || 0) > 0); }

  const helpers = { hasBars, fmtInt, fmtSigned, fmtPct, fmtMoney, headline, otherCurrencies, sourcesLine, bars };

  function mount(panel, deps) {
    const { api, el, run } = deps;
    const svg = (tag, attrs) => {
      const node = document.createElementNS(SVG_NS, tag);
      for (const [k, v] of Object.entries(attrs)) node.setAttribute(k, String(v));
      return node;
    };
    const text = (t, className = "") => el("p", { textContent: t, className });
    const table = (heads, rows) => {
      const body = el("tbody");
      for (const cells of rows) body.append(el("tr", {}, ...cells.map((c, i) => el("td", { textContent: c, className: i ? "num" : "" }))));
      return el("div", { className: "table-scroll" }, el("table", {}, el("thead", {}, el("tr", {}, ...heads.map((h, i) => el("th", { textContent: h, className: i ? "num" : "" })))), body));
    };

    function chart(weeks) {
      const list = bars(weeks);
      const box = svg("svg", { viewBox: `0 0 ${Math.max(1, list.length) * BAR_STEP} ${CHART_HEIGHT}`, class: "bars", role: "img", preserveAspectRatio: "none" });
      for (const b of list) {
        box.append(svg("rect", { x: b.x, y: CHART_HEIGHT - b.h, width: BAR_WIDTH, height: b.h, class: "bar" }));
        box.append(svg("rect", { x: b.x, y: CHART_HEIGHT - b.hPaid, width: BAR_WIDTH, height: b.hPaid, class: "bar-paid" }));
      }
      return box;
    }

    async function load() {
      const got = await run(() => Promise.all([api("GET", "/admin/insights"), api("GET", "/admin/insights", null, { view: "posts" }), api("GET", "/admin/insights", null, { view: "sources" })]));
      if (!got) return;
      const [ins, posts, src] = got;
      if (!ins.members) { panel.replaceChildren(text(STR.empty, "muted")); return; }
      const lines = headline(ins);
      const out = [
        el("div", { className: "headline" }, ...lines.map((l) => el("span", { textContent: l, className: "stat" }))),
        ...otherCurrencies(ins).map((l) => text(l, "muted")),
        el("h2", { textContent: STR.chart }), hasBars(ins.weeks) ? chart(ins.weeks) : text(STR.noChart, "muted"),
      ];
      const rows = (posts.posts || []).map((p) => [p.title || p.path, fmtInt(p.signups), fmtInt(p.paid), fmtPct(p.opens_pct)]);
      out.push(rows.length ? table([STR.post, STR.signups, STR.paid, STR.opens], rows) : text(STR.noPosts, "muted"));
      const issues = (posts.issues || []).map((i) => [i.title, fmtInt(i.sent), fmtInt(i.opened), fmtInt(i.clicked)]);
      if (issues.length) out.push(el("h2", { textContent: STR.emails }), table([STR.issue, STR.sent, STR.opened, STR.clicked], issues));
      out.push(text(sourcesLine(src), "muted"));
      panel.replaceChildren(...out);
    }

    return load();
  }

  root.membersDashboard = { mount, ...helpers };
  if (typeof module !== "undefined") module.exports = helpers;
})(typeof window !== "undefined" ? window : globalThis);
