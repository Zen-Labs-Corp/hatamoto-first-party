#!/usr/bin/env bash
# test-check-kit.sh - prove scripts/check-kit.sh refuses broken kits: copies
# kits/hn, what it reads from plugins/hn, scripts/kit-theme-sections.txt and scripts/kit-free-sections.txt and scripts/kit-planned-sections.txt and scripts/kit-public-routes.txt and scripts/kit-optional-paths.txt into a
# throwaway repo (plus plugins/cart/kit-schemas/product.json for the kit-schemas cases), applies one mutation at a time (to the kit, or to plugins/hn/plugin.json) and expects exit 1 with the named step failing.
#
# Dealer, directory and jobs cases: the contract files pass only in a kit of that name.
# Feed cases: <archive_path>/feed.xml and /atom.xml of a type with settings.feed true are menu and redirect targets.
# Saas cases: contract/<slug>.json and contract/forms.json (the kit forms array) must equal the kit's entries.
# Band cases: contract/<slug>.json equals the kit schema entry; CONTRACT.md and contract/*.json are allowed only in kits/band.
# Conference cases: contract/<slug>.json equals the kit schema entry; contract/*.json is allowed only in kits/conference, and check-contract.sh there too; CONTRACT.md never.
# Courses cases: the members course contract entries must match, and only /subscribe may lack a page.
# Optional path cases: a path listed in scripts/kit-optional-paths.txt for the plugin may lack a page; nothing else may.
# Association cases: only /enrol may lack a members page.
# Venue cases: only quotes /coverage may lack a page; /dates is required; a render_page section may sit on any page.
# Winery cases: CONTRACT.md is allowed only in kits/winery; its own type addresses and the omitted /enrol and /collections pages are winery-only.
# Cowork cases: CONTRACT.md is allowed only in kits/winery and kits/cowork.
# Podcast cases: members /enrol may lack a page only in kits/podcast; the listed members /podcast.xml route is a menu target; check-contract.sh is allowed in kits/podcast.
# Club cases: members /enrol may lack a page only in kits/club.
# Parish cases: members /enrol may lack a page only in kits/parish.
# Band block cases: link_list and press_* blocks must not ship empty (step 5c).
#
# Usage: scripts/test-check-kit.sh      Env: HATAMOTO_BIN (else the pinned core is built once)
set -euo pipefail
export LC_ALL=C.UTF-8
root=$(git rev-parse --show-toplevel)
cd "$root"
export HATAMOTO_BIN=${HATAMOTO_BIN:-$(scripts/hatamoto-bin.sh)}
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
fails=0
r=$tmp/r

fixture() { # a fresh throwaway repo at $r
  rm -rf "$r"
  mkdir -p "$r/scripts" "$r/plugins/hn" "$r/kits"
  cp scripts/check-kit.sh scripts/hatamoto-bin.sh scripts/kit-theme-sections.txt scripts/kit-anchor-plugins.txt scripts/kit-free-sections.txt scripts/kit-planned-sections.txt scripts/kit-public-routes.txt scripts/kit-optional-paths.txt "$r/scripts/"
  cp .hatamoto-core "$r/"
  cp -r plugins/hn/plugin.json plugins/hn/schemas plugins/hn/sections "$r/plugins/hn/"
  cp -r kits/hn "$r/kits/hn"
  rm -rf "$r/kits/hn/build"
  # a registry with only the hn kit's plugin and theme, and nothing known: other cases that add
  # plugins see "not in the registry fixture" notes
  echo '{"issued_at":"2026-01-01T00:00:00Z","packages":[{"kind":"plugin","name":"hn","version":"1.3.0"},{"kind":"theme","name":"hn-classic","version":"1.2.2"}]}' >"$r/scripts/kit-registry-fixture.json"
  : >"$r/scripts/kit-range-known.txt"
  git -C "$r" init -q
}
mutate() { jq "$1" "$r/kits/hn/kit.json" >"$tmp/m" && mv "$tmp/m" "$r/kits/hn/kit.json"; }
pmutate() { jq "$1" "$r/plugins/hn/plugin.json" >"$tmp/m" && mv "$tmp/m" "$r/plugins/hn/plugin.json"; }
listroute() { echo "$1" >>"$r/scripts/kit-public-routes.txt"; } # allow a public route in the fixture
passes() { # <label>: the mutated fixture must pass
  if (cd "$r" && scripts/check-kit.sh kits/hn >/dev/null 2>&1); then echo "ok   $1"; else echo "FAIL $1: refused"; fails=$((fails + 1)); fi
}
expect_fail() { # <label> <regex the output must match>
  local out
  if out=$(cd "$r" && scripts/check-kit.sh kits/hn 2>&1); then
    echo "FAIL $1: the broken kit passed"; fails=$((fails + 1))
  elif ! grep -qE "$2" <<<"$out"; then
    echo "FAIL $1: no '$2' in:"; echo "$out"; fails=$((fails + 1))
  else
    echo "ok   $1"
  fi
}

fixture
(cd "$r" && scripts/check-kit.sh kits/hn >/dev/null) || { echo "FAIL baseline: the unmodified kit does not pass"; exit 1; }
echo "ok   baseline"

fixture; mutate '.name="other"'; expect_fail "name is not the folder name" 'is not the folder name'
fixture; mutate '.extra=1'; expect_fail "unknown key" 'FAIL  kit check'
fixture; mutate '.requires += ["comment.sigin"]'; expect_fail "unknown requires name" 'FAIL  kit check'
fixture; mutate '.schemas[0].schema.properties.kind.enum=["story"]'; expect_fail "schema drift" 'FAIL  schema parity'
fixture; mutate 'del(.schemas[0].schema.properties.kind)'; expect_fail "field set drift" 'FAIL  schema parity'

# entity_fields vs schema properties: core attribute keys may be missing from the schema, nothing else
parity_ok() { # <label>: the schema parity line of the mutated fixture is ok
  local out
  out=$(cd "$r" && scripts/check-kit.sh kits/hn 2>&1 || true)
  if grep -q '^ok    schema parity' <<<"$out"; then echo "ok   $1"; else echo "FAIL $1: $out"; fails=$((fails + 1)); fi
}
fixture; pmutate '.entity_fields += ["no_index","seo"]'; parity_ok "core attribute keys missing from the schema pass"
fixture; pmutate '.entity_fields += ["bogus"]'; expect_fail "entity_field that is no core key and not in the schema" 'FAIL  schema parity'
fixture; pmutate '.entity_fields -= ["kind"]'; expect_fail "schema property not in entity_fields" 'FAIL  schema parity'

# kit-local contract/<slug>.json (kits/photo only): the whole kit entry equals the file
photofix() { fixture; mv "$r/kits/hn" "$r/kits/photo"; jq '.name = "photo"' "$r/kits/photo/kit.json" >"$tmp/m" && mv "$tmp/m" "$r/kits/photo/kit.json"
  mkdir "$r/kits/photo/contract"; jq '.schemas[0]' kits/hn/kit.json >"$r/kits/photo/contract/hn-story.json"; }
photoparity() { # <label> <regex>: the photo fixture's check output must match
  local out
  out=$(cd "$r" && scripts/check-kit.sh kits/photo 2>&1 || true)
  if grep -qE "$2" <<<"$out"; then echo "ok   $1"; else echo "FAIL $1: no '$2' in: $out"; fails=$((fails + 1)); fi
}
photofix; photoparity "kit-local contract file equal passes" '^ok    schema parity'
photofix; jq '.schemas[0].settings.url_pattern="/x/{slug}"' "$r/kits/photo/kit.json" >"$tmp/m" && mv "$tmp/m" "$r/kits/photo/kit.json"
photoparity "kit-local contract file drift" 'kit schema hn-story differs'

# kits/courses: the whole kit entry equals each plugins/members/courses/schemas/<slug>.json
coursesfix() { fixture; mv "$r/kits/hn" "$r/kits/courses"; jq '.name = "courses"' "$r/kits/courses/kit.json" >"$tmp/m" && mv "$tmp/m" "$r/kits/courses/kit.json"
  mkdir -p "$r/plugins/members/courses/schemas"; jq '.schemas[0]' kits/hn/kit.json >"$r/plugins/members/courses/schemas/hn-story.json"; }
coursesout() { # <label> <regex>: the courses fixture's check output must match
  local out
  out=$(cd "$r" && scripts/check-kit.sh kits/courses 2>&1 || true)
  if grep -qE "$2" <<<"$out"; then echo "ok   $1"; else echo "FAIL $1: no '$2' in: $out"; fails=$((fails + 1)); fi
}
cmutate() { jq "$1" "$r/kits/courses/kit.json" >"$tmp/m" && mv "$tmp/m" "$r/kits/courses/kit.json"; }
coursesfix; coursesout "courses contract equal passes" '^ok    schema parity'
coursesfix; cmutate '.schemas[0].settings.url_pattern="/x/{slug}"'; coursesout "courses contract drift" 'kit schema hn-story differs'
coursesfix; echo '{"slug":"other","name":"Other","schema":{},"settings":{}}' >"$r/plugins/members/courses/schemas/other.json"; coursesout "courses contract entry missing" 'kit has no schema other'
coursesfix; rm "$r"/plugins/members/courses/schemas/*.json; coursesout "courses contract folder empty" 'no contract file'
coursesfix; cmutate 'del(.pages[] | select(.slug=="reply"))'; coursesout "courses kit still needs its plugin pages" 'FAIL  page parity'

# kits/association: members /enrol may lack a page, /directory may not
assocfix() { fixture; rm -rf "$r/kits/hn"; cp -r kits/association "$r/kits/association"
  for p in members event-calendar event-tickets downloads form-alerts share-buttons; do
    mkdir -p "$r/plugins/$p"; cp "plugins/$p/plugin.json" "$r/plugins/$p/"
    for d in sections partials schemas kit-schemas; do if [ -d "plugins/$p/$d" ]; then cp -r "plugins/$p/$d" "$r/plugins/$p/"; fi; done
  done; }
assocout() { # <label> <regex>: the association fixture's check output must match
  local out
  out=$(cd "$r" && scripts/check-kit.sh kits/association 2>&1 || true)
  if grep -qE "$2" <<<"$out"; then echo "ok   $1"; else echo "FAIL $1: no '$2' in: $out"; fails=$((fails + 1)); fi
}
amutate() { jq "$1" "$r/kits/association/kit.json" >"$tmp/m" && mv "$tmp/m" "$r/kits/association/kit.json"; }
assocfix; assocout "association kit needs no /enrol page" '^ok    page parity'
assocfix; amutate 'del(.pages[] | select(.slug=="directory"))'; assocout "association kit needs /directory" 'FAIL  page parity'

# kits/venue: quotes /coverage may lack a page, /dates and /quote may not
venuefix() { fixture; rm -rf "$r/kits/hn"; cp -r kits/venue "$r/kits/venue"
  for p in quotes appointments event-calendar reviews form-alerts payment-links; do
    mkdir -p "$r/plugins/$p"; cp "plugins/$p/plugin.json" "$r/plugins/$p/"
    for d in sections partials schemas kit-schemas; do if [ -d "plugins/$p/$d" ]; then cp -r "plugins/$p/$d" "$r/plugins/$p/"; fi; done
  done; }
venueout() { # <label> <regex>: the venue fixture's check output must match
  local out
  out=$(cd "$r" && scripts/check-kit.sh kits/venue 2>&1 || true)
  if grep -qE "$2" <<<"$out"; then echo "ok   $1"; else echo "FAIL $1: no '$2' in: $out"; fails=$((fails + 1)); fi
}
vmutate() { jq "$1" "$r/kits/venue/kit.json" >"$tmp/m" && mv "$tmp/m" "$r/kits/venue/kit.json"; }
venuefix; venueout "venue kit needs no /coverage page" '^ok    page parity'
venuefix; venueout "venue kit leaves out the quotes project and service-area types" '^ok    schema parity'
venuefix; vmutate 'del(.pages[] | select(.slug=="dates"))'; venueout "venue kit needs /dates" 'FAIL  page parity'
venuefix; vmutate '(.pages[] | select(.slug=="about") | .blocks) += [{"type":"quotes_quote","props":{}}]'; venueout "venue quotes page section off its page" 'FAIL  page parity'

# kit-schemas: a kit type the plugin reads (cart's reference product type, used through the hn fixture)
ksp='.schemas += [{"slug":"product","name":"Products","schema":$s[0],"settings":{"url_pattern":"/products/{slug}","archive_path":"/shop"}}]'
kitschema() { mkdir -p "$r/plugins/hn/kit-schemas" && cp plugins/cart/kit-schemas/product.json "$r/plugins/hn/kit-schemas/product.json"; }
kmutate() { jq --slurpfile s plugins/cart/kit-schemas/product.json "$1" "$r/kits/hn/kit.json" >"$tmp/m" && mv "$tmp/m" "$r/kits/hn/kit.json"; }
fixture; kitschema; kmutate "$ksp"; passes "kit-schemas copy equal passes"
fixture; kitschema; kmutate "$ksp"; mutate '(.schemas[] | select(.slug == "product")).schema.properties.price.minimum = 1'
expect_fail "kit-schemas drift" 'kit schema product differs'
fixture; kitschema; kmutate "$ksp"; mutate '(.schemas[] | select(.slug == "product")).settings.url_pattern = "/items/{slug}"'
echo '{"url_pattern":"/products/{slug}","archive_path":"/shop"}' >"$r/plugins/hn/kit-schemas/product.settings.json"
expect_fail "kit-schemas settings drift" 'kit schema product url_pattern is "/items/{slug}", want "/products/{slug}"'
fixture; kitschema; kmutate "$ksp"; echo '{"url_pattern":"/products/{slug}","archive_path":"/shop"}' >"$r/plugins/hn/kit-schemas/product.settings.json"; passes "kit-schemas settings equal passes"
fixture; kitschema; kmutate "$ksp"; echo '[1]' >"$r/plugins/hn/kit-schemas/product.settings.json"; expect_fail "kit-schemas settings not an object" 'product.settings.json is not a JSON object'
fixture; kitschema; expect_fail "kit without the kit-schemas type" 'kit has no schema product'
fixture; mutate '(.pages[] | select(.slug == "news").blocks[0].type) = "hn-feed"'; expect_fail "hyphenated block type" 'FAIL  sections'
fixture; mutate 'del(.pages[] | select(.slug == "reply"))'; expect_fail "missing page" 'FAIL  page parity'
fixture; mutate '.pages += [{"slug":"extra","name":"Extra","schema":"page","blocks":[{"type":"hn_feed","props":{}}]}]'; expect_fail "extra plugin page" 'FAIL  page parity'
fixture; pmutate 'del(.page_paths)'; expect_fail "extra plugin page of a prefix-only plugin" 'FAIL  page parity'
fixture; mutate '.schemas[0].settings.comments.policy.max_depth = 33'; expect_fail "comment range" 'FAIL  comments'
fixture; mutate '.schemas[0].settings.comments.policy.max_depth = 1.5'; expect_fail "fractional comment number" 'FAIL  comments'
fixture; mutate '.schemas[0].settings.comments.order = ""'; (cd "$r" && scripts/check-kit.sh kits/hn >/dev/null) && echo "ok   empty comment order passes" || { echo "FAIL empty comment order was refused"; fails=$((fails + 1)); }
fixture; mutate '.menus[0].items[0].url = "/nowhere"'; expect_fail "menu target" 'FAIL  menu targets'
fixture; mutate '.menus[0].items[0].url = "/feed.xml"'; passes "menu to a core path passes"
# public plugin routes are menu and redirect targets only when scripts/kit-public-routes.txt lists them
fixture; mutate '.menus[0].items[0].url = "/p/hn/rss"'; expect_fail "menu to an unlisted public GET route" 'FAIL  menu targets'
fixture; listroute "hn /rss"; mutate '.menus[0].items[0].url = "/p/hn/rss"'; passes "menu to a listed public GET route passes"
fixture; listroute "hn /rss"; mutate '.menus[0].items[0].url = "/p/hn/rss#x"'; passes "menu to a listed public route with a fragment passes"
fixture; listroute "hn /api/feed/{name}"; mutate '.menus[0].items[0].url = "/p/hn/api/feed/{name}"'; expect_fail "menu to a listed route with params" 'FAIL  menu targets'
fixture; listroute "hn /admin/queue"; mutate '.menus[0].items[0].url = "/p/hn/admin/queue"'; expect_fail "menu to a listed non-public route" 'FAIL  menu targets'
fixture; listroute "hn /login"; mutate '.menus[0].items[0].url = "/p/hn/login"'; expect_fail "menu to a listed POST route" 'FAIL  menu targets'
fixture; listroute "hn /rss"; mutate '.menus[0].items[0].url = "/p/other/rss"'; expect_fail "menu to a route of a plugin outside the kit" 'FAIL  menu targets'
fixture; mkdir -p "$r/plugins/other"; jq -n '{routes: [{method: "GET", path: "/rss", public: true}]}' >"$r/plugins/other/plugin.json"; listroute "other /rss"
mutate '.menus[0].items[0].url = "/p/other/rss"'; expect_fail "menu to a listed route of a repo plugin outside the kit" 'FAIL  menu targets'
fixture; listroute "hn /rss"; pmutate '.routes += [{"method":"GET","public":true}, {"method":"GET","path":"nopath","public":true}]'; mutate '.menus[0].items[0].url = "/p/hn/rss"'
passes "a route without a path or a leading slash does not abort the check"
fixture; mutate '.menus[0].items[0].url = "/#top"'; passes "menu to a fragment of the homepage passes"
fixture; mutate '.menus[0].items[0].url = "/nowhere#x"'; expect_fail "menu fragment of no page" 'FAIL  menu targets'
fixture; mutate '.menus[0].items[0].url = "#x"'; expect_fail "menu bare fragment" 'FAIL'
fixture; mutate '.menus[0].items[0].url = "https://example.com/#x"'; expect_fail "menu external url with a fragment" 'FAIL  menu targets'
fixture; mutate '.schemas[0].settings.archive_path = "/stories" | .menus[0].items[0].url = "/stories"'; passes "menu to a kit content type archive passes"
fixture; mutate '.menus[0].items[0].url = "/feed.xml"'; BUILTIN_PATHS=/blog expect_fail "core path not in BUILTIN_PATHS" 'FAIL  menu targets'

# feed paths: <archive_path>/feed.xml and /atom.xml of a kit type with settings.feed true are menu targets
fd='.sdk = "^0.35" | .requires += ["schema.feed"] | .schemas[0].settings.archive_path = "/stories"'
fixture; mutate "$fd | .schemas[0].settings.feed = true | .menus[0].items[0].url = \"/stories/feed.xml\""; passes "menu to a feed type RSS path passes"
fixture; mutate "$fd | .schemas[0].settings.feed = true | .menus[0].items[0].url = \"/stories/atom.xml\""; passes "menu to a feed type Atom path passes"
fixture; mutate "$fd | .schemas[0].settings.archive_path = \"/stories/\" | .schemas[0].settings.feed = true | .menus[0].items[0].url = \"/stories/feed.xml\""; passes "feed of an archive with a trailing slash passes"
fixture; mutate "$fd | .menus[0].items[0].url = \"/stories/feed.xml\""; expect_fail "feed path of a type without feed" 'FAIL  menu targets'
fixture; mutate "$fd | .schemas[0].settings.feed = true | .menus[0].items[0].url = \"/stories/rss.xml\""; expect_fail "other file under a feed archive" 'FAIL  menu targets'
fixture; pmutate 'del(.page_paths, .page_path_prefixes)'; mutate '.pages += [{"slug":"extra","name":"Extra","schema":"page","blocks":[{"type":"hn_feed","props":{}}]}]'
out=$(cd "$r" && scripts/check-kit.sh kits/hn 2>&1 || true)
if grep -q '^ok    page parity' <<<"$out"; then echo "ok   section of a plugin without page_paths on any page passes"; else echo "FAIL plugin without page_paths: $out"; fails=$((fails + 1)); fi
# a section in render_page.sections calls render.page by itself: its page needs no declared path
xpage() { mutate '.pages += [{"slug":"extra","name":"Extra","schema":"page","blocks":[{"type":"'"$1"'","props":{}}]}]'; }
fixture; pmutate '.render_page = {"sections": ["hn_threads"]}'; xpage hn_threads
out=$(cd "$r" && scripts/check-kit.sh kits/hn 2>&1 || true)
if grep -q '^ok    page parity' <<<"$out"; then echo "ok   render_page section on a page without a declared path passes"; else echo "FAIL render_page section: $out"; fails=$((fails + 1)); fi
fixture; pmutate '.render_page = {"sections": ["hn_threads"]}'; xpage hn_feed; expect_fail "section outside render_page.sections still needs a declared path" 'FAIL  page parity'
fixture; printf 'see /ho%s/someone/x\n' me >>"$r/kits/hn/README.md"; expect_fail "private path" 'FAIL  neutrality'
fixture; mkdir "$r/kits/hn/sections"; touch "$r/kits/hn/sections/x.html"; expect_fail "extra file" 'FAIL  files'
fixture; touch "$r/kits/hn/CONTRACT.md"; expect_fail "contract file outside kits/dealer" 'FAIL  files'

# kits/winery: CONTRACT.md, its own table-booking type addresses, and the two page paths it leaves out
wineryfix() { fixture; mv "$r/kits/hn" "$r/kits/winery"; jq '.name = "winery"' "$r/kits/winery/kit.json" >"$tmp/m" && mv "$tmp/m" "$r/kits/winery/kit.json"; }
wineryout() { # <label> <regex>: the winery fixture's check output must match
  local out
  out=$(cd "$r" && scripts/check-kit.sh kits/winery 2>&1 || true)
  if grep -qE "$2" <<<"$out"; then echo "ok   $1"; else echo "FAIL $1: no '$2' in: $out"; fails=$((fails + 1)); fi
}
wineryfix; touch "$r/kits/winery/CONTRACT.md"; wineryout "winery CONTRACT.md is allowed" '^ok    files'
wineryfix; touch "$r/kits/winery/contract.json"; wineryout "winery other file is refused" 'FAIL  files'

# kits/cowork: CONTRACT.md is allowed, any other extra file is refused
coworkfix() { fixture; mv "$r/kits/hn" "$r/kits/cowork"; jq '.name = "cowork"' "$r/kits/cowork/kit.json" >"$tmp/m" && mv "$tmp/m" "$r/kits/cowork/kit.json"; }
coworkout() { # <label> <regex>: the cowork fixture's check output must match
  local out
  out=$(cd "$r" && scripts/check-kit.sh kits/cowork 2>&1 || true)
  if grep -qE "$2" <<<"$out"; then echo "ok   $1"; else echo "FAIL $1: no '$2' in: $out"; fails=$((fails + 1)); fi
}
coworkfix; touch "$r/kits/cowork/CONTRACT.md"; coworkout "cowork CONTRACT.md is allowed" '^ok    files'
coworkfix; touch "$r/kits/cowork/contract.json"; coworkout "cowork other file is refused" 'FAIL  files'
expschema() { mkdir -p "$r/plugins/hn/kit-schemas" && cp plugins/cart/kit-schemas/product.json "$r/plugins/hn/kit-schemas/experience.json"; echo '{"url_pattern":"/experiences/{slug}"}' >"$r/plugins/hn/kit-schemas/experience.settings.json"; }
texp='.schemas += [{"slug":"experience","name":"Tastings","schema":$s[0],"settings":{"url_pattern":"/tastings/{slug}"}}]'
fixture; expschema; kmutate "$texp"; expect_fail "winery type address in another kit" 'kit schema experience url_pattern is "/tastings/{slug}", want "/experiences/{slug}"'
wineryfix; expschema; jq --slurpfile s plugins/cart/kit-schemas/product.json "$texp" "$r/kits/winery/kit.json" >"$tmp/m" && mv "$tmp/m" "$r/kits/winery/kit.json"
wineryout "winery own type address passes" '^ok    schema parity'
# members /enrol and cart /collections may lack a page in the winery kit only
omitfix() { for pl in members:/enrol cart:/collections; do mkdir -p "$r/plugins/${pl%%:*}"; echo "{\"name\":\"${pl%%:*}\",\"page_paths\":[\"${pl#*:}\"]}" >"$r/plugins/${pl%%:*}/plugin.json"; done
  jq '.plugins += [{"name":"members","range":"^0.2.0","grant":"all"},{"name":"cart","range":"^0.4.1","grant":"all"}]' "$r/kits/$1/kit.json" >"$tmp/m" && mv "$tmp/m" "$r/kits/$1/kit.json"; }
wineryfix; omitfix winery; wineryout "winery kit needs no /enrol or /collections page" '^ok    page parity'
fixture; omitfix hn; expect_fail "other kits need /enrol and /collections pages" 'FAIL  page parity'
# kits/podcast: members /enrol may lack a page; /p/members/podcast.xml (scripts/kit-public-routes.txt) is a menu target
podfix() { fixture; mv "$r/kits/hn" "$r/kits/podcast"; mkdir -p "$r/plugins/members"
  echo '{"name":"members","page_paths":["/enrol"],"routes":[{"method":"GET","path":"/podcast.xml","public":true}]}' >"$r/plugins/members/plugin.json"
  jq '.name = "podcast" | .plugins += [{"name":"members","range":">=0.3.0 <1.0.0","grant":"all"}]' "$r/kits/podcast/kit.json" >"$tmp/m" && mv "$tmp/m" "$r/kits/podcast/kit.json"; }
podout() { # <label> <regex>: the podcast fixture's check output must match
  local out
  out=$(cd "$r" && scripts/check-kit.sh kits/podcast 2>&1 || true)
  if grep -qE "$2" <<<"$out"; then echo "ok   $1"; else echo "FAIL $1: no '$2' in: $out"; fails=$((fails + 1)); fi
}
podfix; podout "podcast kit needs no /enrol page" '^ok    page parity'
podfix; touch "$r/kits/podcast/check-contract.sh"; podout "podcast check-contract.sh is allowed" '^ok    files'
podfix; jq '.menus[0].items[0].url = "/p/members/podcast.xml"' "$r/kits/podcast/kit.json" >"$tmp/m" && mv "$tmp/m" "$r/kits/podcast/kit.json"
podout "the members podcast feed is a menu target" '^ok    menu targets'
fixture; mkdir -p "$r/plugins/members"; echo '{"name":"members","routes":[{"method":"GET","path":"/podcast.xml","public":true},{"method":"GET","path":"/podcast/{file}","public":true}]}' >"$r/plugins/members/plugin.json"
mutate '.plugins += [{"name":"members","range":">=0.3.0 <1.0.0","grant":"all"}] | .menus[0].items[0].url = "/p/members/podcast/x.xml"'; expect_fail "members private feed path is no menu target" 'FAIL  menu targets'
# kits/club: members /enrol may lack a page
clubfix() { fixture; mv "$r/kits/hn" "$r/kits/club"; mkdir -p "$r/plugins/members"
  echo '{"name":"members","page_paths":["/enrol"]}' >"$r/plugins/members/plugin.json"
  jq '.name = "club" | .plugins += [{"name":"members","range":">=0.4.0 <1.0.0","grant":"all"}]' "$r/kits/club/kit.json" >"$tmp/m" && mv "$tmp/m" "$r/kits/club/kit.json"; }
clubout() { # <label> <regex>: the club fixture's check output must match
  local out
  out=$(cd "$r" && scripts/check-kit.sh kits/club 2>&1 || true)
  if grep -qE "$2" <<<"$out"; then echo "ok   $1"; else echo "FAIL $1: no '$2' in: $out"; fails=$((fails + 1)); fi
}
clubfix; clubout "club kit needs no /enrol page" '^ok    page parity'
# kits/parish: members /enrol may lack a page
parishfix() { fixture; mv "$r/kits/hn" "$r/kits/parish"; mkdir -p "$r/plugins/members"
  echo '{"name":"members","page_paths":["/enrol"]}' >"$r/plugins/members/plugin.json"
  jq '.name = "parish" | .plugins += [{"name":"members","range":">=0.4.0 <1.0.0","grant":"all"}]' "$r/kits/parish/kit.json" >"$tmp/m" && mv "$tmp/m" "$r/kits/parish/kit.json"; }
parishout() { # <label> <regex>: the parish fixture's check output must match
  local out
  out=$(cd "$r" && scripts/check-kit.sh kits/parish 2>&1 || true)
  if grep -qE "$2" <<<"$out"; then echo "ok   $1"; else echo "FAIL $1: no '$2' in: $out"; fails=$((fails + 1)); fi
}
parishfix; parishout "parish kit needs no /enrol page" '^ok    page parity'
fixture; mv "$r/kits/hn" "$r/kits/dealer"; jq '.name = "dealer"' "$r/kits/dealer/kit.json" >"$tmp/m" && mv "$tmp/m" "$r/kits/dealer/kit.json"
touch "$r/kits/dealer/"{CONTRACT.md,listing.schema.json,forms.json,check-contract.sh}
if (cd "$r" && scripts/check-kit.sh kits/dealer >/dev/null 2>&1); then echo "ok   dealer contract files pass"; else echo "FAIL dealer contract files refused"; fails=$((fails + 1)); fi
touch "$r/kits/dealer/notes.md"
if out=$(cd "$r" && scripts/check-kit.sh kits/dealer 2>&1) || ! grep -q 'FAIL  files' <<<"$out"; then echo "FAIL dealer extra file passed"; fails=$((fails + 1)); else echo "ok   dealer other file refused"; fi
fixture; mkdir "$r/kits/hn/contract"; touch "$r/kits/hn/contract/project.json"; expect_fail "contract folder outside kits/photo" 'FAIL  files'
fixture; touch "$r/kits/hn/forms.md"; expect_fail "forms.md outside kits/directory" 'FAIL  files'
fixture; mv "$r/kits/hn" "$r/kits/directory"; jq '.name = "directory"' "$r/kits/directory/kit.json" >"$tmp/m" && mv "$tmp/m" "$r/kits/directory/kit.json"
touch "$r/kits/directory/"{CONTRACT.md,forms.md,listing.schema.json,category.schema.json,area.schema.json,check-contract.sh}
if (cd "$r" && scripts/check-kit.sh kits/directory >/dev/null 2>&1); then echo "ok   directory contract files pass"; else echo "FAIL directory contract files refused"; fails=$((fails + 1)); fi
touch "$r/kits/directory/forms.json"
if out=$(cd "$r" && scripts/check-kit.sh kits/directory 2>&1) || ! grep -q 'FAIL  files' <<<"$out"; then echo "FAIL directory forms.json passed"; fails=$((fails + 1)); else echo "ok   directory forms.json refused"; fi
fixture; touch "$r/kits/hn/company.schema.json"; expect_fail "company.schema.json outside kits/jobs" 'FAIL  files'
fixture; mv "$r/kits/hn" "$r/kits/jobs"; jq '.name = "jobs"' "$r/kits/jobs/kit.json" >"$tmp/m" && mv "$tmp/m" "$r/kits/jobs/kit.json"
touch "$r/kits/jobs/"{CONTRACT.md,listing.schema.json,company.schema.json,forms.json,check-contract.sh}
if (cd "$r" && scripts/check-kit.sh kits/jobs >/dev/null 2>&1); then echo "ok   jobs contract files pass"; else echo "FAIL jobs contract files refused"; fails=$((fails + 1)); fi
touch "$r/kits/jobs/forms.md"
if out=$(cd "$r" && scripts/check-kit.sh kits/jobs 2>&1) || ! grep -q 'FAIL  files' <<<"$out"; then echo "FAIL jobs forms.md passed"; fails=$((fails + 1)); else echo "ok   jobs forms.md refused"; fi
fixture; mv "$r/kits/hn" "$r/kits/tours"; jq '.name = "tours"' "$r/kits/tours/kit.json" >"$tmp/m" && mv "$tmp/m" "$r/kits/tours/kit.json"
mkdir "$r/kits/tours/contract"; touch "$r/kits/tours/contract/"{tour,guide}.json "$r/kits/tours/check-contract.sh"
if (cd "$r" && scripts/check-kit.sh kits/tours >/dev/null 2>&1); then echo "ok   tours contract files pass"; else echo "FAIL tours contract files refused"; fails=$((fails + 1)); fi
touch "$r/kits/tours/contract/other.json"
if out=$(cd "$r" && scripts/check-kit.sh kits/tours 2>&1) || ! grep -q 'FAIL  files' <<<"$out"; then echo "FAIL tours other contract file passed"; fails=$((fails + 1)); else echo "ok   tours other contract file refused"; fi

# clinic: the schema file kit pack leaves out, and the type addresses its own contract moves
fixture; mv "$r/kits/hn" "$r/kits/clinic"; jq '.name = "clinic"' "$r/kits/clinic/kit.json" >"$tmp/m" && mv "$tmp/m" "$r/kits/clinic/kit.json"
mkdir "$r/kits/clinic/contract"; touch "$r/kits/clinic/contract/condition.json" "$r/kits/clinic/check-contract.sh"
if out=$(cd "$r" && scripts/check-kit.sh kits/clinic 2>&1); then echo "ok   clinic contract files pass"; else echo "FAIL clinic contract files refused: $out"; fails=$((fails + 1)); fi
touch "$r/kits/clinic/contract/other.json"
if out=$(cd "$r" && scripts/check-kit.sh kits/clinic 2>&1) || ! grep -q 'FAIL  files' <<<"$out"; then echo "FAIL clinic other contract file passed"; fails=$((fails + 1)); else echo "ok   clinic other contract file refused"; fi
fixture; mkdir "$r/kits/hn/contract"; touch "$r/kits/hn/contract/condition.json"; expect_fail "condition.json outside kits/clinic" 'FAIL  files'
tsvc='.schemas += [{"slug":"service","name":"Treatments","schema":$s[0],"settings":{"url_pattern":"/treatments/{slug}","archive_path":"/treatments"}}]'
svcschema() { mkdir -p "$r/plugins/hn/kit-schemas" && cp plugins/cart/kit-schemas/product.json "$r/plugins/hn/kit-schemas/service.json"; echo '{"url_pattern":"/services/{slug}","archive_path":"/services"}' >"$r/plugins/hn/kit-schemas/service.settings.json"; }
fixture; svcschema; kmutate "$tsvc"; expect_fail "own type address in another kit" 'kit schema service url_pattern is "/treatments/{slug}", want "/services/{slug}"'
fixture; svcschema; kmutate "$tsvc"; mv "$r/kits/hn" "$r/kits/clinic"; jq '.name = "clinic"' "$r/kits/clinic/kit.json" >"$tmp/m" && mv "$tmp/m" "$r/kits/clinic/kit.json"
if (cd "$r" && scripts/check-kit.sh kits/clinic >/dev/null 2>&1); then echo "ok   clinic own type address passes"; else echo "FAIL clinic own type address refused"; fails=$((fails + 1)); fi
fixture; svcschema; kmutate "$tsvc"; mv "$r/kits/hn" "$r/kits/clinic"; jq '.name = "clinic"' "$r/kits/clinic/kit.json" >"$tmp/m" && mv "$tmp/m" "$r/kits/clinic/kit.json"
cp plugins/cart/kit-schemas/product.json "$r/plugins/hn/kit-schemas/other-page.json"; echo '{"url_pattern":"/{path}"}' >"$r/plugins/hn/kit-schemas/other-page.settings.json"
jq --slurpfile s plugins/cart/kit-schemas/product.json '.schemas += [{"slug":"other-page","name":"Other","schema":$s[0],"settings":{"url_pattern":"/x/{slug}"}}]' "$r/kits/clinic/kit.json" >"$tmp/m" && mv "$tmp/m" "$r/kits/clinic/kit.json"
if out=$(cd "$r" && scripts/check-kit.sh kits/clinic 2>&1) || ! grep -q 'kit schema other-page url_pattern is "/x/{slug}", want "/{path}"' <<<"$out"; then echo "FAIL clinic unlisted key passed: $out"; fails=$((fails + 1)); else echo "ok   clinic unlisted settings key still enforced"; fi
fixture; mutate '.plugins[0].grant = ["site.scripts"]'; expect_fail "care permission in a grant list" 'FAIL  grants'
fixture; sed -i 's/site[.]scripts/the script permission/g' "$r/kits/hn/README.md"; expect_fail "care permission not in the README" 'FAIL  grants'

# schema shape: core's ValidateSchemaShape rules, which `kit check` does not run
fixture; mutate '.schemas[0].schema = {"type":"object"}'; expect_fail "schema without properties (the hotel 0.1.0 stay-page)" 'FAIL  schema shape.*missing .properties'
fixture; mutate '.schemas += [{"slug":"stay-page","name":"Stay page","schema":{"type":"object","properties":{}},"settings":{"url_pattern":"/{path}"}}]'
out=$(cd "$r" && scripts/check-kit.sh kits/hn 2>&1 || true)
if grep -q '^ok    schema shape' <<<"$out"; then echo "ok   object with empty properties passes the shape step"; else echo "FAIL empty properties refused by the shape step: $out"; fails=$((fails + 1)); fi
fixture; mutate '.schemas[0].schema.additionalProperties = true'; expect_fail "additionalProperties" 'FAIL  schema shape.*additionalProperties'
fixture; mutate '.schemas[0].schema.properties.tags = {"type":"array"}'; expect_fail "array without items" 'FAIL  schema shape.*missing .items'
fixture; mutate '.schemas += ["x"]'
out=$(cd "$r" && scripts/check-kit.sh kits/hn 2>&1 || true)
if grep -q 'FAIL  schema shape.*not an object' <<<"$out" && grep -q 'check-kit: kit hn .*problem' <<<"$out"; then echo "ok   non-object schemas entry is reported, not a crash"; else echo "FAIL non-object schemas entry: $out"; fails=$((fails + 1)); fi
fixture; mutate '.schemas[0].schema.required = ["nope"]'; expect_fail "required names an unknown property" 'FAIL  schema shape.*unknown property'
fixture; mutate '.schemas[0].schema.properties["ok\n"] = {"type":"string"}'; expect_fail "property name with a trailing newline" 'FAIL  schema shape.*must match'

# nested: core refuses a child in the built-in `page` type, so declare a nested kit type first
nest='.schemas += [{"slug":"nested","name":"Nested","schema":{"type":"object","properties":{}},"settings":{"url_pattern":"/{path}"}}] | (.pages[] | select(.slug == "submit" or .slug == "reply")).schema = "nested"'
fixture; mutate "$nest | (.pages[] | select(.slug == \"reply\")).parent = \"submit\""
expect_fail "nested page whose full path is not a page path" 'FAIL  page parity'
fixture; mutate "$nest | (.pages[] | select(.slug == \"reply\")).parent = \"submit\""
pmutate '.page_paths |= map(if . == "/reply" then "/submit/reply" else . end)'
passes "nested page at its full path passes"
fixture; mutate '.pages += [{"slug":"home","name":"Home","schema":"page","homepage":true,"blocks":[{"type":"hn_feed","props":{}}]}] | .switches.homepage = "home"'
passes "homepage page carrying a plugin section passes"
fixture; mutate "$nest | (.pages[] | select(.slug == \"reply\")).parent = \"nope\""
expect_fail "unknown parent" 'FAIL  (kit check|page parity)'
fixture; mutate "$nest | (.pages[] | select(.slug == \"reply\")).parent = \"reply\""
out=$(cd "$r" && scripts/check-kit.sh kits/hn 2>&1 || true)
if grep -q 'FAIL  kit check' <<<"$out" && grep -q 'check-kit: kit hn .*problem' <<<"$out" && [ "$(grep -cE '^(ok|FAIL)  ' <<<"$out")" -ge 11 ]; then
  echo "ok   a page that is its own parent fails the kit check and every step still reports"
else echo "FAIL a page that is its own parent: $out"; fails=$((fails + 1)); fi

# url_pattern: a page of a kit type with url_pattern sits at the rendered path
dp='.schemas += [{"slug":"nested","name":"Nested","schema":{"type":"object","properties":{}},"settings":{"url_pattern":"/docs/{path}"}}] | (.pages[] | select(.slug == "submit" or .slug == "reply")).schema = "nested" | (.pages[] | select(.slug == "reply")).parent = "submit" | (.menus[].items[] | select(.url == "/submit")).url = "/docs/submit"'
dpp='.page_paths |= map(if . == "/submit" then "/docs/submit" elif . == "/reply" then "/docs/submit/reply" else . end)'
fixture; mutate "$dp"; pmutate "$dpp"; passes "url_pattern /docs/{path}: pages and menus at the rendered paths"
fixture; mutate "$dp | .menus[0].items[0].url = \"/docs/submit/reply\""; pmutate "$dpp"; passes "menu to a nested url_pattern path passes"
fixture; mutate "$dp | .menus[0].items[0].url = \"/submit/reply\""; pmutate "$dpp"; expect_fail "menu to the slug path of a url_pattern page" 'FAIL  menu targets'
fixture; mutate "$dp | .pages += [{\"slug\":\"intro\",\"name\":\"Intro\",\"schema\":\"nested\",\"parent\":\"submit\",\"blocks\":[{\"type\":\"content\",\"props\":{}}]}] | .menus[0].items[0].url = \"/docs/submit/intro\""; pmutate "$dpp"; passes "menu to a content-only url_pattern child page passes"
fixture; mutate "$dp"; expect_fail "plugin page_paths at the slug paths of url_pattern pages" 'FAIL  page parity'
fixture; mutate "$dp | .schemas[-1].settings.url_pattern = \"/docs/{parent}/{slug}\""; pmutate "$dpp"; passes "url_pattern /docs/{parent}/{slug}"

# anchor: a content block whose props.anchor is the name of a plugin in kit-anchor-plugins.txt marks a plugin page
anchor_reply='(.pages[] | select(.slug == "reply")).blocks = [{"type":"content","props":{"anchor":"hn","headline":"Reply"}}]'
fixture; echo hn >>"$r/scripts/kit-anchor-plugins.txt"; mutate "$anchor_reply"
passes "plugin page marked by the anchor of a listed plugin passes"
fixture; mutate "$anchor_reply"
expect_fail "anchor of a plugin that is not in kit-anchor-plugins.txt" 'FAIL  page parity'
fixture; echo hn >>"$r/scripts/kit-anchor-plugins.txt"; mutate '(.pages[] | select(.slug == "faq")).blocks[0].props.anchor = "hn"'
expect_fail "listed plugin anchor on a page that is no page path" 'FAIL  page parity'

# free sections (scripts/kit-free-sections.txt): a listed '<plugin> <section>' may sit on any page
free_bar='.pages += [{"slug":"extra","name":"Extra","schema":"page","blocks":[{"type":"hn_userbar","props":{}}]}]'
fixture; mutate "$free_bar"; expect_fail "unlisted plugin section on a page that is no page path" 'FAIL  page parity'
fixture; echo "hn hn_userbar" >>"$r/scripts/kit-free-sections.txt"; mutate "$free_bar"; passes "free section on a page that is no page path passes"
fixture; echo "hn hn_item" >>"$r/scripts/kit-free-sections.txt"; mutate "$free_bar"; expect_fail "free list names another section" 'FAIL  page parity'
fixture; echo "other hn_userbar" >>"$r/scripts/kit-free-sections.txt"; mutate "$free_bar"; expect_fail "free list names the section under another plugin" 'FAIL  page parity'
fixture; echo "hn hn_feed" >>"$r/scripts/kit-free-sections.txt"; expect_fail "free section no longer satisfies a page path" 'FAIL  page parity'

# optional page paths (scripts/kit-optional-paths.txt)
fixture; echo "hn /reply" >>"$r/scripts/kit-optional-paths.txt"; mutate 'del(.pages[] | select(.slug == "reply"))'; passes "listed optional path may lack a page"
fixture; echo "hn /reply" >>"$r/scripts/kit-optional-paths.txt"; mutate 'del(.pages[] | select(.slug == "submit"))'; expect_fail "unlisted path still needs a page" 'page path /submit has no kit page'
fixture; echo "hn /reply" >>"$r/scripts/kit-optional-paths.txt"; mutate '.pages += [{"slug":"extra","name":"Extra","schema":"page","blocks":[{"type":"hn_feed","props":{}}]}]'; expect_fail "optional list does not excuse a stray plugin page" 'carries a hn section'
fixture; echo "other /reply" >>"$r/scripts/kit-optional-paths.txt"; mutate 'del(.pages[] | select(.slug == "reply"))'; expect_fail "optional path under another plugin" 'page path /reply has no kit page'
# the shipped list: class-booking (stub manifest, anchor plugin) with /book but no /day-pass page
cbfix() { fixture; mkdir -p "$r/plugins/class-booking"; echo '{"name":"class-booking","page_paths":["/","/book","/day-pass"]}' >"$r/plugins/class-booking/plugin.json"
  mutate '.plugins += [{"name":"class-booking","range":"^0.1","grant":"all"}] | .pages += [{"slug":"book","name":"Book","schema":"page","blocks":[{"type":"content","props":{"anchor":"class-booking"}}]}]'; }
ppout() { local out; out=$(cd "$r" && scripts/check-kit.sh kits/hn 2>&1 || true); if grep -qE "$2" <<<"$out"; then echo "ok   $1"; else echo "FAIL $1: no '$2' in: $out"; fails=$((fails + 1)); fi; }
cbfix; ppout "class-booking /day-pass may lack a page" '^ok    page parity'
cbfix; mutate 'del(.pages[] | select(.slug == "book"))'; ppout "class-booking /book still needs a page" 'class-booking: page path /book has no kit page'
cbfix; mutate '.pages += [{"slug":"extra","name":"Extra","schema":"page","blocks":[{"type":"content","props":{"anchor":"class-booking"}}]}]'; ppout "class-booking section on an unlisted path still fails" 'kit page extra \(/extra\) carries a class-booking section'

# a declared free section of a kit plugin passes step 5 before the plugin ships it
soon='.pages += [{"slug":"extra","name":"Extra","schema":"page","blocks":[{"type":"hn_soon","props":{}}]}]'
fixture; echo "hn hn_soon" >>"$r/scripts/kit-free-sections.txt"; mutate "$soon"
out=$(cd "$r" && scripts/check-kit.sh kits/hn 2>&1) && grep -q '^ *note: hn page extra uses hn hn_soon, declared in kit-free-sections.txt, not built yet' <<<"$out" \
  && echo "ok   declared free section of a kit plugin, not built yet, passes with a note" \
  || { echo "FAIL declared free section not built yet: $out"; fails=$((fails + 1)); }
fixture; echo "other hn_soon" >>"$r/scripts/kit-free-sections.txt"; mutate "$soon"; expect_fail "declared free section of a plugin not in the kit" 'FAIL  sections'
fixture; mutate "$soon"; expect_fail "undeclared unknown block type" 'FAIL  sections'
# the declared name must be pending for a plugin of this kit: a plugin that exists in the repo but is not in the kit does not count
fixture; mkdir -p "$r/plugins/other"; echo '{"name":"other"}' >"$r/plugins/other/plugin.json"; echo "other hn_soon" >>"$r/scripts/kit-free-sections.txt"; mutate "$soon"
expect_fail "declared free section of a plugin in the repo but not in the kit" 'FAIL  sections'
# a name that exists only as a partial is no block type
fixture; echo "hn hn_soon" >>"$r/scripts/kit-free-sections.txt"; mutate "$soon"; mkdir -p "$r/plugins/hn/partials"; : >"$r/plugins/hn/partials/hn_soon.html"
expect_fail "declared free name that exists only as a partial" 'FAIL  sections'
# the note goes once the section exists
fixture; echo "hn hn_soon" >>"$r/scripts/kit-free-sections.txt"; mutate "$soon"; : >"$r/plugins/hn/sections/hn_soon.html"
out=$(cd "$r" && scripts/check-kit.sh kits/hn 2>&1) && ! grep -q 'not built yet' <<<"$out" \
  && echo "ok   no note once sections/<s>.html exists" || { echo "FAIL note after the section exists: $out"; fails=$((fails + 1)); }
# CHECK_KIT_STRICT=1: a pending section fails; a built one passes
fixture; echo "hn hn_soon" >>"$r/scripts/kit-free-sections.txt"; mutate "$soon"; CHECK_KIT_STRICT=1 expect_fail "strict mode fails a pending section" 'FAIL  sections .*pending section of hn'
fixture; echo "hn hn_soon" >>"$r/scripts/kit-free-sections.txt"; mutate "$soon"; : >"$r/plugins/hn/sections/hn_soon.html"; CHECK_KIT_STRICT=1 passes "strict mode passes a built section"

# planned sections (scripts/kit-planned-sections.txt): pass step 5 with a note while not built, strict fails them,
# and they are not free in step 6
fixture; echo "hn hn_soon" >>"$r/scripts/kit-planned-sections.txt"; mutate "$soon"
out=$(cd "$r" && scripts/check-kit.sh kits/hn 2>&1) && grep -q '^ *note: hn page extra uses hn hn_soon, declared in kit-planned-sections.txt, not built yet' <<<"$out" \
  && echo "ok   planned section of a kit plugin, not built yet, passes with a note" \
  || { echo "FAIL planned section not built yet: $out"; fails=$((fails + 1)); }
fixture; echo "hn hn_soon" >>"$r/scripts/kit-planned-sections.txt"; mutate "$soon"
CHECK_KIT_STRICT=1 expect_fail "strict mode fails a planned section" 'FAIL  sections .*declared in kit-planned-sections.txt'
fixture; echo "other hn_soon" >>"$r/scripts/kit-planned-sections.txt"; mutate "$soon"; expect_fail "planned section of a plugin not in the kit" 'FAIL  sections'
fixture; echo "hn hn_userbar" >>"$r/scripts/kit-planned-sections.txt"; mutate "$free_bar"; expect_fail "a planned section is not free on a page that is no page path" 'FAIL  page parity'

# theme sections (scripts/kit-theme-sections.txt): only for themes the kit names
fixture; mutate '.themes += [{"name":"yuugen","range":"^0.1"}] | (.pages[] | select(.slug == "faq")).blocks += [{"type":"room_cards","props":{}}]'
passes "section of a theme the kit names passes"
fixture; mutate '(.pages[] | select(.slug == "faq")).blocks += [{"type":"room_cards","props":{}}]'
expect_fail "section of a theme the kit does not name" 'FAIL  sections'
fixture; mutate '.themes += [{"name":"yuugen","range":"^0.1"}] | (.pages[] | select(.slug == "faq")).blocks += [{"type":"room_card","props":{}}]'
expect_fail "theme section typo" 'FAIL  sections'
fixture; mutate '.themes += [{"name":"kawaakari","range":"^0.1"}] | (.pages[] | select(.slug == "faq")).blocks += [{"type":"hero","props":{}}]'
passes "core hero section of kawaakari passes"
fixture; mutate '(.pages[] | select(.slug == "faq")).blocks += [{"type":"hero","props":{}}]'
expect_fail "hero without a theme that lists it" 'FAIL  sections'

# block props: contact_info address must be an object
ci='.themes += [{"name":"murasaki","range":"^0.5"}] | (.pages[] | select(.slug == "faq")).blocks += [{"type":"contact_info","props":{"address":ADDR}}]'
fixture; mutate "${ci/ADDR/\"[Office address]\"}"; expect_fail "contact_info address as a string" 'FAIL  block props'
fixture; mutate "${ci/ADDR/\{\"street\":\"[Office address]\"\}}"; passes "contact_info address as an object passes"
# block props: band blocks (koi-no-yokan) must not ship empty
knblocks() { mutate ".themes += [{\"name\":\"koi-no-yokan\",\"range\":\"^0.2\"}] | (.pages[] | select(.slug == \"faq\")).blocks += $1"; }
fixture; knblocks '[{"type":"link_list","props":{"links":[]}}]'; expect_fail "link_list without links" 'FAIL  block props'
fixture; knblocks '[{"type":"link_list","props":{"links":[{"label":"Store","url":""}]}}]'; expect_fail "link_list link without a url" 'FAIL  block props'
fixture; knblocks '[{"type":"press_bio","props":{"heading":"Biography","short":""}}]'; expect_fail "press_bio without a short bio" 'FAIL  block props'
fixture; knblocks '[{"type":"press_contacts","props":{"contacts":[]}}]'; expect_fail "press_contacts without a row" 'FAIL  block props'
fixture; knblocks '[{"type":"press_photos","props":{"photos":[]}}]'; expect_fail "press_photos empty and no hint after it" 'FAIL  block props'
fixture; knblocks '[{"type":"link_list","props":{"links":[{"label":"Store","url":"/faq"}]}},{"type":"press_bio","props":{"short":"[Bio]"}},{"type":"press_photos","props":{"photos":[]}},{"type":"content","props":{"body":"<p>[Add photos]</p>"}},{"type":"press_contacts","props":{"contacts":[{"role":"Press","name":"[Name]"}]}}]'; passes "filled link_list and press blocks pass"

# headings: a page of a TITLE_LAYOUTS theme:schema whose content headline repeats the page name
hd='.themes += [{"name":"kasumi","range":"^0.1"}] | .schemas += [{"slug":"class-booking-page","name":"Booking pages","schema":{"type":"object","properties":{}},"settings":{"url_pattern":"/{path}"}}] | (.pages[] | select(.slug == "faq")).schema = "class-booking-page"'
fixture; mutate "$hd | (.pages[] | select(.slug == \"faq\")).blocks[0].props.headline = \"F.A.Q.?\""
expect_fail "content headline repeats the page name a layout prints" 'FAIL  headings.*faq'
fixture; mutate "$hd"; passes "content headline other than the page name passes"
fixture; mutate "$hd | del(.themes[] | select(.name == \"kasumi\")) | (.pages[] | select(.slug == \"faq\")).blocks[0].props.headline = \"FAQ\""
passes "same headline without the theme that prints the title passes"
fixture; mutate '(.pages[] | select(.slug == "faq")).blocks[0].props.headline = "FAQ"'; passes "same headline on a plain page passes"

# forms (step 8b): a page names only kit forms; a success redirect is a kit path
fm='.sdk = "^0.32" | .requires += ["kit.forms"] | .forms = [{"slug":"ask","name":"Ask","fields":[{"id":"f_email","type":"email","label":"Email","name":"email","required":true}],"settings":{"success_redirect_url":"/faq"}}]'
fixture; mutate "$fm"; passes "a kit form with a redirect to a kit page passes"
fixture; mutate "$fm | (.pages[] | select(.slug == \"faq\")).blocks[0].props.body = \"<p>[form slug=\\\"ask\\\"]</p>\""; passes "a page naming a kit form passes"
fixture; mutate "$fm | (.pages[] | select(.slug == \"faq\")).blocks[0].props.body = \"<p>[form slug=\\\"nope\\\"]</p>\""; expect_fail "a page naming a form the kit lacks" 'FAIL  forms .*page faq: names form nope'
fixture; mutate "$fm | (.pages[] | select(.slug == \"faq\")).blocks += [{\"type\":\"contact_form\",\"props\":{\"form_slug\":\"nope\"}}]"; expect_fail "a contact_form block naming a form the kit lacks" 'FAIL  forms'
fixture; mutate "$fm | .forms[0].settings.success_redirect_url = \"/p/hn/rss\""; expect_fail "a success redirect to an unlisted plugin route" 'FAIL  forms .*success_redirect_url /p/hn/rss .*listed public plugin route'
fixture; listroute "hn /rss"; mutate "$fm | .forms[0].settings.success_redirect_url = \"/p/hn/rss\""; passes "a success redirect to a listed plugin route passes"
fixture; listroute "hn /login"; mutate "$fm | .forms[0].settings.success_redirect_url = \"/p/hn/login\""; expect_fail "a success redirect to a listed POST route" 'FAIL  forms'
fixture; mutate "$fm | .forms[0].settings.success_redirect_url = \"\""; passes "an empty success redirect (no redirect) passes"
fixture; mutate "$fm | (.pages[] | select(.slug == \"faq\")).blocks[0].props.body = \"<p>[form  slug = 'ask' ]</p>\""; passes "a single quoted form shortcode with extra spaces naming a kit form passes"
fixture; mutate "$fm | (.pages[] | select(.slug == \"faq\")).blocks[0].props.body = \"<p>[form slug = 'nope' ]</p>\""; expect_fail "a single quoted shortcode naming a form the kit lacks" 'FAIL  forms .*page faq: names form nope'
fixture; mutate "$fm | (.pages[] | select(.slug == \"faq\")).blocks[0].props.body = \"<p>[form class=\\\"x\\\" slug=\\\"nope\\\"]</p>\""; expect_fail "a shortcode with another attribute first naming a missing form" 'FAIL  forms .*page faq: names form nope'
fixture; mutate "$fm | .forms[0].settings.success_redirect_url = \"/nowhere\""; expect_fail "a success redirect that is no kit path" 'FAIL  forms .*success_redirect_url /nowhere'
fixture; mutate "$fm | $fd | .schemas[0].settings.feed = true | .forms[0].settings.success_redirect_url = \"/stories/feed.xml\""; passes "a success redirect to a feed path passes"

# kits/saas: contract/<slug>.json equals the kit schema entry, contract/forms.json equals the kit forms array
saasfix() { fixture; mv "$r/kits/hn" "$r/kits/saas"; jq "$fm | .name = \"saas\" | .schemas += [.schemas[0] | .slug = \"feature\" | .name = \"Feature\"]" "$r/kits/saas/kit.json" >"$tmp/m" && mv "$tmp/m" "$r/kits/saas/kit.json"
  mkdir "$r/kits/saas/contract"; jq '.schemas[1]' "$r/kits/saas/kit.json" >"$r/kits/saas/contract/feature.json"
  jq '.forms' "$r/kits/saas/kit.json" >"$r/kits/saas/contract/forms.json"; touch "$r/kits/saas/CONTRACT.md"; }
saasparity() { # <label> <regex>: the saas fixture's check output must match
  local out
  out=$(cd "$r" && scripts/check-kit.sh kits/saas 2>&1 || true)
  if grep -qE "$2" <<<"$out"; then echo "ok   $1"; else echo "FAIL $1: no '$2' in: $out"; fails=$((fails + 1)); fi
}
saasfix; saasparity "saas contract files equal pass schema parity" '^ok    schema parity'
saasfix; saasparity "saas contract files are allowed" '^ok    files'
saasfix; jq '.forms[0].name = "X"' "$r/kits/saas/kit.json" >"$tmp/m" && mv "$tmp/m" "$r/kits/saas/kit.json"; saasparity "saas forms drift" 'kit forms differ'
saasfix; jq '.schemas[1].settings.url_pattern = "/x/{slug}"' "$r/kits/saas/kit.json" >"$tmp/m" && mv "$tmp/m" "$r/kits/saas/kit.json"; saasparity "saas schema drift" 'kit schema feature differs'
saasfix; touch "$r/kits/saas/contract/other.json"; saasparity "saas contract file without a kit schema" 'kit has no schema other'
saasfix; touch "$r/kits/saas/contract/notes.txt"; saasparity "saas unexpected contract file" 'FAIL  files'

# kits/band: contract/<slug>.json equals the kit schema entry
bandfix() { fixture; mv "$r/kits/hn" "$r/kits/band"; jq "$fm | .name = \"band\" | .schemas += [.schemas[0] | .slug = \"release\" | .name = \"Releases\"]" "$r/kits/band/kit.json" >"$tmp/m" && mv "$tmp/m" "$r/kits/band/kit.json"
  mkdir "$r/kits/band/contract"; jq '.schemas[1]' "$r/kits/band/kit.json" >"$r/kits/band/contract/release.json"; touch "$r/kits/band/CONTRACT.md"; }
bandparity() { # <label> <regex>: the band fixture's check output must match
  local out
  out=$(cd "$r" && scripts/check-kit.sh kits/band 2>&1 || true)
  if grep -qE "$2" <<<"$out"; then echo "ok   $1"; else echo "FAIL $1: no '$2' in: $out"; fails=$((fails + 1)); fi
}
bandfix; bandparity "band contract files are allowed" '^ok    files'
bandfix; bandparity "band contract file equals pass schema parity" '^ok    schema parity'
bandfix; jq '.schemas[1].settings.url_pattern = "/x/{slug}"' "$r/kits/band/kit.json" >"$tmp/m" && mv "$tmp/m" "$r/kits/band/kit.json"; bandparity "band schema drift" 'kit schema release differs'
bandfix; touch "$r/kits/band/contract/notes.txt"; bandparity "band unexpected contract file" 'FAIL  files'

# kits/conference: contract/<slug>.json equals the kit schema entry (no CONTRACT.md)
conffix() { fixture; mv "$r/kits/hn" "$r/kits/conference"; jq "$fm | .name = \"conference\" | .schemas += [.schemas[0] | .slug = \"session\" | .name = \"Sessions\"]" "$r/kits/conference/kit.json" >"$tmp/m" && mv "$tmp/m" "$r/kits/conference/kit.json"
  mkdir "$r/kits/conference/contract"; jq '.schemas[1]' "$r/kits/conference/kit.json" >"$r/kits/conference/contract/session.json"; }
confparity() { # <label> <regex>: the conference fixture's check output must match
  local out
  out=$(cd "$r" && scripts/check-kit.sh kits/conference 2>&1 || true)
  if grep -qE "$2" <<<"$out"; then echo "ok   $1"; else echo "FAIL $1: no '$2' in: $out"; fails=$((fails + 1)); fi
}
conffix; confparity "conference contract files are allowed" '^ok    files'
conffix; confparity "conference contract file equal passes schema parity" '^ok    schema parity'
conffix; jq '.schemas[1].settings.url_pattern = "/x/{slug}"' "$r/kits/conference/kit.json" >"$tmp/m" && mv "$tmp/m" "$r/kits/conference/kit.json"; confparity "conference schema drift" 'kit schema session differs'
conffix; touch "$r/kits/conference/contract/notes.txt"; confparity "conference unexpected contract file" 'FAIL  files'
conffix; touch "$r/kits/conference/CONTRACT.md"; confparity "conference CONTRACT.md is refused" 'FAIL  files'
conffix; touch "$r/kits/conference/check-contract.sh"; confparity "conference check-contract.sh is allowed" '^ok    files'
fixture; touch "$r/kits/hn/CONTRACT.md"; expect_fail "CONTRACT.md outside the kits that allow it" 'FAIL  files'

# ranges: the kit's range against the version the registry fixture serves (mirrors core sdk.Satisfies)
regset() { # <kind> <name> <version>
  jq -c --arg k "$1" --arg n "$2" --arg v "$3" '(.packages[] | select(.kind == $k and .name == $n) | .version) = $v' "$r/scripts/kit-registry-fixture.json" >"$tmp/m" && mv "$tmp/m" "$r/scripts/kit-registry-fixture.json"
}
rangecase() { # <range> <registry version> in|out
  fixture; mutate "(.plugins[] | select(.name == \"hn\") | .range) = \"$1\""; regset plugin hn "$2"; pmutate '.version = "0.0.1"' # the repo plugin never satisfies, so no "waits for release" note
  if [ "$3" = in ]; then passes "range $1 accepts $2"; else expect_fail "range $1 refuses $2" "FAIL  ranges +plugin hn $2 .*outside the range [^ ]+( [^ ]+)? the kit asks for"; fi
}
rangecase '^1.2' 1.3.0 in
rangecase '^1.2' 2.0.0 out
rangecase '^1.2' 1.1.9 out
rangecase '^1' 1.9.9 in
rangecase '^0' 0.9.0 in
rangecase '^0' 1.0.0 out
rangecase '^0.2.0' 0.3.0 out
rangecase '^0.2.0' 0.2.7 in
rangecase '^0.0.3' 0.0.3 in
rangecase '^0.0.3' 0.0.4 out
rangecase '~1' 1.9.0 in
rangecase '~1' 2.0.0 out
rangecase '~1.2' 1.2.9 in
rangecase '~1.2' 1.3.0 out
rangecase '>=0.2.0 <0.4.0' 0.3.0 in
rangecase '>=0.2.0 <0.4.0' 0.4.0 out
rangecase '<0.4' 0.3.9 in
rangecase '<0.4' 0.4.0 out
rangecase '>1.0' 1.0.0 out
rangecase '<=1.3' 1.3.0 in
rangecase '1.3.0' 1.3.0 in
rangecase '=1.3' 1.3.1 out
rangecase '^v1.2' 1.3.0 in
fixture; mutate '(.themes[] | select(.name == "hn-classic") | .range) = "^0.9"'; expect_fail "theme out of range" 'FAIL  ranges +theme hn-classic 1.2.2 '
fixture; mutate '(.plugins[] | select(.name == "hn") | .range) = "^2"'; echo "hn plugin hn" >"$r/scripts/kit-range-known.txt"
passes "known out-of-range entry passes"
fixture; echo "hn plugin hn" >"$r/scripts/kit-range-known.txt"; expect_fail "known entry whose range now accepts" 'in range now: remove it'
fixture; mutate '(.plugins[] | select(.name == "hn") | .range) = "^2"'; regset plugin hn 1.3.0; pmutate '.version = "2.0.0"'
passes "plugin and kit bumped together wait for the release"
fixture; mutate '(.plugins[] | select(.name == "hn") | .range) = "^2"'; regset plugin hn 3.0.0; pmutate '.version = "2.0.0"'
expect_fail "above the range is not pending" 'FAIL  ranges'
fixture; mutate '(.plugins[] | select(.name == "hn") | .range) = "^2"'; regset plugin hn 1.3.0
expect_fail "below the range, plugin not bumped" 'FAIL  ranges'
fixture; jq 'del(.packages[] | select(.name == "hn" and .kind == "plugin"))' "$r/scripts/kit-registry-fixture.json" >"$tmp/m" && mv "$tmp/m" "$r/scripts/kit-registry-fixture.json"
passes "plugin not in the registry fixture"
fixture; rm "$r/scripts/kit-registry-fixture.json"; expect_fail "missing registry fixture" 'FAIL  ranges +registry fixture'

((fails == 0)) || { echo "test-check-kit: $fails case(s) failed" >&2; exit 1; }
echo "test-check-kit: all cases passed"
