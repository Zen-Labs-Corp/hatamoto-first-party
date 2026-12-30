(function (root) {
  "use strict";

  var MAX_POINTS = 300;

  function num(v) {
    return typeof v === "number" && isFinite(v) ? v : null;
  }

  function validCoord(lat, lng) {
    return lat !== null && lng !== null && lat >= -90 && lat <= 90 && lng >= -180 && lng <= 180;
  }

  // parseGeo reads "lat,lng,r" into {lat, lng, r} or null.
  function parseGeo(s) {
    if (typeof s !== "string") return null;
    var p = s.split(",");
    if (p.length < 2 || p.length > 3) return null;
    var lat = p[0].trim() === "" ? null : num(Number(p[0]));
    var lng = p[1].trim() === "" ? null : num(Number(p[1]));
    var r = p.length === 3 ? (p[2].trim() === "" ? null : num(Number(p[2]))) : 0;
    if (!validCoord(lat, lng) || r === null || r < 0) return null;
    return { lat: lat, lng: lng, r: r };
  }

  function safeHref(h) {
    return typeof h === "string" && h.charAt(0) === "/" && h.charAt(1) !== "/" && h.indexOf("\\") < 0;
  }

  // parsePoints reads the JSON [[lat,lng,r,label,href]] list, dropping bad rows.
  function parsePoints(s) {
    var raw;
    try {
      raw = JSON.parse(s);
    } catch (e) {
      return [];
    }
    if (!Array.isArray(raw)) return [];
    var out = [];
    for (var i = 0; i < raw.length && out.length < MAX_POINTS; i++) {
      var row = raw[i];
      if (!Array.isArray(row)) continue;
      var lat = num(row[0]);
      var lng = num(row[1]);
      var r = row[2] === undefined || row[2] === null ? 0 : num(row[2]);
      if (!validCoord(lat, lng) || r === null || r < 0) continue;
      var label = typeof row[3] === "string" ? row[3] : "";
      var href = safeHref(row[4]) ? row[4] : "";
      out.push({ lat: lat, lng: lng, r: r, label: label, href: href });
    }
    return out;
  }

  function pinIcon(L, label) {
    var el = document.createElement("span");
    el.className = "lst-pin";
    el.textContent = label || "";
    return L.divIcon({ className: "lst-pin-wrap", html: el, iconSize: null });
  }

  // pinName is the accessible name of a marker: the entry's slug words from its
  // link, then the price tag, so "orchard row, £425k"; "Listing" when the link has no slug.
  function pinName(p) {
    var parts = [];
    var seg = p.href.split(/[?#]/)[0].split("/").filter(Boolean).pop();
    if (seg) {
      try {
        seg = decodeURIComponent(seg);
      } catch (e) {}
      parts.push(seg.replace(/[-_]+/g, " "));
    }
    if (p.label) parts.push(p.label);
    return parts.join(", ") || "Listing";
  }

  function meta(name) {
    var m = document.querySelector('meta[name="' + name + '"]');
    return m ? m.getAttribute("content") || "" : "";
  }

  function ensureCredit(el, text) {
    if (el.querySelector(".lst-map-credit")) return;
    var p = document.createElement("p");
    p.className = "lst-map-credit";
    p.textContent = text;
    el.appendChild(p);
  }

  function clusterIcon(L) {
    return function (c) {
      var el = document.createElement("span");
      el.className = "lst-cluster";
      el.textContent = String(c.getChildCount());
      return L.divIcon({ className: "lst-cluster-wrap", html: el, iconSize: null });
    };
  }

  var skipCount = 0;

  // nameMap gives the focusable map region an accessible name and puts a skip
  // link before it, so a keyboard user can pass the zoom and credit links.
  function nameMap(el, name) {
    el.setAttribute("role", "region");
    el.setAttribute("aria-label", name);
    var parent = el.parentNode;
    if (!parent || typeof parent.insertBefore !== "function") return;
    var id = "lst-map-end-" + ++skipCount;
    var skip = document.createElement("a");
    skip.className = "lst-map-skip";
    skip.href = "#" + id;
    skip.textContent = "Skip map";
    var end = document.createElement("span");
    end.id = id;
    parent.insertBefore(skip, el);
    parent.insertBefore(end, el.nextSibling);
  }

  function initMap(L, el, tiles, credit) {
    var map = L.map(el, { attributionControl: false, scrollWheelZoom: false });
    nameMap(el, el.getAttribute("data-lst-label") || (el.getAttribute("data-lst-mode") === "entry" ? "Map of the area" : "Map"));
    L.tileLayer(tiles, { maxZoom: 19 }).addTo(map);
    ensureCredit(el, credit);
    var mode = el.getAttribute("data-lst-mode") || "results";
    var pts = [];
    if (mode === "entry") {
      var g = parseGeo(el.getAttribute("data-lst-geo") || "");
      if (g) pts.push({ lat: g.lat, lng: g.lng, r: g.r, label: "", href: "" });
    } else {
      pts = parsePoints(el.getAttribute("data-lst-points") || "[]");
    }
    var label = el.getAttribute("data-lst-label") || "";
    var useCluster = mode === "results" && typeof L.markerClusterGroup === "function";
    var layer = useCluster ? L.markerClusterGroup({ iconCreateFunction: clusterIcon(L) }) : L.layerGroup();
    var areas = L.layerGroup();
    var bounds = [];
    var single = null;
    pts.forEach(function (p) {
      var ll = [p.lat, p.lng];
      bounds.push(ll);
      if (p.r > 0) {
        // Circles stay out of the cluster group: markercluster handles markers only.
        L.circle(ll, { radius: p.r, className: "lst-area" }).addTo(areas);
        single = p;
        if (mode !== "results") return;
      }
      var opts = { icon: pinIcon(L, p.label || (mode === "point" ? label : "")), keyboard: !!p.href };
      // Only a pin with a link is a button; a pin without one stays unnamed and unfocusable.
      var name = p.href ? pinName(p) : "";
      if (name) {
        opts.title = name;
        opts.alt = name;
      }
      var m = L.marker(ll, opts);
      if (name) {
        // Leaflet's title is no name for a button that has text (the price), so set aria-label too.
        m.on("add", function () {
          var icon = m.getElement && m.getElement();
          if (icon) icon.setAttribute("aria-label", name);
        });
      }
      if (p.href) {
        m.on("click", function () {
          root.location.assign(p.href);
        });
      }
      m.addTo(layer);
    });
    areas.addTo(map);
    layer.addTo(map);
    // The map has no view yet, so bounds come from the coordinates, not from a layer.
    // The fit is kept on the map: a map built while hidden has size 0 and must be fitted again once shown.
    map.lstFit = function () {
      if (pts.length === 1 && single) {
        map.fitBounds(L.latLng(single.lat, single.lng).toBounds(single.r * 2));
      } else if (pts.length === 1) {
        map.setView(bounds[0], 15);
      } else if (pts.length > 1) {
        map.fitBounds(bounds, { padding: [24, 24] });
      } else {
        map.setView([0, 0], 1);
      }
    };
    map.lstFit();
    return map;
  }

  // refreshMap re-measures a map that was hidden, then fits it again.
  function refreshMap(map) {
    map.invalidateSize();
    if (typeof map.lstFit === "function") map.lstFit();
  }

  function placeInSlot(el) {
    var wrap = el.closest(".lst-map-wrap");
    var search = el.closest(".lst-search") || document.querySelector(".lst-search");
    var slot = document.querySelector(".lst-map-slot");
    if (!wrap || !slot) return;
    slot.appendChild(wrap);
    if (search) search.classList.add("lst-split");
    else if (slot.parentNode && slot.parentNode.classList) slot.parentNode.classList.add("lst-split");
  }

  function setupToggle(maps) {
    if (!root.matchMedia) return;
    var narrow = root.matchMedia("(max-width: 1023px)");
    var html = document.documentElement;
    var links = document.querySelectorAll("a[data-lst-view]");
    var params = new URLSearchParams(root.location.search);
    if (narrow.matches && params.get("view") === "map") html.classList.add("lst-show-map");
    function refresh() {
      maps.forEach(refreshMap);
    }
    Array.prototype.forEach.call(links, function (a) {
      a.addEventListener("click", function (ev) {
        if (!narrow.matches) return;
        var v = a.getAttribute("data-lst-view");
        if (v !== "map" && !html.classList.contains("lst-show-map")) return;
        ev.preventDefault();
        var on = v === "map";
        html.classList.toggle("lst-show-map", on);
        var q = new URLSearchParams(root.location.search);
        if (on) q.set("view", "map");
        else q.delete("view");
        var qs = q.toString();
        root.history.replaceState(null, "", root.location.pathname + (qs ? "?" + qs : ""));
        refresh();
      });
    });
    if (html.classList.contains("lst-show-map")) refresh();
  }

  // formatNear is the near query value: the point rounded to 3 decimals.
  function formatNear(lat, lng) {
    return lat.toFixed(3) + "," + lng.toFixed(3);
  }

  // initNear shows each near-me button when the browser can locate. Nothing is
  // asked until the visitor clicks; an error leaves the page as it is.
  function initNear() {
    var geo = root.navigator && root.navigator.geolocation;
    if (!geo) return;
    Array.prototype.forEach.call(document.querySelectorAll("[data-lst-near]"), function (btn) {
      btn.hidden = false;
      btn.addEventListener("click", function () {
        var form = btn.form || btn.closest("form");
        if (!form) return;
        geo.getCurrentPosition(
          function (pos) {
            var input = form.querySelector("input[name=near]");
            if (!input) return;
            input.value = formatNear(pos.coords.latitude, pos.coords.longitude);
            var sort = form.querySelector("select[name=sort]");
            if (sort) {
              var has = Array.prototype.some.call(sort.options, function (o) {
                return o.value === "distance";
              });
              if (has) sort.value = "distance";
            }
            form.submit();
          },
          function () {}
        );
      });
    });
  }

  function init() {
    initNear();
    var tiles = meta("lst-map-tiles");
    var L = root.L;
    if (!tiles || !L) return;
    var credit = meta("lst-map-credit");
    var maps = [];
    Array.prototype.forEach.call(document.querySelectorAll(".lst-map"), function (el) {
      try {
        if (el.getAttribute("data-lst-mode") === "results") placeInSlot(el);
        maps.push(initMap(L, el, tiles, credit));
      } catch (e) {
        el.classList.add("lst-map-failed");
      }
    });
    setupToggle(maps);
  }

  if (typeof document !== "undefined") {
    document.documentElement.classList.add("lst-js");
    if (document.readyState === "loading") document.addEventListener("DOMContentLoaded", init);
    else init();
  }
  if (typeof module !== "undefined") module.exports = { formatNear: formatNear, parseGeo: parseGeo, parsePoints: parsePoints, initMap: initMap, refreshMap: refreshMap };
})(this);
