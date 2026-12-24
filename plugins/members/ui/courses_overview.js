// Overview sub-view of the Courses tab (owner only, it shows revenue): the
// last 30 days of one course and where its students are. Loaded before
// courses.js, which calls drawOverview with the page's helpers. Text is set
// with textContent or value, never as markup.
(function (root) {
  const STR = {
    overview: "Overview", course: "Course", noCourses: "No published course yet.",
    enrolled: "Enrolled, 30 days", revenue: "Revenue, 30 days", finished: "Finished", none: "\u2014",
    lessons: "Students still on each lesson (last one reached)", noLessons: "The lessons could not be read.", noLessonList: "This course has no lessons yet.",
  };
  const ZERO_DECIMAL = ["BIF", "CLP", "DJF", "GNF", "JPY", "KMF", "KRW", "MGA", "PYG", "RWF", "UGX", "VND", "VUV", "XAF", "XOF", "XPF"];
  const THREE_DECIMAL = ["BHD", "JOD", "KWD", "OMR", "TND"];

  function decimals(cur) {
    const c = String(cur || "").toUpperCase();
    if (ZERO_DECIMAL.includes(c)) return 0;
    if (THREE_DECIMAL.includes(c)) return 3;
    return 2;
  }

  // fmtMoney shows minor units as "EUR 8,940", places only with a remainder.
  function fmtMoney(minor, cur) {
    const d = decimals(cur);
    const unit = 10 ** d;
    const n = Number(minor) || 0;
    const places = n % unit === 0 ? 0 : d;
    const text = new Intl.NumberFormat("en", { minimumFractionDigits: places, maximumFractionDigits: places }).format(n / unit);
    return `${String(cur || "").toUpperCase()} ${text}`.trim();
  }

  // fmtPct is one decimal at most ("25%", "33.3%"); null gives a dash.
  function fmtPct(p) {
    if (p === null || p === undefined) return STR.none;
    return `${Number(Number(p).toFixed(1))}%`;
  }

  // revenueText is one money figure per currency, "EUR 178, USD 40", or "0".
  function revenueText(list) {
    const parts = (list || []).map((r) => fmtMoney(r.amount, r.currency));
    return parts.length ? parts.join(", ") : "0";
  }

  // lessonLine is "3  Intro  4 students".
  function lessonLine(l) {
    const n = Number(l.students) || 0;
    return `${l.n}. ${l.title} \u00b7 ${n} ${n === 1 ? "student" : "students"}`;
  }

  const helpers = { fmtMoney, fmtPct, revenueText, lessonLine, STR };

  function drawOverview(panel, ctx) {
    const { api, el, run, header } = ctx;
    let picked = "";

    async function load() {
      const data = await run(() => api("GET", "/admin/courses", null, picked ? { view: "overview", course: picked } : { view: "overview" }));
      if (!data) return;
      draw(data);
    }

    function figure(label, value) {
      return el("div", { className: "panel-box" }, el("p", { className: "muted", textContent: label }), el("p", { textContent: value }));
    }

    function draw(data) {
      const out = header();
      const courses = data.courses || [];
      const c = data.course;
      if (!c) {
        out.push(el("p", { className: "muted", textContent: STR.noCourses }));
        panel.replaceChildren(...out);
        return;
      }
      const select = el("select", {});
      for (const x of courses) select.append(el("option", { value: String(x.id), textContent: x.title }));
      select.value = String(c.id);
      select.addEventListener("change", () => { picked = select.value; load(); });
      out.push(el("div", { className: "row" }, el("label", { textContent: STR.course, htmlFor: "hm-crs-overview" }), select));
      select.id = "hm-crs-overview";
      out.push(el("div", { className: "row" },
        figure(STR.enrolled, String(c.enrolled_30d || 0)),
        figure(STR.revenue, revenueText(c.revenue)),
        figure(STR.finished, fmtPct(c.finished_pct))));
      if (!Array.isArray(c.lessons)) {
        out.push(el("p", { className: "muted", textContent: STR.noLessons }));
      } else if (!c.lessons.length) {
        out.push(el("p", { className: "muted", textContent: STR.noLessonList }));
      } else {
        out.push(el("h2", { textContent: STR.lessons }));
        const list = el("ul", {});
        for (const l of c.lessons) list.append(el("li", { textContent: lessonLine(l) }));
        out.push(list);
      }
      panel.replaceChildren(...out);
    }

    return load();
  }

  root.membersCoursesOverview = { drawOverview, ...helpers };
  if (typeof module !== "undefined") module.exports = helpers;
})(typeof window !== "undefined" ? window : globalThis);
