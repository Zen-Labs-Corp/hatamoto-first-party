// Run with: node jstest/map_test.js
// Loads assets/map.js under node, where document is undefined; no dependencies.
"use strict";
const assert = require("node:assert/strict");
const path = require("node:path");

const { formatNear, parseGeo, parsePoints, initMap, refreshMap } = require(path.join(__dirname, "..", "assets", "map.js"));

assert.deepEqual(parseGeo("52.5,-1.9,0"), { lat: 52.5, lng: -1.9, r: 0 });
assert.deepEqual(parseGeo("52.5,-1.9,800"), { lat: 52.5, lng: -1.9, r: 800 });
assert.deepEqual(parseGeo("52.5,-1.9"), { lat: 52.5, lng: -1.9, r: 0 });
for (const bad of ["", "x,y,z", "91,0,0", "0,181,0", "-91,0", "1", "1,2,3,4", "1,2,-5", ",,", "Infinity,0,0", null, undefined]) {
  assert.equal(parseGeo(bad), null, String(bad));
}

assert.deepEqual(parsePoints('[[52.5,-1.9,0,"1 bed","/a/b"]]'), [{ lat: 52.5, lng: -1.9, r: 0, label: "1 bed", href: "/a/b" }]);
const mixed = parsePoints(JSON.stringify([
  [1, 2, 0, "ok", "/ok"],
  [95, 2, 0, "lat", "/x"],
  ["a", 2, 0, "nan", "/x"],
  "junk",
  [1, 2, 0, "evil", "//evil.example"],
  [1, 2, 0, "js", "javascript:alert(1)"],
  [1, 2, -1, "neg", "/x"],
]));
assert.equal(mixed.length, 3);
assert.equal(mixed[0].href, "/ok");
assert.equal(mixed[1].label, "evil");
assert.equal(mixed[1].href, "");
assert.equal(mixed[2].href, "");
assert.deepEqual(parsePoints("not json"), []);
assert.deepEqual(parsePoints('{"a":1}'), []);

const many = JSON.stringify(Array.from({ length: 400 }, (_, i) => [1, 2, 0, "p" + i, "/p"]));
assert.equal(parsePoints(many).length, 300);

// A stub Leaflet that mimics the real constraints: a layer added to a map with
// no view yet has no _map (so Circle.getBounds throws), and a cluster group
// accepts markers only.
function stubLeaflet() {
  const log = { order: [], fit: [], views: [], clustered: [], plain: [], markers: [] };
  const L = {
    map() {
      const m = { hasView: false, layers: [] };
      m.setView = (c) => { m.hasView = true; log.views.push(c); };
      m.fitBounds = (b) => { m.hasView = true; log.order.push("fit"); log.fit.push(b); };
      m.invalidateSize = () => { log.order.push("invalidate"); };
      return m;
    },
    tileLayer: () => ({ addTo() {} }),
    divIcon: (o) => o,
    latLng: (lat, lng) => ({ toBounds: (size) => ({ lat, lng, size }) }),
    layerGroup() {
      const g = { kids: [], add(k) { g.kids.push(k); log.plain.push(k); }, addTo(map) { g.map = map; } };
      return g;
    },
    markerClusterGroup() {
      const g = { kids: [], add(k) {
        if (typeof k.clusterHide !== "function") throw new TypeError("clusterHide is not a function");
        g.kids.push(k); log.clustered.push(k);
      }, addTo(map) { g.map = map; } };
      return g;
    },
    circle(ll, o) {
      const c = { kind: "circle", ll, o, getBounds() { throw new TypeError("no _map"); }, addTo: (g) => { g.add(c); return c; } };
      return c;
    },
    marker(ll, o) {
      const m = { kind: "marker", ll, o, handlers: {}, clusterHide() {}, on(ev, f) { m.handlers[ev] = f; }, addTo: (g) => { g.add(m); return m; } };
      log.markers.push(m);
      return m;
    },
  };
  return { L, log };
}

const el = (attrs) => {
  const e = {
    attrs: {},
    getAttribute: (k) => (k in attrs ? attrs[k] : null),
    setAttribute(k, v) { e.attrs[k] = v; },
    querySelector: () => ({}),
    appendChild() {},
  };
  return e;
};
global.document = { createElement: () => ({}) };

{
  // Area entry: one circle, no view before fitBounds.
  const { L, log } = stubLeaflet();
  initMap(L, el({ "data-lst-mode": "entry", "data-lst-geo": "52.5,-1.9,500" }), "t", "c");
  assert.equal(log.fit.length, 1);
  assert.deepEqual(log.fit[0], { lat: 52.5, lng: -1.9, size: 1000 });
}

{
  // Results map: area entries keep their price label and link, and no circle
  // reaches the cluster group.
  const { L, log } = stubLeaflet();
  const pts = JSON.stringify([[52.5, -1.9, 500, "\u00a3425k", "/a"], [52.6, -1.8, 0, "\u00a3300k", "/b"]]);
  initMap(L, el({ "data-lst-mode": "results", "data-lst-points": pts }), "t", "c");
  assert.equal(log.markers.length, 2);
  assert.equal(log.clustered.length, 2);
  assert.ok(log.clustered.every((k) => k.kind === "marker"));
  assert.equal(log.plain.length, 1);
  assert.equal(log.plain[0].kind, "circle");
  assert.equal(log.markers[0].o.icon.html.textContent, "\u00a3425k");
  assert.equal(typeof log.markers[0].handlers.click, "function");
  assert.equal(log.markers[0].o.keyboard, true);
}

{
  // Every pin has a name: slug words and price, never an empty button.
  const { L, log } = stubLeaflet();
  const pts = JSON.stringify([[52.5, -1.9, 0, "\u00a3425k", "/entries/orchard-row"], [52.6, -1.8, 0, "", "/entries/quay?x=1"], [52.7, -1.7, 0, "", ""]]);
  initMap(L, el({ "data-lst-mode": "results", "data-lst-points": pts }), "t", "c");
  assert.deepEqual(log.markers.map((m) => m.o.title), ["orchard row, \u00a3425k", "quay", undefined]);
  assert.deepEqual(log.markers.map((m) => m.o.alt), log.markers.map((m) => m.o.title));
  const icon = { attrs: {}, setAttribute(k, v) { icon.attrs[k] = v; } };
  log.markers[1].getElement = () => icon;
  log.markers[1].handlers.add();
  assert.equal(icon.attrs["aria-label"], "quay");
  assert.equal(log.markers[2].handlers.add, undefined);
}

{
  // Point mode: an office pin without a link gets no name, title or aria-label.
  const { L, log } = stubLeaflet();
  initMap(L, el({ "data-lst-mode": "point", "data-lst-points": JSON.stringify([[52.5, -1.9, 0, "", ""]]) }), "t", "c");
  assert.equal(log.markers.length, 1);
  assert.equal(log.markers[0].o.title, undefined);
  assert.equal(log.markers[0].o.alt, undefined);
  assert.equal(log.markers[0].handlers.add, undefined);
}

{
  // A map built while hidden is re-measured, then fitted again once shown.
  const { L, log } = stubLeaflet();
  const pts = JSON.stringify([[52.5, -1.9, 0, "a", "/a"], [52.6, -1.8, 0, "b", "/b"]]);
  const map = initMap(L, el({ "data-lst-mode": "results", "data-lst-points": pts }), "t", "c");
  assert.deepEqual(log.order, ["fit"]);
  refreshMap(map);
  assert.deepEqual(log.order, ["fit", "invalidate", "fit"]);
  assert.deepEqual(log.fit[1], log.fit[0]);
}

{
  // The focusable map is a named region and has a skip link around it.
  const { L } = stubLeaflet();
  const inserted = [];
  const parent = { insertBefore: (n, ref) => inserted.push([n, ref]) };
  const entry = el({ "data-lst-mode": "entry", "data-lst-geo": "52.5,-1.9,500" });
  entry.parentNode = parent;
  initMap(L, entry, "t", "c");
  assert.equal(entry.attrs.role, "region");
  assert.equal(entry.attrs["aria-label"], "Map of the area");
  assert.equal(inserted.length, 2);
  assert.equal(inserted[0][0].className, "lst-map-skip");
  assert.equal(inserted[0][0].href, "#" + inserted[1][0].id);
  const results = el({ "data-lst-mode": "results", "data-lst-points": "[]", "data-lst-label": "Homes on the map" });
  initMap(L, results, "t", "c");
  assert.equal(results.attrs["aria-label"], "Homes on the map");
}

assert.equal(formatNear(52.51234, -1.9), "52.512,-1.900");
assert.equal(formatNear(0, 0), "0.000,0.000");
assert.equal(formatNear(-33.8688, 151.2093), "-33.869,151.209");

console.log("map_test ok");
