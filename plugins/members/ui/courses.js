// Courses tab (owner and editor, shown only while courses are on): the
// status line, the courses with their open switch, and the students with the
// form that enrols a member by hand. Loaded before app.js; it gets the page's
// helpers through mount(). Text is set with textContent or value, never as
// markup.
(function (root) {
  const STR = {
    courses: "Courses", overview: "Overview", students: "Students", offers: "Offers", orders: "Orders", refresh: "Refresh", noCourses: "No published course yet.",
    course: "Course", lessons: "Lessons", open: "Open", closed: "Closed", openHelp: "Open courses can be joined, closed ones cannot. A course also needs an open offer, free or paid, made in the Offers view; without one nobody can join it.",
    noOffer: "No open offer: nobody can join yet.",
    search: "Search", searchLabel: "Search by email", noStudents: "No students yet.", revoke: "Revoke", revoked: "revoked", ended: "ended",
    revokedOk: "Enrolment revoked.", enrolled: "Member enrolled.", enrolHeading: "Enrol by hand", email: "Email", until: "Until (optional)",
    enrol: "Enrol", noCourseToEnrol: "Publish a course first.", openOk: "Saved.",
    coursesOn: "Courses: on", coursesAuto: "Courses: on (automatic)",
    price: "Price", enrolment: "Enrolment", free: "Free", none: "\u2014", certificate: "Certificate",
    stripeOn: "Stripe: keys saved", stripeOff: "Stripe: no keys yet", senderNeeded: "set a sender email",
  };

  // summaryLine is "14 lessons · 2 free previews", the previews part left out at none.
  function summaryLine(lessons, previews) {
    const l = Number(lessons) || 0;
    const p = Number(previews) || 0;
    const first = `${l} ${l === 1 ? "lesson" : "lessons"}`;
    return p > 0 ? `${first} · ${p} free ${p === 1 ? "preview" : "previews"}` : first;
  }

  // statusLine is the header of the tab as a list of short statements.
  function statusLine(c) {
    const s = c || {};
    const mail = s.mail || "site";
    const mailText = mail !== "site" && !s.sender_set ? `Mail: ${mail} (${STR.senderNeeded})` : `Mail: ${mail}`;
    return [s.mode === "auto" ? STR.coursesAuto : STR.coursesOn, mailText, s.stripe_ready ? STR.stripeOn : STR.stripeOff];
  }

  // studentLabel is the course and how the student got in: "Basics (comp)".
  function studentLabel(row) {
    return `${row.course_title || ""} (${row.source || "comp"})`;
  }

  // enrolmentState says what the row's end of the line shows: "" while active.
  function enrolmentState(row) {
    if (row.revoked_at) return STR.revoked;
    return row.active ? "" : STR.ended;
  }

  // lessonWarning flags lessons that are public without being a free preview;
  // "" when there are none or the count is unknown.
  function lessonWarning(n) {
    const c = Number(n) || 0;
    if (c < 1) return "";
    return c === 1 ? "! 1 lesson is public without being a preview" : `! ${c} lessons are public without being previews`;
  }

  // priceText is the open course offer's price: "Free", "EUR 89" or a dash.
  function priceText(price) {
    if (!price) return STR.none;
    if (!Number(price.amount)) return STR.free;
    return root.membersCoursesOverview.fmtMoney(price.amount, price.currency);
  }

  // offerWarning explains the dash: a course with no open offer cannot be
  // joined, free or paid, until the owner makes an offer in the Offers view.
  function offerWarning(price) {
    return price ? "" : STR.noOffer;
  }

  // progressLabel is "6 of 14", the lessons a student has ticked.
  function progressLabel(row) {
    return `${Number(row.done) || 0} of ${Number(row.lessons) || 0}`;
  }

  const helpers = { lessonWarning, offerWarning, priceText, progressLabel, summaryLine, statusLine, studentLabel, enrolmentState, STR };

  function mount(panel, deps) {
    const { api, el, say, run, confirmButton } = deps;
    const offers = () => root.membersCoursesOffers;
    const button = (text, onClick, props = {}) => {
      const b = el("button", { type: "button", textContent: text, ...props });
      b.addEventListener("click", onClick);
      return b;
    };
    const state = { view: "courses", status: null, courses: [], students: [], q: "" };
    let fieldSeq = 0;
    const field = (text, control) => {
      fieldSeq += 1;
      control.id = `hm-crs-f${fieldSeq}`;
      return [el("label", { textContent: text, htmlFor: control.id }), control];
    };

    async function loadCourses(refresh) {
      const data = await run(() => api("GET", "/admin/courses", null, refresh ? { refresh: "1" } : undefined));
      if (!data) return false;
      state.status = data;
      state.courses = data.courses || [];
      return true;
    }

    async function loadStudents() {
      const query = state.q ? { q: state.q } : undefined;
      const data = await run(() => api("GET", "/admin/courses/students", null, query));
      if (!data) return false;
      state.students = data.students || [];
      return true;
    }

    function header() {
      const tab = (label, view) => button(label, () => show(view), { className: state.view === view ? "active" : "" });
      const nav = el("div", { className: "row" });
      if (deps.owner) nav.append(tab(STR.overview, "overview"));
      nav.append(tab(STR.courses, "courses"), tab(STR.students, "students"));
      if (deps.owner) nav.append(tab(STR.offers, "offers"), tab(STR.orders, "orders"));
      const status = el("p", { className: "muted", textContent: statusLine(state.status).join(" · ") });
      return [status, nav];
    }

    function drawCourses() {
      const out = header();
      if (!state.courses.length) {
        out.push(el("p", { className: "muted", textContent: STR.noCourses }));
      } else {
        const head = el("tr", {}, ...[STR.course, STR.lessons, STR.price, STR.enrolment, STR.students].map((x) => el("th", { textContent: x })));
        const body = el("tbody");
        for (const c of state.courses) {
          const toggle = button(c.open ? STR.open : STR.closed, async () => {
            if (!(await run(() => api("POST", `/admin/courses/${c.id}`, { open: !c.open })))) return;
            say(STR.openOk);
            if (await loadCourses(false)) drawCourses();
          });
          const lessons = el("td", { textContent: summaryLine(c.lessons, c.previews) });
          const warning = lessonWarning(c.public_lessons);
          if (warning) lessons.append(el("div", { className: "muted", textContent: warning }));
          const price = el("td", { textContent: priceText(c.price) });
          const noOffer = offerWarning(c.price);
          if (noOffer) price.append(el("div", { className: "muted", textContent: noOffer }));
          body.append(el("tr", {}, el("td", { textContent: c.title }), lessons, price,
            el("td", { className: "actions" }, toggle), el("td", { textContent: String(c.students || 0) })));
        }
        out.push(el("div", { className: "table-scroll" }, el("table", {}, el("thead", {}, head), body)));
        out.push(el("p", { className: "muted", textContent: STR.openHelp }));
      }
      out.push(el("div", { className: "row" }, button(STR.refresh, async () => {
        if (await loadCourses(true)) drawCourses();
      })));
      panel.replaceChildren(...out);
    }

    function enrolForm() {
      if (!state.courses.length) return el("p", { className: "muted", textContent: STR.noCourseToEnrol });
      const email = el("input", { type: "text", className: "wide", maxLength: 254, value: "" });
      const course = el("select", {});
      for (const c of state.courses) course.append(el("option", { value: String(c.id), textContent: c.title }));
      const until = el("input", { type: "date", value: "" });
      const submit = async () => {
        const body = { email: email.value.trim(), course_id: Number(course.value) };
        if (until.value) body.until = until.value;
        if (!(await run(() => api("POST", "/admin/courses/enrol", body)))) return;
        say(STR.enrolled);
        email.value = "";
        if (await loadStudents()) drawStudents();
      };
      return el("div", { className: "panel-box" }, el("h2", { textContent: STR.enrolHeading }),
        el("div", { className: "fields" }, ...field(STR.email, email), ...field(STR.course, course), ...field(STR.until, until)),
        el("div", { className: "row" }, button(STR.enrol, submit, { className: "primary" })));
    }

    function drawStudents() {
      const out = header();
      const search = el("input", { type: "text", maxLength: 100, value: state.q });
      const go = async () => { state.q = search.value.trim(); if (await loadStudents()) drawStudents(); };
      search.addEventListener("keydown", (e) => { if (e.key === "Enter") go(); });
      out.push(el("div", { className: "row" }, ...field(STR.searchLabel, search), button(STR.search, go)));
      if (!state.students.length) {
        out.push(el("p", { className: "muted", textContent: STR.noStudents }));
      } else {
        const body = el("tbody");
        for (const s of state.students) {
          const end = enrolmentState(s);
          const actions = el("td", { className: "actions" });
          if (!s.revoked_at) {
            actions.append(button(STR.revoke, async () => {
              if (!(await run(() => api("POST", `/admin/courses/enrolments/${s.id}/revoke`, {})))) return;
              say(STR.revokedOk);
              if (await loadStudents()) drawStudents();
            }));
          }
          const progress = progressLabel(s) + (s.certified ? ` \u00b7 ${STR.certificate}` : "");
          body.append(el("tr", {}, el("td", { textContent: s.email }), el("td", { textContent: studentLabel(s) }),
            el("td", { textContent: progress }), el("td", { textContent: end }), actions));
        }
        out.push(el("div", { className: "table-scroll" }, el("table", {}, body)));
      }
      out.push(enrolForm());
      panel.replaceChildren(...out);
    }

    async function show(view) {
      state.view = view;
      if (view === "overview") {
        if (!deps.owner) return;
        if (!state.status && !(await loadCourses(false))) return;
        await root.membersCoursesOverview.drawOverview(panel, { api, el, say, run, header });
      } else if (view === "offers" || view === "orders") {
        if (!deps.owner) return;
        const ctx = { api, el, say, run, header, confirmButton };
        if (!state.status && !(await loadCourses(false))) return;
        await (view === "offers" ? offers().drawOffers(panel, ctx) : offers().drawOrders(panel, ctx));
      } else if (view === "students") {
        if (await loadStudents()) drawStudents();
      } else if (await loadCourses(false)) {
        drawCourses();
      }
    }

    return show("courses");
  }

  root.membersCourses = { mount, ...helpers };
  if (typeof module !== "undefined") module.exports = helpers;
})(typeof window !== "undefined" ? window : globalThis);
