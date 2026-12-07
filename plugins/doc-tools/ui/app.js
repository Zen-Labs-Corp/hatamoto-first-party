// doc-tools Feedback page. It runs in a sandboxed iframe and reaches the plugin
// only through the hatamoto bridge. Text is set with textContent only: a
// reader's comment is untrusted.
const $ = (sel) => document.querySelector(sel);

function el(tag, props = {}, ...kids) {
  const node = Object.assign(document.createElement(tag), props);
  for (const kid of kids) node.append(kid);
  return node;
}

async function api(path) {
  const res = await hatamoto.route("GET", path, null, {});
  let data = {};
  try { data = JSON.parse(res.body || "{}"); } catch { /* not JSON */ }
  if (res.status >= 400) throw new Error(data.error || "The request failed (" + res.status + ").");
  return data;
}

function notice(msg) {
  const n = $("#notice");
  n.textContent = msg;
  n.hidden = !msg;
}

// fmt writes a count with thousands separators: 1284 becomes "1,284".
function fmt(n) {
  return String(Math.trunc(Number(n) || 0)).replace(/\B(?=(\d{3})+(?!\d))/g, ",");
}

function kpiTiles(d) {
  return [
    [fmt(d.votes), "votes"],
    [fmt(d.yes_percent) + "%", "said yes"],
    [fmt(d.comments), "comments"],
    [fmt(d.pages_under_60), "pages under 60%"],
  ];
}

function bar(kind, value, max) {
  return el("span", { className: "vote " + kind },
    el("meter", { min: 0, max, value }),
    el("span", { className: "n", textContent: fmt(value) }));
}

function row(p, max) {
  const page = el("td", {}, el("div", { className: "title", textContent: p.title || p.path }));
  if (p.latest_comment) page.append(el("div", { className: "quote", textContent: '"' + p.latest_comment + '"' }));
  return el("tr", {}, page, el("td", {}, bar("yes", p.yes, max)), el("td", {}, bar("no", p.no, max)));
}

function render(d) {
  $("#note").textContent = "Kept " + fmt(d.retention_days) + " days. No name, no IP address.";
  $("#kpis").replaceChildren(...kpiTiles(d).map(([n, label]) =>
    el("div", { className: "tile" }, el("strong", { textContent: n }), el("span", { textContent: label }))));
  const pages = d.pages || [];
  $("#empty").hidden = pages.length > 0;
  $("#table").hidden = pages.length === 0;
  const max = Math.max(1, ...pages.flatMap((p) => [p.yes, p.no]));
  $("#rows").replaceChildren(...pages.map((p) => row(p, max)));
}

const started = (typeof document !== "undefined" && typeof hatamoto !== "undefined")
  ? (async () => {
    await hatamoto.ready;
    try {
      render(await api("/admin/feedback"));
    } catch (e) {
      notice(e.message);
    }
  })()
  : Promise.resolve();

if (typeof module !== "undefined") module.exports = { started, render, fmt, kpiTiles };
