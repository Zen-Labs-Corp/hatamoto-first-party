"use strict";
// Readers tab, "Ask the owner for access" and the News opt-ins block of Settings.
// Text only via textContent. Uses el, call, run, say, text, button, confirmButton,
// canWrite, state and STRINGS from app.js (classic scripts share top-level names).
const READER_STRINGS = {
  head: "Readers (can open answers)", owner: "Owner (always)", you: "you", remove: "Remove", removeArmed: "Confirm remove",
  removeHint: "Click Confirm remove to stop this person opening answers.",
  asked: "Asked for access", add: "Add as reader", dismiss: "Dismiss", addById: "Add a reader by user id", none: "Nobody has asked.",
  ownerOnly: "Only the owner manages readers.", notReader: "You are not on the readers list for forms.", ask: "Ask the owner for access",
  askSent: "Asked. The owner sees your request on the Readers tab.",
  newsHead: "News opt-ins", newsHint: "People who ticked the news box on their latest form. Copy the list (Ctrl+C); answers are never in it.",
  newsNone: "Nobody has ticked the news box yet.",
};

// whoLabel names a user id for the page: "you" for the signed-in user.
function whoLabel(id, me) {
  return id === me ? `${id} (${READER_STRINGS.you})` : id;
}

// askAccessButton posts the access request once and says so.
function askAccessButton() {
  return button(READER_STRINGS.ask, () => run(async () => {
    await call("POST", "/admin/access-request");
    say(READER_STRINGS.askSent);
  }));
}

// dateText is the date part of a timestamp the plugin sent.
function dateText(ts) {
  return String(ts || "").slice(0, 10);
}

// openReaders fills the Readers tab: the owner manages readers, an editor can ask.
async function openReaders() {
  const panel = $("#panel-readers");
  if (!state.status) {
    state.status = await run(() => call("GET", "/admin/status"));
    if (!state.status) return;
  }
  if (!canWrite(state.status)) {
    panel.replaceChildren(text(READER_STRINGS.ownerOnly), el("div", { className: "row" }, askAccessButton()));
    return;
  }
  const res = await run(() => call("GET", "/admin/readers"));
  if (!res) return;
  const me = res.owner_id;
  const reload = () => openReaders();
  const list = el("ul", { className: "list" }, el("li", { textContent: READER_STRINGS.owner }));
  for (const r of res.readers || []) {
    const row = el("li", { className: "row" }, el("span", { className: "summary", textContent: whoLabel(r.user_id, me) }),
      confirmButton(READER_STRINGS.remove, READER_STRINGS.removeArmed, READER_STRINGS.removeHint, () => run(async () => {
        await call("DELETE", `/admin/readers/${encodeURIComponent(r.user_id)}`);
        await reload();
      })));
    list.append(row);
  }
  const asked = el("ul", { className: "list" });
  for (const q of res.requests || []) {
    asked.append(el("li", { className: "row" },
      el("span", { className: "summary", textContent: `${q.user_id}, ${dateText(q.requested_at)}` }),
      button(READER_STRINGS.add, () => run(async () => {
        await call("POST", "/admin/readers", { user_id: q.user_id });
        await reload();
      })),
      button(READER_STRINGS.dismiss, () => run(async () => {
        await call("DELETE", `/admin/readers/${encodeURIComponent(q.user_id)}`);
        await reload();
      }))));
  }
  const id = el("input", { type: "text", className: "wide" });
  const addById = button(READER_STRINGS.add, () => run(async () => {
    const v = id.value.trim();
    if (!v) return;
    await call("POST", "/admin/readers", { user_id: v });
    await reload();
  }));
  panel.replaceChildren(
    el("div", { className: "box stack" }, el("h3", { textContent: READER_STRINGS.head }), list),
    el("div", { className: "box stack" }, el("h3", { textContent: READER_STRINGS.asked }),
      (res.requests || []).length ? asked : text(READER_STRINGS.none, "muted")),
    el("div", { className: "row" }, el("label", {}, `${READER_STRINGS.addById} `, id), addById));
}

// renderNewsBlock adds the owner's news opt-ins to the Settings panel.
async function renderNewsBlock(panel) {
  const res = await run(() => call("GET", "/admin/news-optins"));
  if (!res) return;
  const box = el("div", { className: "box stack" }, el("h3", { textContent: READER_STRINGS.newsHead }), text(READER_STRINGS.newsHint, "muted"));
  if (res.text) box.append(el("textarea", { className: "wide copybox", readOnly: true, value: res.text }));
  else box.append(text(READER_STRINGS.newsNone, "muted"));
  panel.append(box);
}

if (typeof module !== "undefined") module.exports = { whoLabel, READER_STRINGS };
