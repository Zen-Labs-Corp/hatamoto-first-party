// Class booking admin page: the Instructors tab, the email each instructor's
// register link goes to. Owner and editor. It is loaded after app.js and uses
// its helpers. Text is set with textContent or value, never as markup.

const INSTRUCTOR_STRINGS = {
  title: "Instructors",
  intro: "Before each class its instructor gets a link to the register by email. The email stays here and is never shown on the site.",
  none: "No instructor entries yet. Add instructors to the site first.",
  email: "Email for the register link", save: "Save", saved: "Saved.", cleared: "Removed.",
  needsPage: "The site needs a page at /register for the link to work.",
};

async function openInstructors() {
  const box = $("#panel-instructors");
  box.replaceChildren(p(STRINGS.loading, "cb-muted"));
  const out = await api("GET", "/admin/instructors");
  const rows = out.instructors.map((i) => instructorCard(i));
  box.replaceChildren(el("h2", { textContent: INSTRUCTOR_STRINGS.title }), p(INSTRUCTOR_STRINGS.intro, "cb-hint"),
    p(INSTRUCTOR_STRINGS.needsPage, "cb-muted"),
    ...(rows.length ? rows : [p(INSTRUCTOR_STRINGS.none, "cb-muted")]));
}

function instructorCard(i) {
  const email = el("input", { type: "email", maxLength: 254, value: i.email, autocomplete: "off" });
  const save = () => run(async () => {
    const text = email.value.trim();
    await api("POST", "/admin/instructors", { instructor_id: i.id, email: text });
    await openInstructors();
    say(text === "" ? INSTRUCTOR_STRINGS.cleared : INSTRUCTOR_STRINGS.saved);
  });
  return el("div", { className: "cb-box" }, el("h3", { textContent: i.name }),
    el("form", { className: "cb-form", onsubmit: (e) => e.preventDefault() },
      labelled(INSTRUCTOR_STRINGS.email, email),
      button(INSTRUCTOR_STRINGS.save, save, { className: "cb-primary" })));
}
