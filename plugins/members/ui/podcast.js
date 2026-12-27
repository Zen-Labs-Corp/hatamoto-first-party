// Podcast tab: the show settings, the public feed address and the feed check.
// Loaded before app.js; it gets the page's helpers through mount(). Text is set
// with textContent or value, never as markup. The owner saves; an editor only
// reads (the server says which with `editable`).
(function (root) {
  const STR = {
    show: "Show", title: "Show title", description: "Description", author: "Author", ownerName: "Owner name",
    category: "Category", subcategory: "Subcategory", none: "None", language: "Language", languageHint: "Language code, for example en",
    explicit: "Explicit", yes: "Yes", no: "No", order: "Episode order", episodic: "Newest first (episodic)", serial: "In order (serial)",
    ownerEmail: "Owner e-mail", ownerEmailHint: "Public in the feed: use a role address.",
    artwork: "Artwork address", artworkHint: "A square image of 1400 to 3000 pixels, from the media library.",
    source: "Episodes come from", sourceHint: "The content type name, for example episode.",
    authorField: "Item author from field", authorFieldHint: "The entry field that holds the author. Empty = the show author.",
    support: "Support link in apps", supportLabel: "Support link text",
    locked: "Only you can move this show to another host", moving: "Moving away", newFeed: "New feed address",
    newFeedHint: "Set this only after the show has moved to another host.",
    save: "Save", saved: "Saved.", badEmail: "The owner e-mail does not look right.", readOnly: "Only the owner can change the show.",
    privateFeeds: "Private feeds", revoke: "Revoke", noFeedRows: "No private feeds yet.",
    revoked: "Link revoked. The supporter gets a new one on their account page.",
    publicFeed: "Public feed", submit: "Submit it", check: "Feed check", checkAgain: "Check again", checking: "Checking…", noLines: "No lines.",
  };

  const SUBMIT = [
    { label: "Apple Podcasts Connect", href: "https://podcastsconnect.apple.com/" },
    { label: "Spotify for Creators", href: "https://creators.spotify.com/" },
    { label: "YouTube Studio", href: "https://studio.youtube.com/" },
  ];
  const ICONS = { ok: "✓", warn: "!", fail: "✗" };
  const TEXT_KEYS = ["content_type", "title", "description", "author", "owner_name", "owner_email", "category", "subcategory",
    "language", "show_type", "artwork_url", "funding_url", "funding_label", "new_feed_url", "author_field"];

  // ---- Pure helpers (also run by node)

  function checkIcon(level) { return ICONS[level] || "?"; }

  // subcategories lists the subcategory names of one category.
  function subcategories(categories, cat) {
    const c = (categories || []).find((x) => x.name === cat);
    return c && c.sub ? c.sub : [];
  }

  function validEmail(s) { return /^[^@\s<>]+@[^@\s<>.]+(\.[^@\s<>.]+)+$/.test(String(s || "").trim()); }

  // showPayload is the body of a save from the form's values: only the show
  // keys, strings trimmed, the two switches as booleans, a subcategory only
  // with its category.
  function showPayload(form, categories) {
    const out = {};
    for (const k of TEXT_KEYS) out[k] = String(form[k] == null ? "" : form[k]).trim();
    out.explicit = form.explicit === true || form.explicit === "yes";
    out.locked = form.locked === true;
    if (!out.category || !subcategories(categories, out.category).includes(out.subcategory)) out.subcategory = "";
    return out;
  }

  // feedsSummary is the line above the private feeds list: how many links are
  // live (a lapsed member's link still counts) and how many look shared.
  function feedsSummary(d) {
    const active = Number((d || {}).active) || 0;
    const shared = Number((d || {}).shared) || 0;
    const head = `${active} live links`;
    return shared > 0 ? `${head} · ${shared} look shared (more than 6 apps on one link)` : head;
  }

  // appsLine is how many apps read one link this week.
  function appsLine(n) {
    const apps = Number(n) || 0;
    return `${apps} ${apps === 1 ? "app" : "apps"} this week`;
  }

  const SETUP_NOTICE = "Set your site address so feeds and sign-in emails carry full links";

  // setupNotice is the warning shown while the site has no address.
  function setupNotice(data) {
    return data && data.site_address_missing === true ? SETUP_NOTICE : "";
  }

  const helpers = { checkIcon, subcategories, validEmail, showPayload, feedsSummary, appsLine, setupNotice };

  function mount(panel, deps) {
    const { api, el, say, run, copyField } = deps;
    const path = "/admin/members";
    const text = (t, className = "") => el("p", { textContent: t, className });
    const button = (label, onClick) => {
      const b = el("button", { type: "button", textContent: label });
      b.addEventListener("click", onClick);
      return b;
    };
    const field = (label, control, hint, forId = control.id) => {
      const out = [el("label", { htmlFor: forId, textContent: label })];
      out.push(hint ? el("span", {}, control, " ", el("span", { className: "muted", textContent: hint })) : control);
      return out;
    };

    const checkBox = el("div");
    async function loadCheck() {
      checkBox.replaceChildren(text(STR.checking, "muted"));
      const data = await run(() => api("GET", path, null, { view: "podcast_check" }));
      if (!data) return checkBox.replaceChildren();
      const lines = data.lines || [];
      checkBox.replaceChildren(...(lines.length
        ? lines.map((l) => text(`${checkIcon(l.level)} ${l.text}`, l.level === "ok" ? "" : l.level === "fail" ? "notice error" : "muted"))
        : [text(STR.noLines, "muted")]));
    }

    // The owner's list of private feeds: counts, the links that look shared,
    // and a Revoke button per row.
    const feedsBox = el("div");
    async function loadFeeds() {
      const d = await run(() => api("GET", path, null, { view: "podcast_feeds" }));
      if (!d) return feedsBox.replaceChildren();
      const rows = d.rows || [];
      feedsBox.replaceChildren(text(feedsSummary(d)), ...(rows.length ? rows.map((r) => el("div", { className: "row" },
        el("span", { textContent: `${r.email}  ${appsLine(r.apps)}` }),
        button(STR.revoke, async () => {
          if (await run(() => api("POST", path, { id: r.id }, { view: "podcast_feed_revoke" }))) { say(STR.revoked); loadFeeds(); }
        }))) : [text(STR.noFeedRows, "muted")]));
    }

    function render(data) {
      const s = data.show || {};
      const cats = data.categories || [];
      const editable = data.editable === true;
      const input = (id, value, extra = {}) => el("input", { id, type: "text", className: "wide", value: value || "", disabled: !editable, ...extra });
      const f = {
        title: input("pc-title", s.title, { maxLength: 255 }),
        description: el("textarea", { id: "pc-description", className: "wide", rows: 3, maxLength: 4000, value: s.description || "", disabled: !editable }),
        author: input("pc-author", s.author, { maxLength: 255 }),
        owner_name: input("pc-owner-name", s.owner_name, { maxLength: 255 }),
        owner_email: input("pc-owner-email", s.owner_email, { type: "email", maxLength: 254 }),
        language: input("pc-language", s.language, { maxLength: 35 }),
        artwork_url: input("pc-artwork", s.artwork_url, { maxLength: 2048 }),
        content_type: input("pc-type", s.content_type, { maxLength: 64 }),
        author_field: input("pc-author-field", s.author_field, { maxLength: 64 }),
        funding_url: input("pc-funding", s.funding_url, { maxLength: 2048 }),
        funding_label: input("pc-funding-label", s.funding_label, { maxLength: 128 }),
        new_feed_url: input("pc-new-feed", s.new_feed_url, { maxLength: 2048 }),
      };
      f.content_type.setAttribute("list", "pc-types");
      const types = el("datalist", { id: "pc-types" }, ...["episode", "post"].map((v) => el("option", { value: v })));
      const category = el("select", { id: "pc-category", disabled: !editable }, el("option", { value: "", textContent: STR.none }),
        ...cats.map((c) => el("option", { value: c.name, textContent: c.name })));
      category.value = s.category || "";
      const sub = el("select", { id: "pc-sub", disabled: !editable });
      const fillSub = (keep) => {
        sub.replaceChildren(el("option", { value: "", textContent: STR.none }),
          ...subcategories(cats, category.value).map((n) => el("option", { value: n, textContent: n })));
        sub.value = keep || "";
        sub.hidden = !subcategories(cats, category.value).length;
      };
      fillSub(s.subcategory);
      category.addEventListener("change", () => fillSub(""));

      const radios = (name, options, current) => el("span", { className: "row" }, ...options.map(([value, label]) => {
        const r = el("input", { type: "radio", name, value, checked: value === current, disabled: !editable });
        return el("label", {}, r, ` ${label}`);
      }));
      const explicit = radios("pc-explicit", [["yes", STR.yes], ["no", STR.no]], s.explicit ? "yes" : "no");
      const order = radios("pc-order", [["episodic", STR.episodic], ["serial", STR.serial]], s.show_type === "serial" ? "serial" : "episodic");
      const picked = (box) => (box.querySelector("input:checked") || {}).value;
      const locked = el("input", { id: "pc-locked", type: "checkbox", checked: s.locked !== false, disabled: !editable });

      const fields = el("div", { className: "fields" },
        ...field(STR.title, f.title), ...field(STR.description, f.description), ...field(STR.author, f.author),
        ...field(STR.ownerName, f.owner_name), ...field(STR.ownerEmail, f.owner_email, STR.ownerEmailHint),
        ...field(STR.category, el("span", { className: "row" }, category, sub), null, "pc-category"),
        ...field(STR.language, f.language, STR.languageHint),
        el("span", { textContent: STR.explicit }), explicit, el("span", { textContent: STR.order }), order,
        ...field(STR.artwork, f.artwork_url, STR.artworkHint),
        ...field(STR.source, f.content_type, STR.sourceHint),
        ...field(STR.authorField, f.author_field, STR.authorFieldHint),
        ...field(STR.support, f.funding_url), ...field(STR.supportLabel, f.funding_label),
        el("label", { htmlFor: "pc-locked", textContent: STR.locked }), locked);
      const moving = el("details", {}, el("summary", { textContent: STR.moving }),
        el("div", { className: "fields" }, ...field(STR.newFeed, f.new_feed_url, STR.newFeedHint)));

      const save = button(STR.save, async () => {
        if (save.disabled) return;
        const form = { explicit: picked(explicit), show_type: picked(order), locked: locked.checked };
        for (const k of Object.keys(f)) form[k] = f[k].value;
        form.category = category.value;
        form.subcategory = sub.value;
        if (form.owner_email.trim() && !validEmail(form.owner_email)) return say(STR.badEmail, true);
        save.disabled = true;
        const res = await run(() => api("POST", path, showPayload(form, cats), { view: "podcast" }));
        save.disabled = false;
        if (res) { say(STR.saved); render(res); loadCheck(); }
      });
      save.hidden = !editable;

      const setup = setupNotice(data);
      panel.replaceChildren(
        ...(setup ? [el("p", { textContent: setup, className: "notice error", role: "status" })] : []),
        el("h2", { textContent: STR.show }), types, fields, moving,
        el("div", { className: "row" }, save), ...(editable ? [] : [text(STR.readOnly, "muted")]),
        el("h2", { textContent: STR.publicFeed }), copyField(data.feed_url || "", STR.publicFeed),
        el("h2", { textContent: STR.submit }),
        el("div", { className: "row" }, ...SUBMIT.map((l) => el("a", { href: l.href, target: "_blank", rel: "noopener", textContent: `${l.label} ›` }))),
        el("h2", { textContent: STR.check }), el("div", { className: "row" }, button(STR.checkAgain, loadCheck)), checkBox,
        ...(editable ? [el("h2", { textContent: STR.privateFeeds }), feedsBox] : []));
    }

    return run(() => api("GET", path, null, { view: "podcast" })).then((data) => {
      if (!data) return undefined;
      render(data);
      if (data.editable === true) loadFeeds();
      return loadCheck();
    });
  }

  root.membersPodcast = { mount, ...helpers };
  if (typeof module !== "undefined") module.exports = helpers;
})(typeof window !== "undefined" ? window : globalThis);
