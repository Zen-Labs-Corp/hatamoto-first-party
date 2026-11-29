// Stay booking admin page stub: shows how many room types and units exist.
// It runs in a sandboxed iframe and reaches the plugin only through the
// hatamoto bridge. Text is set with textContent, never as markup.
(async () => {
  try {
    await hatamoto.ready;
    const res = await hatamoto.route("GET", "/admin/status");
    if (res.status >= 400) return;
    const data = JSON.parse(res.body || "{}");
    document.querySelector("#counts").textContent =
      `${Number(data.room_types) || 0} room types, ${Number(data.units) || 0} units`;
  } catch {
    // leave the sentence as it is
  }
})();
