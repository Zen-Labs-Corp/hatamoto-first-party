#!/usr/bin/env bash
# check-contract.sh: acceptance of kits/tours/kit.json and README.md against contract/tour.json and contract/guide.json.
# Usage: bash kits/tours/check-contract.sh
set -euo pipefail
export LC_ALL=C.UTF-8
cd "$(git rev-parse --show-toplevel)"

d=kits/tours
kj=$d/kit.json
fails=0
ok() { printf 'ok    %-4s %s\n' "$1" "$2"; }
bad() { printf 'FAIL  %-4s %s\n' "$1" "${2//$'\n'/$'\n'            }"; fails=$((fails + 1)); }

# K1: kit.json schemas are the two contract files, in order
if jq -e --slurpfile t $d/contract/tour.json --slurpfile g $d/contract/guide.json '.schemas == [$t[0], $g[0]]' "$kj" >/dev/null; then
  ok K1 "kit.json schemas equal the contract files"
else bad K1 "kit.json schemas differ from contract/tour.json and contract/guide.json"; fi

# K3: plugins, theme, page slugs, switches, requires kit.forms and kit.page-doc, the sample tours, the private-tour form, no unexpected key
p=$(jq -r '
  (if .plugins | map(.name) == ["event-tickets","reviews","form-alerts","share-buttons"] then empty else "plugin names" end),
  (if .plugins | map(.range) == ["^0.8","^0.1","^0.1","^0.1"] then empty else "plugin ranges" end),
  (if [.plugins[].grant] | all(. == "all") then empty else "a plugin grant is not all" end),
  (if [.plugins[] | has("settings")] | any then "plugin settings in a kit" else empty end),
  (if .themes == [{"name":"yuugen","range":">=0.3.2 <1.0.0","activate":true}] then empty else "theme" end),
  (if .pages | map(.slug) == ["home","private-tours","reviews","about","faq","meeting-points","contact","booking-terms","cancellation-policy","privacy","sample-old-town-walk","sample-food-tasting"] then empty else "page slugs" end),
  (if .switches == {"homepage":"home"} then empty else "switches" end),
  (if .sdk == "^0.36" then empty else "sdk must be ^0.36" end),
  (if .forms[0].settings | .retention_days == 365 and .no_ip == true and .store_submissions == true then empty else "private-tour settings" end),
  (if .requires == ["forms.autocomplete","kit.forms","kit.page-doc"] then empty else "requires must be [forms.autocomplete, kit.forms, kit.page-doc]" end),
  (if [.forms[]? | .slug] == ["private-tour"] then empty else "forms must be [private-tour]" end),
  (if [.forms[0].fields[]? | .name] == ["name","email","phone","date","group_size","message"] and [.forms[0].fields[]? | .type] == ["text","email","phone","date","number","textarea"] then empty else "private-tour fields" end),
  (if [.pages[] | select(.slug == "private-tours") | (.blocks[]?.props.body?, .page_doc.nodes[]?.c[]?.p.content.body?) // ""] | join(" ") | (contains("[form slug=\"private-tour\"]") and contains("href=\"/contact\"")) then empty else "private-tours page lacks the form or the contact link" end),
  (if (keys - ["name","version","kit","sdk","title","description","requires","plugins","themes","schemas","forms","pages","menus","switches"]) == [] then empty else "unexpected top-level key" end)' "$kj")
[ -z "$p" ] && ok K3 "plugins, ranges, grants, theme, page slugs, switches, requires, private-tour form" || bad K3 "$p"

# K4: menus; every url is a kit page, /tours or /guides
p=$(jq -r '
  (.pages | map("/" + .slug) + ["/tours", "/guides"]) as $paths
  | (if [.menus[] | select(.location == "header") | .items[].label] == ["Tours","Private tours","Guides","Reviews","FAQ","Book now"] then empty else "header labels" end),
    (if [.menus[] | select(.location == "footer") | .items[].label] == ["About","Contact","Meeting points","Booking terms","Cancellation policy","Privacy"] then empty else "footer labels" end),
    (.menus[].items[] | select(.url as $u | $paths | index($u) | not) | "menu url is no kit page: " + .url)' "$kj")
[ -z "$p" ] && ok K4 "menus: 6 header, 6 footer, every url a kit page or archive" || bad K4 "$p"

# K5: home blocks
p=$(jq -r '
  ([.pages[] | select(.slug == "home") | .blocks[].type]) as $t
  | (if $t == ["hero","tour_cards","reviews","guide_cards","content","content"] then empty else "home block types" end),
    (if [.pages[].blocks[]?.type | select(startswith("ext."))] | length == 0 then empty else "ext. block type" end)' "$kj")
[ -z "$p" ] && ok K5 "home blocks, no ext. block type" || bad K5 "$p"

# K6: legal pages carry the owner marker; the cancellation page the EU note
p=$(jq -r '
  (["booking-terms","cancellation-policy","privacy"][] as $s
    | select([.pages[] | select(.slug == $s) | (.blocks[]?.props.body?, .page_doc.nodes[]?.c[]?.p.content.body?) // ""] | join(" ") | contains("Edit before publishing") | not)
    | "no Edit before publishing on " + $s),
  (if [.pages[] | select(.slug == "cancellation-policy") | (.blocks[]?.props.body?, .page_doc.nodes[]?.c[]?.p.content.body?) // ""] | join(" ") | contains("14-day") then empty else "cancellation-policy lacks the 14-day note" end)' "$kj")
[ -z "$p" ] && ok K6 "legal markers and the withdrawal note" || bad K6 "$p"

# K7: no entries key, no theme settings, no time of day, no script
if jq -e '(keys | any(. == "entries" or . == "theme_settings") | not)
    and ([.. | strings | select(test("\\b[0-2]?[0-9]:[0-5][0-9]\\b|<script|<svg|\\bselect \\*|\\binsert into\\b"; "i"))] | length == 0)
    and ([.. | strings | select(contains("Add your enquiry form"))] | length == 0)' "$kj" >/dev/null; then
  ok K7 "no entries, theme settings, times or script"
else bad K7 "sample content, theme settings, a time of day or script text in kit.json"; fi

# K8: sample tours: the last pages, type tour, labelled, each a page_doc with the Book a time widget only
p=$(jq -r '
  [.pages[] | select(.schema == "tour")] as $t
  | (if ($t | map(.slug)) == ["sample-old-town-walk","sample-food-tasting"] then empty else "sample tour slugs" end),
    (if (.pages[-($t | length):] | map(.schema) | all(. == "tour")) then empty else "sample tours must be the last pages" end),
    ($t[] | select((.name | startswith("Sample tour: ")) | not) | "not labelled Sample tour: " + .slug),
    ($t[] | select(has("blocks") or has("parent") or has("homepage")) | "blocks, parent or homepage on " + .slug),
    ($t[] | select(.page_doc.v != 2 or (.page_doc.nodes | length) != 1 or .page_doc.nodes[0].t != "event-tickets_book-time") | "page_doc is not one Book a time node on " + .slug),
    ($t[] | select([.page_doc.nodes[0].c[]? | select(.t == "loop" and .p.source == "ext.event-tickets.next") | .c[]?.t] != ["event-tickets_slot-time","loopempty"]) | "Book a time lacks the next-times loop on " + .slug),
    (if .schemas[0].schema | has("required") then "tour must not require a field (kit pages carry no field data)" else empty end)' "$kj")
[ -z "$p" ] && ok K8 "2 sample tours last, labelled, one Book a time widget each, tour requires no field" || bad K8 "$p"

# K9: the nine starter pages (schema page, not home) are page_docs that open with a core heading node of level 1 (a rich-text body cannot hold an h1: the editor turns it into a paragraph on the first edit), no other h1, none in a body; home has none in a body
p=$(jq -r '
  [.pages[] | select((.schema // "page") == "page" and .slug != "home")] as $s
  | (if ($s | length) == 9 then empty else "found \($s | length) starter pages, want 9" end),
    ($s[] | . as $p
      | (if has("blocks") or (.page_doc | type) != "object" then "page \($p.slug): not a page_doc" else empty end),
        (if ($p.page_doc.nodes[0]? | .t == "heading" and .p.level == 1 and (.p.text | length) > 0) then empty else "page \($p.slug): first node is not a level 1 heading with text" end),
        (if [$p.page_doc | .. | objects | select(.t? == "heading" and .p.level? == 1)] | length == 1 then empty else "page \($p.slug): want exactly one level 1 heading node" end),
        (if [$p.page_doc | .. | strings | select(test("<h1[ >]"))] | length == 0 then empty else "page \($p.slug): an h1 inside a rich-text body" end)),
    (if [.pages[] | select(.slug == "home") | (.blocks[]?.props.body?) // "" | select(test("<h1[ >]"))] | length == 0 then empty else "home: an h1 in a body (the hero is the h1)" end)' "$kj")
[ -z "$p" ] && ok K9 "9 starter pages: a level 1 heading node first, no h1 in a body; home h1 is the hero" || bad K9 "$p"

# R1: README sections, setup steps, care permission, licence
p=""
[ "$(grep '^## ' $d/README.md | tr '\n' '|')" = "## What it creates|## What the owner ticks on the review screen|## Permissions|## After applying|## Data kept|## Updating an existing site|## Apply|" ] \
  || p="README headings differ from the 7 expected sections"
[ "$(awk '/^## After applying/{on=1;next} /^## /{on=0} on && /^[0-9]+\. /' $d/README.md | wc -l)" -eq 7 ] || p="$p"$'\n'"README After applying must hold 7 numbered steps"
grep -qF builder.island $d/README.md || p="$p"$'\n'"README must name builder.island"
grep -qF client.key $d/README.md || p="$p"$'\n'"README must name client.key"
cmp -s kits/hotel/LICENSE $d/LICENSE || p="$p"$'\n'"LICENSE differs from kits/hotel/LICENSE"
[ -z "$p" ] && ok R1 "README sections, 7 steps, care permissions (builder.island, client.key), licence" || bad R1 "${p#$'\n'}"

# no en or em dash, and no private path, in the kit files
files=("$d"/*.* "$d"/contract/*)
if LC_ALL=C grep -nP '\xe2\x80[\x93\x94]' "${files[@]}" >/dev/null; then bad dash "en or em dash found"; else ok dash "no en or em dash"; fi
priv="\.p""i/|Goland""Projects|/ho""me/"
if grep -nE "$priv" "${files[@]}" >/dev/null; then bad priv "private path found"; else ok priv "no private path"; fi

exit $((fails > 0))
