// Run with: node jstest/map_test.js
// Loads assets/map.js under node, where document is undefined; no dependencies.
"use strict";
const assert = require("node:assert/strict");
const path = require("node:path");

const { parseGeo, parsePoints, initMap } = require(path.join(__dirname, "..", "assets", "map.js"));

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
  const log = { fit: [], views: [], clustered: [], plain: [], markers: [] };
  const L = {
    map() {
      const m = { hasView: false, layers: [] };
      m.setView = (c) => { m.hasView = true; log.views.push(c); };
      m.fitBounds = (b) => { m.hasView = true; log.fit.push(b); };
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

const el = (attrs) => ({
  getAttribute: (k) => (k in attrs ? attrs[k] : null),
  querySelector: () => ({}),
  appendChild() {},
});
global.document = { createElement: () => ({}) };
global.location = { assign() {} };

{
  // Area entry: one circle, no view before fitBounds.
  const { L, log } = stubLeaflet();
  initMap(L, el({ "data-lst-mode": "entry", "data-lst-geo": "52.5,-1.9,500" }), "t", "c");
  assert.equal(log.fit.length, 1);
  assert.deepEqual(log.fit[0], { lat: 52.5, lng: -1.9, size: 1000 });
}

console.log("map_test ok");
