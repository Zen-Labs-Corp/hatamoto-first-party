// Stay booking admin page stub: shows how many room types and units exist.
// It runs in a sandboxed iframe and reaches the plugin only through the
// hatamoto bridge. Text is set with textContent, never as markup.
(async () => {
  const counts = document.querySelector("#counts");
  try {
    await hatamoto.ready;
    const res = await hatamoto.route("GET", "/admin/status");
    if (res.status >= 400) {
      counts.textContent = res.status === 503
        ? "Grant the Database permission on the Permissions tab to finish setup."
        : "Status unavailable right now.";
      return;
    }
    const data = JSON.parse(res.body || "{}");
    counts.textContent =
      `${Number(data.room_types) || 0} room types, ${Number(data.units) || 0} units`;
  } catch {
    // A refused call (for example a missing capability) is reported like a 503.
    counts.textContent = "Status unavailable right now.";
  }
})();
