// Shop admin page, Emails tab (owner only): the subject, intro and footer of each shop email, a preview on a
// sample order and a test send to the owner email. The order lines, totals, address and links stay generated.
// The server checks every text and answers with each problem in `errors`.
const EmailsTab = (() => {
  const HEADS = ["Email", "Sent to", "Edited"];
  const TO = { customer: "Customer", owner: "Shop owner" };

  const HINT = "Empty: the built-in text is used";
  const panel = () => $("#panel-emails");
  const named = (node, label) => { node.setAttribute("aria-label", label); return node; };

  async function open() {
    if (!isOwner()) {
      panel().replaceChildren(p("Only the shop owner can edit emails.", "muted"));
      return;
    }
    const data = await run(() => api("GET", "/admin/emails"));
    if (data) draw(data);
  }

  const editedText = (e) => {
    if (!e.edited_at) return "-";
    const who = state.status && e.edited_by === state.status.user_id ? "you" : "a team member";
    return `${when(e.edited_at)} by ${who}`;
  };

  function draw(data) {
    const emails = data.emails || [];
    const max = data.max || { subject: 150, intro: 2000, footer: 2000 };
    const list = el("div", { className: "table-scroll" });
    const editor = el("div");

    const drawList = () => {
      const body = el("tbody");
      for (const e of emails) {
        const name = named(button(e.label, () => edit(e)), `Edit ${e.label}`);
        body.append(labelRow(HEADS, cell(name), cell(TO[e.to] || e.to), cell(editedText(e))));
      }
      list.replaceChildren(el("table", { className: "stack" }, el("thead", {}, el("tr", {}, ...HEADS.map((h) => th(h)))), body));
    };

    const edit = (e) => {
      const subject = named(el("input", { type: "text", className: "wide", maxLength: max.subject, value: e.subject, placeholder: HINT }), `${e.label} subject`);
      const intro = named(el("textarea", { rows: 5, maxLength: max.intro, value: e.intro, placeholder: HINT }), `${e.label} intro`);
      const footer = named(el("textarea", { rows: 4, maxLength: max.footer, value: e.footer, placeholder: HINT }), `${e.label} footer`);
      const errors = el("div");
      const preview = el("div", { className: "preview" });

      const fields = () => ({ subject: subject.value, intro: intro.value, footer: footer.value });
      const saved = () => subject.value === e.subject && intro.value === e.intro && footer.value === e.footer;
      const fail = (err) => {
        const lines = err.data && Array.isArray(err.data.errors) && err.data.errors.length ? err.data.errors : [err.message];
        errors.replaceChildren(...lines.map((l) => p(l, "notice error")));
      };
      const post = async (body) => {
        errors.replaceChildren();
        try { return await api("POST", "/admin/emails", body); } catch (err) { fail(err); return undefined; }
      };
      const stored = (res) => {
        Object.assign(e, res.email);
        drawList();
        edit(e);
      };

      const save = async () => {
        const res = await post({ name: e.name, ...fields() });
        if (!res) return;
        stored(res);
        say(`${e.label} saved.`);
      };
      const reset = async () => {
        const res = await post({ name: e.name, subject: "", intro: "", footer: "" });
        if (!res) return;
        stored(res);
        say(`${e.label} is back to the built-in text.`);
      };
      const show = async () => {
        errors.replaceChildren();
        if (!saved()) {
          preview.replaceChildren(p("Save first to preview your changes.", "muted"));
          return;
        }
        let res;
        try { res = await api("GET", `/admin/emails/${e.name}/preview`); } catch (err) { fail(err); return; }
        preview.replaceChildren(p(`Subject: ${res.subject}`), el("div", { className: "preview", textContent: res.text }));
      };
      const test = async () => {
        errors.replaceChildren();
        if (!saved()) {
          preview.replaceChildren(p("Save first to send a test of your changes.", "muted"));
          return;
        }
        try {
          const res = await api("POST", `/admin/emails/${e.name}/test`, {});
          say(`Test sent to ${res.to || data.owner_email}.`);
        } catch (err) { fail(err); }
      };

      const testBtn = named(button(`Send a test to ${data.owner_email || "the owner email"}`, test), `Send a test of ${e.label}`);
      testBtn.disabled = !data.owner_email;

      const out = [
        el("h2", { textContent: e.label }),
        p(`Placeholders: ${(data.placeholders || []).join(" ")}`, "muted"),
        p("Plain text only; links are not allowed. The order lines, totals, address and links are added for you.", "muted"),
      ];
      if (e.name === "order_confirmed") out.push(p("Your intro replaces the order confirmation text from Settings.", "muted"));
      out.push(
        labelled("Subject", subject), labelled("Intro", intro), labelled("Footer", footer),
        errors,
        el("div", { className: "row" },
          button("Save", save, { className: "primary" }),
          named(button("Preview", show), `Preview ${e.label}`),
          testBtn,
          named(confirmButton("Reset to default", "Click again to reset", "Click again to go back to the built-in text.", reset), `Reset ${e.label} to default`)),
      );
      if (!data.owner_email) out.push(p("Set the owner email in Settings to send a test.", "muted"));
      out.push(preview);
      editor.replaceChildren(...out);
    };

    drawList();
    panel().replaceChildren(
      el("h2", { textContent: "Emails" }),
      p("Change the subject, intro and footer of the emails the shop sends. Pick one to edit it.", "muted"),
      list, editor,
    );
  }

  return { open };
})();
