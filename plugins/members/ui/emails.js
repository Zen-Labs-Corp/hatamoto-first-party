// Members admin page: the Emails tab. Plan a post as an email, send a test,
// size the audience and follow the issues. It runs in the same sandboxed frame
// as app.js and gets its helpers (api, el, say, run) from there. Text is set
// with textContent or value, never as markup. No provider key is shown or
// typed here: keys live in the owner's Settings.

const EM_STRINGS = {
  post: "Post", email: "Email", to: "To", testTo: "Send a test to me", audienceValue: "Tag or page", testVariant: "Test version",
  noSend: "Don't send", sendNow: "Send now", sendWhenPublished: "Send when published",
  everyone: "Everyone", tag: "Tag…", source: "Source…", tagHint: "Tag slug", sourceHint: "Source path, for example /posts/a",
  sendTest: "Send test", testFull: "Full post", testFree: "Free preview", testSent: "Test email sent.",
  save: "Save", saved: "Saved.", cancel: "Cancel", cancelled: "Planned email taken back.", stop: "Stop", stopped: "Sending stopped.",
  noPosts: "No posts yet.", choosePost: "Choose a post",
  issue: "Issue", audience: "To", state: "State", sent: "Sent", opens: "Opens", noIssues: "No emails yet.",
  whatHappens: "What happens",
  testPlaceholder: "Your email address",
  lists: "Email lists", listsHelp: "Readers choose their lists on the welcome and account pages.",
  listName: "List name", listDescription: "Description (shown to readers)", listDefault: "New members join it", addList: "Add list", listAdded: "List added.",
  listSaved: "List saved.", del: "Delete", delSure: "Delete for good?", listDeleted: "List deleted.",
  readers: "readers",
  unavailable: "Emails are unavailable right now.",
};

const EM_PROVIDERS = { site: "site mail", postmark: "Postmark", ses: "Amazon SES", mailgun: "Mailgun" };
const EM_DAYS = ["Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"];
const EM_MONTHS = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];

// ---- Pure helpers (also run by node)

// emNumber writes n with thousands separators: 4812 -> "4,812".
function emNumber(n) {
  return String(Math.trunc(Number(n) || 0)).replace(/\B(?=(\d{3})+(?!\d))/g, ",");
}

function emPad(n) { return String(n).padStart(2, "0"); }

// emWhen reads an ISO time as parts, in UTC when utc is set, else in the
// browser's zone. A bad time gives null.
function emWhen(iso, utc) {
  const t = Date.parse(iso);
  if (Number.isNaN(t)) return null;
  const d = new Date(t);
  return utc
    ? { day: d.getUTCDay(), date: d.getUTCDate(), month: d.getUTCMonth(), hh: d.getUTCHours(), mm: d.getUTCMinutes() }
    : { day: d.getDay(), date: d.getDate(), month: d.getMonth(), hh: d.getHours(), mm: d.getMinutes() };
}

// scheduleLabel is "Scheduled, Thu 07:00" for a post that goes live later.
function scheduleLabel(iso, utc) {
  const w = emWhen(iso, utc);
  return w ? `Scheduled, ${EM_DAYS[w.day]} ${emPad(w.hh)}:${emPad(w.mm)}` : "Scheduled";
}

function timeLabel(iso, utc) {
  const w = emWhen(iso, utc);
  return w ? `${emPad(w.hh)}:${emPad(w.mm)}` : "";
}

function shortDate(iso, utc) {
  const w = emWhen(iso, utc);
  return w ? `${w.date} ${EM_MONTHS[w.month]}` : "";
}

// audienceLabel names who an issue went to.
function audienceLabel(a) {
  if (!a) return "";
  switch (a.kind) {
    case "everyone": return "Everyone";
    case "free": return "Free";
    case "paid": return "Paid";
    case "list": return `List: ${a.value}`;
    case "label": return `Label: ${a.value}`;
    case "tag": return `Tag: ${a.value}`;
    case "source": return `Source: ${a.value}`;
  }
  return "";
}

// audienceKey is the value of a menu option.
function audienceKey(a) { return a ? `${a.kind}:${a.value || ""}` : ""; }

// stateLabel is the State cell of an issue.
function stateLabel(issue) {
  switch (issue.state) {
    case "planned": return issue.mode === "on_publish" ? "Waiting for publish" : "Planned";
    case "started": return "Starting";
    case "sending": return `Sending ${issue.progress_pct || 0}%`;
    case "done": {
      const when = shortDate(issue.finished_at, true);
      const unknown = issue.unknown ? `, ${issue.unknown} unconfirmed` : "";
      return (when ? `Sent ${when}` : "Sent") + unknown;
    }
    case "stopped": return "Stopped";
    case "cancelled": return "Taken back";
  }
  return "";
}

function opensLabel(issue) {
  return issue.sent > 0 && issue.state !== "planned" ? `${issue.opens_pct || 0}%` : "-";
}

// blockLine turns the server's sentence into the line under the issue list.
function blockLine(block) {
  if (!block) return "";
  return `Send blocked: ${block.charAt(0).toLowerCase()}${block.slice(1)}`;
}

function providerLine(provider, postalSet) {
  const name = EM_PROVIDERS[provider] || provider;
  return `Sending from ${name}. Postal address ${postalSet ? "set" : "missing"}.`;
}

// explainAudience is the line under the To menu.
function explainAudience(a) {
  switch (a && a.kind) {
    case "free": return "Free members: they get the full text of a free post and the preview with a subscribe link of a paid one.";
    case "paid": return "Paid members: they get the full post.";
    case "list": case "label": case "tag": case "source":
      return "Only these members: paid get the full post, free get the preview and a subscribe link.";
  }
  return "Everyone: paid get the full post, free get the preview and a subscribe link";
}

// modesFor says which choices a post allows: Send now needs a published post,
// Send when published a scheduled one.
function modesFor(post) {
  return {
    none: true,
    now: Boolean(post) && post.status === "published",
    on_publish: Boolean(post) && post.status === "scheduled",
  };
}

// whatHappens lists the steps of the "What happens" box.
function whatHappens(post, count) {
  const live = post && post.status === "scheduled"
    ? "The page goes live; free readers and search engines see the preview and the gate"
    : "The page is already live";
  const out = count === null || count === undefined
    ? "Emails go out through your email provider"
    : `${emNumber(count)} ${count === 1 ? "email goes" : "emails go"} out through your email provider`;
  return [
    live,
    out,
    "Every email has a one-click unsubscribe and your postal address",
    "Bounces and complaints fill the suppression list by themselves",
    "The dashboard counts opens, clicks and new subscribers who came from this post",
  ];
}

// listRows is what the Lists panel draws from GET /admin/lists.
function listRows(lists) {
  return (Array.isArray(lists) ? lists : []).map((l) => ({ id: l.id, name: l.name, description: typeof l.description === "string" ? l.description : "", count: l.count, def: Boolean(l.default_on) }));
}

// testToValue is the address to prefill the test field with.
function testToValue(data) {
  return data && typeof data.test_to === "string" ? data.test_to : "";
}

// ---- The tab

async function renderEmails(root, h) {
  const { api, el, say, run } = h;
  const data = await run(() => api("GET", "/admin/emails"));
  if (!data) { root.replaceChildren(el("p", { className: "muted", textContent: EM_STRINGS.unavailable })); return; }
  const segData = (await run(() => api("GET", "/admin/segments"))) || { segments: [] };
  const segments = segData.segments || [];

  // Owners manage lists; an editor gets 403 here and sees no panel.
  let lists = null;
  try {
    const res = await api("GET", "/admin/lists");
    if (res && Array.isArray(res.lists)) lists = listRows(res.lists);
  } catch { lists = null; }

  const reload = () => renderEmails(root, h);
  const btn = (text, onClick, props = {}) => {
    const b = el("button", { type: "button", textContent: text, ...props });
    b.addEventListener("click", onClick);
    return b;
  };
  const row = (label, control, ...kids) => el("div", { className: "row" }, el("label", { className: "muted", htmlFor: control.id, textContent: label }), control, ...kids);
  // The mode row holds radios that each have a wrapping label, so its caption stays a span.
  const caption = (label, ...kids) => el("div", { className: "row" }, el("span", { className: "muted", textContent: label }), ...kids);
  const hidden = (text, control) => el("label", { className: "vh", htmlFor: control.id, textContent: text });

  const posts = data.posts || [];
  const postById = (id) => posts.find((x) => x.id === id) || null;
  const issueOf = (id) => (data.issues || []).find((i) => i.entity_id === id && i.state !== "cancelled") || null;

  // Post
  const postSel = el("select", { id: "em-post" });
  postSel.append(el("option", { value: "", textContent: posts.length ? EM_STRINGS.choosePost : EM_STRINGS.noPosts }));
  for (const post of posts) postSel.append(el("option", { value: post.id, textContent: `${post.title} (${post.status})` }));

  // Email: Don't send, Send now, Send when published
  const modeInputs = {};
  const modeBox = el("span", { className: "row" });
  for (const [value, text] of [["none", EM_STRINGS.noSend], ["now", EM_STRINGS.sendNow], ["on_publish", EM_STRINGS.sendWhenPublished]]) {
    const input = el("input", { type: "radio", name: "em-mode", value });
    modeInputs[value] = input;
    modeBox.append(el("label", {}, input, ` ${text}`));
  }
  const status = el("p", { className: "muted" });

  // To
  const toSel = el("select", { id: "em-to" });
  const groups = [["built-in", ""], ["list", "Lists"], ["label", "Labels"], ["saved", "Saved segments"]];
  for (const [group, title] of groups) {
    const items = segments.filter((s) => s.group === group);
    if (!items.length) continue;
    const parent = title ? el("optgroup", { label: title }) : toSel;
    for (const s of items) {
      const suffix = typeof s.count === "number" ? ` (${emNumber(s.count)})` : "";
      parent.append(el("option", { value: audienceKey(s.audience), textContent: `${s.name}${suffix}` }));
    }
    if (title) toSel.append(parent);
  }
  toSel.append(el("option", { value: "tag:", textContent: EM_STRINGS.tag }), el("option", { value: "source:", textContent: EM_STRINGS.source }));
  const valueInput = el("input", { type: "text", hidden: true, id: "em-value" });
  const explain = el("p", { className: "muted" });
  const counts = new Map(segments.map((s) => [audienceKey(s.audience), s.count]));

  const audience = () => {
    const [kind, ...rest] = toSel.value.split(":");
    const stored = rest.join(":");
    // The free-text field belongs to the bare "tag:" and "source:" choices; a
    // saved segment carries its own value.
    const typed = (kind === "tag" || kind === "source") && stored === "";
    const value = typed ? valueInput.value.trim() : stored;
    return value ? { kind, value } : { kind };
  };
  const box = el("div", { className: "panel-box" });
  const drawBox = () => {
    const a = audience();
    const post = postById(postSel.value);
    const key = audienceKey(a);
    const count = counts.has(key) ? counts.get(key) : null;
    const list = el("ol");
    for (const step of whatHappens(post, count)) list.append(el("li", { textContent: step }));
    const title = post && post.status === "scheduled" && post.scheduled_at
      ? `${EM_STRINGS.whatHappens} at ${timeLabel(post.scheduled_at)}`
      : EM_STRINGS.whatHappens;
    box.replaceChildren(el("strong", { textContent: title }), list,
      el("p", { className: "muted", textContent: "Small lists (under about 300) can send through the site's own mail instead." }));
  };
  const drawChoice = () => {
    const a = audience();
    const free = toSel.value === "tag:" || toSel.value === "source:";
    valueInput.hidden = !free;
    valueInput.placeholder = a.kind === "source" ? EM_STRINGS.sourceHint : EM_STRINGS.tagHint;
    explain.textContent = explainAudience(a);
    drawBox();
  };
  toSel.addEventListener("change", drawChoice);
  valueInput.addEventListener("change", async () => {
    const a = audience();
    if (!a.value) return;
    const res = await run(() => api("GET", "/admin/segments", null, { kind: a.kind, value: a.value }));
    if (res && res.preview) counts.set(audienceKey(a), res.preview.count);
    drawBox();
  });

  // The post decides which sending choices are open and what the status says.
  const drawPost = () => {
    const post = postById(postSel.value);
    const allowed = modesFor(post);
    for (const [mode, input] of Object.entries(modeInputs)) input.disabled = !allowed[mode];
    const existing = post ? issueOf(post.id) : null;
    let pick = existing ? existing.mode : "none";
    if (!allowed[pick]) pick = "none";
    if (!existing && post) pick = allowed.on_publish ? "on_publish" : "none";
    for (const [mode, input] of Object.entries(modeInputs)) input.checked = mode === pick;
    if (existing && [...toSel.options].some((o) => o.value === audienceKey(existing.audience))) toSel.value = audienceKey(existing.audience);
    status.textContent = post && post.status === "scheduled" && post.scheduled_at ? `Status: ${scheduleLabel(post.scheduled_at)}` : "";
    drawChoice();
  };
  postSel.addEventListener("change", drawPost);

  // Test send
  const testTo = el("input", { type: "email", id: "em-test-to", placeholder: EM_STRINGS.testPlaceholder, value: testToValue(data) });
  const testVariant = el("select", { id: "em-test-variant" }, el("option", { value: "full", textContent: EM_STRINGS.testFull }), el("option", { value: "teaser", textContent: EM_STRINGS.testFree }));
  const testBtn = btn(EM_STRINGS.sendTest, async () => {
    if (!postSel.value) { say(EM_STRINGS.choosePost, true); return; }
    const ok = await run(() => api("POST", "/admin/emails/test", { entity_id: postSel.value, to: testTo.value.trim(), variant: testVariant.value }));
    if (ok) say(EM_STRINGS.testSent);
  });

  // Save
  const saveBtn = btn(EM_STRINGS.save, async () => {
    if (!postSel.value) { say(EM_STRINGS.choosePost, true); return; }
    const mode = Object.keys(modeInputs).find((m) => modeInputs[m].checked) || "none";
    const body = { entity_id: postSel.value, mode, audience: audience() };
    const ok = await run(() => api("POST", "/admin/emails/plan", body));
    if (!ok) return;
    say(EM_STRINGS.saved);
    await reload();
  }, { className: "primary", disabled: Boolean(data.block) });

  const panel = el("div", { className: "panel-box" },
    row(EM_STRINGS.post, postSel),
    caption(EM_STRINGS.email, modeBox), status,
    row(EM_STRINGS.to, toSel, hidden(EM_STRINGS.audienceValue, valueInput), valueInput), explain,
    row(EM_STRINGS.testTo, testTo, hidden(EM_STRINGS.testVariant, testVariant), testVariant, testBtn),
    el("div", { className: "row" }, el("span", { textContent: providerLine(data.provider, data.postal_set) }), saveBtn));

  // Lists (owner)
  const listsPanel = (rows) => {
    const labelled = (text, control) => el("label", {}, `${text} `, control);
    const items = rows.map((l) => {
      const name = el("input", { type: "text", value: l.name, maxLength: 100 });
      const desc = el("input", { type: "text", value: l.description, maxLength: 300 });
      const def = el("input", { type: "checkbox", checked: l.def });
      let sure = false;
      const del = btn(EM_STRINGS.del, async () => {
        if (!sure) { sure = true; del.textContent = EM_STRINGS.delSure; return; }
        const ok = await run(() => api("POST", `/admin/lists/${l.id}/delete`, {}));
        if (!ok) return;
        say(EM_STRINGS.listDeleted);
        await reload();
      });
      const saveList = btn(EM_STRINGS.save, async () => {
        const ok = await run(() => api("POST", `/admin/lists/${l.id}`, { name: name.value.trim(), description: desc.value.trim(), default_on: def.checked }));
        if (!ok) return;
        say(EM_STRINGS.listSaved);
        await reload();
      });
      return el("div", { className: "row" }, labelled(EM_STRINGS.listName, name), labelled(EM_STRINGS.listDescription, desc), labelled(EM_STRINGS.listDefault, def),
        el("span", { className: "muted", textContent: `${emNumber(l.count)} ${EM_STRINGS.readers}` }), saveList, del);
    });
    const newName = el("input", { type: "text", value: "", maxLength: 100 });
    const newDesc = el("input", { type: "text", value: "", maxLength: 300 });
    const newDef = el("input", { type: "checkbox", checked: true });
    const add = btn(EM_STRINGS.addList, async () => {
      const ok = await run(() => api("POST", "/admin/lists", { name: newName.value.trim(), description: newDesc.value.trim(), default_on: newDef.checked }));
      if (!ok) return;
      say(EM_STRINGS.listAdded);
      await reload();
    });
    return el("div", {}, el("h2", { textContent: EM_STRINGS.lists }),
      el("p", { className: "muted", textContent: EM_STRINGS.listsHelp }),
      el("div", { className: "panel-box" }, ...items,
        el("div", { className: "row" }, labelled(EM_STRINGS.listName, newName), labelled(EM_STRINGS.listDescription, newDesc), labelled(EM_STRINGS.listDefault, newDef), add)));
  };

  // Issues
  const issues = data.issues || [];
  let list;
  if (!issues.length) {
    list = el("p", { className: "muted", textContent: EM_STRINGS.noIssues });
  } else {
    const head = el("tr", {}, ...[EM_STRINGS.issue, EM_STRINGS.audience, EM_STRINGS.state, EM_STRINGS.sent, EM_STRINGS.opens, ""].map((t) => el("th", { textContent: t })));
    const body = el("tbody");
    for (const i of issues) {
      const actions = el("td", { className: "actions" });
      if (i.state === "planned") {
        actions.append(btn(EM_STRINGS.cancel, async () => {
          const ok = await run(() => api("POST", `/admin/emails/${i.id}/cancel`, {}));
          if (!ok) return;
          say(EM_STRINGS.cancelled);
          await reload();
        }));
      }
      if (i.state === "started" || i.state === "sending") {
        actions.append(btn(EM_STRINGS.stop, async () => {
          const ok = await run(() => api("POST", `/admin/emails/${i.id}/stop`, {}));
          if (!ok) return;
          say(EM_STRINGS.stopped);
          await reload();
        }));
      }
      const note = i.paused_reason ? el("div", { className: "muted", textContent: i.paused_reason }) : null;
      body.append(el("tr", {}, el("td", { textContent: i.title }), el("td", { textContent: audienceLabel(i.audience) }),
        el("td", {}, stateLabel(i), ...(note ? [note] : [])), el("td", { textContent: i.state === "planned" ? "-" : emNumber(i.sent) }),
        el("td", { textContent: opensLabel(i) }), actions));
    }
    list = el("div", { className: "table-scroll" }, el("table", {}, el("thead", {}, head), body));
  }
  const block = data.block ? el("p", { className: "notice error", textContent: blockLine(data.block) }) : el("span");

  const children = [el("h2", { textContent: "Email this post" }), panel, box, list, block];
  if (lists !== null) children.push(listsPanel(lists));
  root.replaceChildren(...children);
  drawPost();
}

if (typeof module !== "undefined") {
  module.exports = {
    emNumber, scheduleLabel, timeLabel, shortDate, audienceLabel, audienceKey, stateLabel, opensLabel,
    blockLine, providerLine, explainAudience, modesFor, whatHappens, listRows, testToValue, EM_STRINGS, renderEmails,
  };
}
