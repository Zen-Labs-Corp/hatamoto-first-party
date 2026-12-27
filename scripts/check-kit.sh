#!/usr/bin/env bash
# check-kit.sh - check one kit (kits/<name>): core's own checker (the core
# pinned in .hatamoto-core), then what core cannot see offline: parity with the
# first-party plugins the kit names (schema files, kit-schemas and their
# optional <slug>.settings.json, a kit's own contract/<slug>.json, kits/courses: the members course contract), block types, repeated page titles, page and menu
# block prop shapes (contact_info address; no empty link_list, press_bio, press_contacts or press_photos without a hint), targets (a listed public plugin route, a kit type archive or, with settings.feed true, its feed.xml / atom.xml), form references, comment settings, permission grants, neutrality, and a pack round trip. One ok/FAIL line per
# step, all steps run; exit 1 on any FAIL.
#
# A kit page's full path follows its kit content type's url_pattern ({slug},
# {path}, {parent}, as core renders it); a `page` page or a type without
# url_pattern is /<slug>, a child /<parent>/<slug> (core's nested pages).
# A block counts as plugin <p>'s when its type is a <p> section or its
# props.anchor is <p> (the plugin's placeholder block). The homepage page
# renders at "/", so it is never a stray plugin page. A plugin that declares no
# page_paths owns no page, so its sections may sit on any page. A section listed
# in scripts/kit-free-sections.txt for <p> renders without render.page: it may
# sit on any page and never counts as a <p> section here. In step 5 such a
# section of a kit plugin also passes before the plugin ships it, with a note: it counts as
# pending only while neither plugins/<p>/sections/<s>.html nor plugins/<p>/partials/<s>.html
# exists (a name that exists only as a partial is no block type and fails step 5).
# scripts/kit-planned-sections.txt lists sections a plugin's CONTRACT.md declares but has not built yet:
# the same step 5 note, but step 6 does not treat them as free; it checks them once the section file exists.
#
# Step 9b (ranges) fails when a plugin or theme range excludes the version the registry serves, the
# version core's kit apply would resolve. Refresh the offline copy with
#   curl -fsS https://hatamoto.dev/registry.json | jq '{source:"https://hatamoto.dev/registry.json", issued_at:.index.issued_at, packages:([.index.packages[]|{kind,name,version}]|sort_by(.kind,.name))}' > scripts/kit-registry-fixture.json
# scripts/kit-range-known.txt lists "<kit> <kind> <name>" entries already out of range (fix each in its own change).
#
# Usage: scripts/check-kit.sh kits/<name>
# Env: HATAMOTO_BIN        hatamoto binary (default: scripts/hatamoto-bin.sh builds the pinned core)
#      BUILTIN_SECTIONS    block types that need no plugin (default "content")
#                          (block types of the kit's themes: scripts/kit-theme-sections.txt;
#                          plugins that own a props.anchor block: scripts/kit-anchor-plugins.txt;
#                          free sections: scripts/kit-free-sections.txt;
#                          plugin page paths a kit may leave out: scripts/kit-optional-paths.txt)
#      CHECK_KIT_STRICT    1 turns every pending section a kit page uses (declared, not built) into a
#                          FAIL; scripts/build-kit.sh sets it, CI's check does not
#      KIT_REGISTRY        registry fixture (default scripts/kit-registry-fixture.json)
#      KIT_RANGE_KNOWN     known out-of-range list (default scripts/kit-range-known.txt)
#      BUILTIN_PATHS       public paths core serves on a fresh site that a menu may link (default "/blog /feed.xml")
#      CARE_PERMISSIONS    permissions the review screen leaves to the owner's own tick
#                          (default below; ui.allow:* is always one)
#      TITLE_LAYOUTS       "<theme>:<schema>" pairs whose layout prints the page name as h1
#                          (default "kasumi:class-booking-page"; empty disables the step); a content
#                          block headline equal to the page name on such a page shows the title twice
set -euo pipefail
export LC_ALL=C.UTF-8

die() { echo "check-kit: $*" >&2; exit 1; }

[ $# -eq 1 ] || die "usage: scripts/check-kit.sh kits/<name>"
cd "$(git rev-parse --show-toplevel)"
dir=${1%/}
name=${dir#kits/}
[[ $dir == kits/* && $name =~ ^[a-z][a-z0-9-]{1,39}$ && -f $dir/kit.json ]] || die "$1: not kits/<name> with a kit.json"
k=$dir/kit.json
jq -e 'type == "object"' "$k" >/dev/null 2>&1 || die "$k: not a JSON object"
[ "$(jq -r '.name // ""' "$k")" = "$name" ] || die "$k: name $(jq -r '.name // ""' "$k") is not the folder name $name"
version=$(jq -r '.version // ""' "$k")
BIN=${HATAMOTO_BIN:-$(scripts/hatamoto-bin.sh)}
builtin=${BUILTIN_SECTIONS:-content}
builtin_paths=${BUILTIN_PATHS:-/blog /feed.xml}
title_layouts=${TITLE_LAYOUTS-kasumi:class-booking-page}
core_attrs='["seo","no_index","meta_title","meta_title_exact","meta_description","canonical_url","schema_type","custom_jsonld","jsonld_webpage","jsonld_breadcrumb","hide_from_sitemap","breadcrumb_title","primary_term","og_image","og_title","og_description"]'
care=${CARE_PERMISSIONS:-site.scripts builder.island http.fetch.any entities.filter client.key entities.write.own comments.moderate access.identity}

fails=0
ok()  { printf 'ok    %-14s %s\n' "$1" "$2"; }
bad() { printf 'FAIL  %-14s %s\n' "$1" "${2//$'\n'/$'\n'                      }"; fails=$((fails + 1)); }
# report <step> <problems> <ok text>: one line per step
report() { if [ -z "$2" ]; then ok "$1" "$3"; else bad "$1" "${2%$'\n'}"; fi; }

# the full path of a kit page: its kit content type's url_pattern when it has one
# (as core renders it), else /slug or /parent/slug (the built-in page type; one
# level of nesting). A pattern with a date part falls back to the plain path.
fp_def='
  def render($pat; $slug; $par):
    ($pat | split("/") | map(select(. != ""))) as $segs
    | if any($segs[]; . == "{year}" or . == "{month}" or . == "{day}") then null
      else "/" + ([$segs[]
          | if . == "{path}" then (if $par == "" then $slug else $par + "/" + $slug end)
            elif . == "{slug}" then $slug
            elif . == "{parent}" then (if $par == "" then empty else $par end)
            else . end] | join("/")) end;
  def fp($all; $sch): . as $x
    | (if ($x.parent // "") == "" then ""
       else first($all[] | select(.slug == $x.parent and (.parent // "") == "")) | .slug end) as $par
    | (if ($x.schema // "page") == "page" then ""
       else (first($sch[]? | objects | select(.slug == $x.schema) | .settings.url_pattern? | strings) // "") end) as $pat
    | (if $pat != "" then render($pat; $x.slug; $par) else null end)
      // (if $par == "" then "/" + $x.slug else "/" + $par + "/" + $x.slug end);
  def known_paths($core): . as $root | (.pages // []) as $ps
    | [$ps[] | fp($ps; ($root.schemas // []))] + (if any($ps[]; (.homepage // false) or .slug == ($root.switches.homepage // "")) then ["/"] else [] end)
      + [$root.schemas[]? | objects | .settings.archive_path? // empty | strings]
      + [$root.schemas[]? | objects | select(.settings.feed? == true)
         | .settings.archive_path? // empty | strings | select(. != "") | sub("/+$"; "")
         | (. + "/feed.xml"), (. + "/atom.xml")]
      + ($core | split(" ") | map(select(. != "")));'
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

# the kit's plugins that live in this repo
plugs=()
while read -r p; do
  [ -n "$p" ] && [ -f "plugins/$p/plugin.json" ] && plugs+=("$p")
done < <(jq -r '.plugins[]?.name' "$k")

# section types of a plugin, one per line
sections_of() { for f in "plugins/$1"/sections/*.html; do if [ -f "$f" ]; then basename "$f" .html; fi; done; }
# a JSON array of every section type of the kit's repo plugins
all_sections=$(for p in "${plugs[@]}"; do sections_of "$p"; done | jq -R . | jq -cs .)
# a JSON array of the section types of the kit's themes (scripts/kit-theme-sections.txt)
theme_sections=$(jq -r '.themes[]?.name' "$k" | while read -r t; do
  if [ -f scripts/kit-theme-sections.txt ]; then
    awk -v t="$t" '!/^#/ && $1 == t && NF == 2 {print $2}' scripts/kit-theme-sections.txt
  fi
done | jq -R . | jq -cs .)

# a JSON array of the plugins whose pages replace a props.anchor block (scripts/kit-anchor-plugins.txt)
anchor_plugins=$({ [ ! -f scripts/kit-anchor-plugins.txt ] || awk '!/^#/ && NF == 1 {print $1}' scripts/kit-anchor-plugins.txt; } | jq -R . | jq -cs .)

# a JSON array of "<plugin> <section>" that render without render.page (scripts/kit-free-sections.txt)
free_sections=$({ [ ! -f scripts/kit-free-sections.txt ] || awk '!/^#/ && NF == 2 {print $1 " " $2}' scripts/kit-free-sections.txt; } | jq -R . | jq -cs .)

# a JSON array of "<plugin> <path>" public GET routes a kit may link to (scripts/kit-public-routes.txt)
public_routes=$({ [ ! -f scripts/kit-public-routes.txt ] || awk '!/^#/ && NF == 2 {print $1 " " $2}' scripts/kit-public-routes.txt; } | jq -R . | jq -cs .)

# a JSON array of {p, s, f}: free sections ('<p> <s>' in scripts/kit-free-sections.txt) and planned
# sections (scripts/kit-planned-sections.txt, f is the file) of the kit's repo
# plugins that have neither plugins/<p>/sections/<s>.html nor plugins/<p>/partials/<s>.html yet;
# step 5 accepts them with a note (CHECK_KIT_STRICT=1: it fails them)
pending=$(for p in "${plugs[@]}"; do
  for list in kit-free-sections.txt kit-planned-sections.txt; do
    [ -f "scripts/$list" ] || continue
    awk -v p="$p" '!/^#/ && NF == 2 && $1 == p {print $2}' "scripts/$list" | while read -r s; do
      [ -f "plugins/$p/sections/$s.html" ] || [ -f "plugins/$p/partials/$s.html" ] || jq -cn --arg p "$p" --arg s "$s" --arg f "$list" '{p: $p, s: $s, f: $f}'
    done
  done
done | jq -cs .)

# 1. files: only what core allows in a kit directory (core packs only kit.json and docs; kits/dealer, kits/directory and kits/jobs
# also carry their contract sources as flat files, kits/tours carries contract/tour.json and contract/guide.json, and
# kits/clinic carries contract/condition.json, which `kit pack` leaves out; kits/photo carries CONTRACT.md and
# contract/<slug>.json, which `kit pack` leaves out; kits/saas carries CONTRACT.md, contract/<slug>.json and
# contract/forms.json, kits/band carries CONTRACT.md, contract/release.json and contract/video.json, kits/winery and kits/cowork carry CONTRACT.md, and kits/conference carries contract/session.json, contract/speaker.json and contract/sponsor.json (no CONTRACT.md: its contract lives in plugins/agenda/CONTRACT.md) and, like tours, clinic and podcast, check-contract.sh, which `kit pack` leaves out)
allow='kit\.json|README\.md|LICENSE|CHANGELOG\.md'
case $name in
  dealer) allow="$allow|CONTRACT\.md|listing\.schema\.json|forms\.json|check-contract\.sh" ;;
  directory) allow="$allow|CONTRACT\.md|forms\.md|listing\.schema\.json|category\.schema\.json|area\.schema\.json|check-contract\.sh" ;;
  jobs) allow="$allow|CONTRACT\.md|listing\.schema\.json|company\.schema\.json|forms\.json|check-contract\.sh" ;;
  tours) allow="$allow|contract/tour\.json|contract/guide\.json|check-contract\.sh" ;;
  clinic) allow="$allow|contract/condition\.json|check-contract\.sh" ;;
  photo) allow="$allow|CONTRACT\.md|contract/project\.json|contract/package\.json" ;;
  saas) allow="$allow|CONTRACT\.md|contract/feature\.json|contract/customer\.json|contract/update\.json|contract/forms\.json" ;;
  band) allow="$allow|CONTRACT\.md|contract/release\.json|contract/video\.json" ;;
  conference) allow="$allow|contract/session\.json|contract/speaker\.json|contract/sponsor\.json|check-contract\.sh" ;;
  winery) allow="$allow|CONTRACT\.md" ;;
  cowork) allow="$allow|CONTRACT\.md" ;;
  podcast) allow="$allow|check-contract\.sh" ;;
esac
extra=$(git ls-files --cached --others --exclude-standard -- "$dir" | sed "s#^$dir/##" \
  | { grep -vxE "$allow" || true; } | sed 's/^/unexpected file: /')
report files "$extra" "only kit.json and docs in $dir"

# 2. kit check: core's own checker
# a requires name core does not know can never be applied; "needs a newer Hatamoto" stays a note
if "$BIN" kit check "$dir" --expect-name "$name" >"$tmp/check" 2>&1 && ! grep -q 'which this Hatamoto does not know' "$tmp/check"; then
  ok "kit check" "$(head -1 "$tmp/check")"
  grep '^note:' "$tmp/check" | sed 's/^/                      /' || true
else
  bad "kit check" "$(cat "$tmp/check")"
fi

# 3. schema shape: the rules core's schema validator enforces when a kit is applied
# Replicates ValidateSchemaShape (backend/internal/entity/validation.go in the core
# pinned in .hatamoto-core) with its wording: `kit check` and `kit apply --dry-run`
# do not call it, so a schema core refuses at apply passes them. The Draft 2020-12
# compile that core runs after the shape check is NOT replicated. Unlike core, which
# stops at the first error, this reports every problem.
probs=$(jq -r '
def pr: if . == "" then "root" else . end;
def jp($p; $c): if $p == "" then $c else $p + "." + $c end;
def reserved: ["__proto__","constructor","prototype","hasOwnProperty","isPrototypeOf","propertyIsEnumerable","toString","valueOf","__defineGetter__","__defineSetter__","__lookupGetter__","__lookupSetter__"];
def shape($p):
  if has("type") | not then ["\($p | pr) missing '"'"'type'"'"'"]
  elif (.type | type) != "string" then ["\($p | pr) '"'"'type'"'"' must be a string"]
  elif .type as $t | (["string","number","integer","boolean","array","object"] | index($t)) == null then
    ["\($p | pr) unsupported type \(.type | tojson) (allowed: string, number, integer, boolean, array, object)"]
  elif .type == "object" then
    . as $n
    | (if has("additionalProperties") then ["\($p | pr) '"'"'additionalProperties'"'"' is not allowed (closed shapes only)"] else [] end)
    + (if has("patternProperties") then ["\($p | pr) '"'"'patternProperties'"'"' is not allowed (closed shapes only)"] else [] end)
    + (if has("properties") | not then ["\($p | pr) of type '"'"'object'"'"' missing '"'"'properties'"'"'"]
       elif (.properties | type) != "object" then ["\($p | pr) '"'"'properties'"'"' must be an object"]
       else
         ([.properties | to_entries[] | . as $e
           | if (reserved | index($e.key)) != null then ["property name \($e.key | tojson) is reserved"]
             elif ($e.key | test("\\A[A-Za-z_][A-Za-z0-9_]*\\z") | not) then ["property name \($e.key | tojson) must match ^[A-Za-z_][A-Za-z0-9_]*$"]
             elif ($e.value | type) != "object" then ["properties.\($e.key) must be an object"]
             else $e.value | shape(jp($p; "properties." + $e.key)) end] | add // [])
         + (if $n | has("required") | not then []
            elif ($n.required | type) != "array" then ["\($p | pr) '"'"'required'"'"' must be an array"]
            else [$n.required[] | . as $r | if ($r | type) != "string" then "\($p | pr) '"'"'required'"'"' entries must be strings"
                  elif ($n.properties | has($r)) then empty
                  else "\($p | pr) '"'"'required'"'"' references unknown property \($r | tojson)" end] end)
       end)
  elif .type == "array" then
    if has("items") | not then ["\($p | pr) of type '"'"'array'"'"' missing '"'"'items'"'"'"]
    elif (.items | type) != "object" then ["\($p | pr) '"'"'items'"'"' must be an object"]
    elif .items.type == "array" then ["\(jp($p; "items.type")) '"'"'array'"'"' not allowed (nested repeater)"]
    else .items | shape(jp($p; "items")) end
  elif .type == "string" and has("enum") then
    if (.enum | type) != "array" then ["\($p | pr) '"'"'enum'"'"' must be an array"]
    elif (.enum | length) == 0 then ["\($p | pr) '"'"'enum'"'"' must contain at least one option"]
    else [.enum | to_entries[] | select(.value | type != "string") | "\($p | pr) '"'"'enum[\(.key)]'"'"' must be a string"] end
  else [] end;
.schemas[]? | if type != "object" then "schemas[] entry is not an object" else (.slug as $s | .schema
| if type != "object" then "schema \($s): root must be an object"
  elif (tojson | utf8bytelength) > 65536 then "schema \($s): schema too large: exceeds 65536-byte limit"
  else shape("")[] | "schema \($s): \(.)" end) end' "$k")
report "schema shape" "$probs" "every schema follows core's shape rules"

# 4. schema parity: the kit's schema is the plugin's schema file (entity_schema) or kit-schemas file, same fields
probs=""
for p in "${plugs[@]}"; do
  s=$(jq -r '.entity_schema // empty' "plugins/$p/plugin.json")
  [ -n "$s" ] || continue
  f=plugins/$p/schemas/$s.json
  if [ ! -f "$f" ]; then probs+="$p: $f is missing"$'\n'; continue; fi
  if ! jq -e --arg s "$s" 'any(.schemas[]? | objects; .slug == $s)' "$k" >/dev/null; then
    probs+="$p: kit has no schema $s"$'\n'; continue
  fi
  if ! diff -q <(jq -S --arg s "$s" '.schemas[]? | objects | select(.slug == $s) | .schema' "$k") <(jq -S . "$f") >/dev/null; then
    probs+="$p: kit schema $s differs from $f"$'\n'
  fi
  want=$(jq -c '(.entity_fields // []) | sort' "plugins/$p/plugin.json")
  have=$(jq -c --arg s "$s" '[.schemas[]? | objects | select(.slug == $s) | .schema.properties // {} | keys[]] | sort' "$k")
  # every schema property must be an entity_field; an entity_field may be missing from the schema only when
  # it is a core attribute key (the plugin's entity_fields doc, core PLUGIN_API.md SEO fields)
  bad_diff=$(jq -nc --argjson w "$want" --argjson h "$have" --argjson c "$core_attrs" '{extra: ($h - $w), missing: (($w - $h) - $c)}')
  jq -e '.extra == [] and .missing == []' <<<"$bad_diff" >/dev/null || probs+="$p: kit schema $s fields $have, plugin entity_fields $want (only core attribute keys may be missing from the schema)"$'\n'
done
# contract/<slug>.json in the kit folder (kits/photo, kits/saas, kits/band and kits/conference): the contract source the kit inlines verbatim (whole entry:
# slug, name, settings, schema); contract/forms.json is the kit forms array, verbatim. The folder is named contract/, not schemas/: core's kit pack refuses a schemas/ directory.
case $name in photo|saas|band|conference)
  for f in "$dir"/contract/*.json; do
    [ -f "$f" ] || continue
    s=$(basename "$f" .json)
    if [ "$s" = forms ]; then
      diff -q <(jq -S '.forms // null' "$k") <(jq -S . "$f") >/dev/null || probs+="kit forms differ from $f"$'\n'
      continue
    fi
    jq -e --arg s "$s" 'any(.schemas[]? | objects; .slug == $s)' "$k" >/dev/null || { probs+="kit has no schema $s ($f)"$'\n'; continue; }
    diff -q <(jq -S --arg s "$s" '.schemas[]? | objects | select(.slug == $s)' "$k") <(jq -S . "$f") >/dev/null || probs+="kit schema $s differs from $f"$'\n'
  done ;;
esac
# kits/courses: the members course contract entries (plugins/members/courses/schemas), whole entry; members has no entity_schema.
if [ "$name" = courses ]; then
  compgen -G 'plugins/members/courses/schemas/*.json' >/dev/null || probs+="plugins/members/courses/schemas has no contract file"$'\n'
  for f in plugins/members/courses/schemas/*.json; do
    [ -f "$f" ] || continue
    s=$(basename "$f" .json)
    jq -e --arg s "$s" 'any(.schemas[]? | objects; .slug == $s)' "$k" >/dev/null || { probs+="kit has no schema $s ($f)"$'\n'; continue; }
    diff -q <(jq -S --arg s "$s" '.schemas[]? | objects | select(.slug == $s)' "$k") <(jq -S . "$f") >/dev/null || probs+="kit schema $s differs from $f"$'\n'
  done
fi
# kit-schemas/<slug>.json: a type the kit owns and the plugin reads (never packed);
# every kit that lists the plugin ships it unchanged. An optional
# kit-schemas/<slug>.settings.json holds settings the kit entry must carry
# (e.g. {"url_pattern":"/products/{slug}"}): each key must equal the entry's
# .settings key, so a kit cannot drift from the page paths the plugin serves.
# own_settings lists the keys a kit's own contract moves (a type's address is not a plugin
# page path: the plugin reads entry paths from core); every other key stays the plugin's.
own_settings=""
case $name in
  clinic) own_settings="service.url_pattern service.archive_path team-member.url_pattern team-member.archive_path" ;;
  winery) own_settings="experience.url_pattern space.url_pattern menu.url_pattern" ;;
esac
# Bounds the clinic kit adds to the service schema (maxLength on short plain-text fields, so core's admin shows a plain
# box and not the rich editor). Stripped from the KIT side only, so a bound the plugin file gains still shows as drift.
bound_fields=""
case $name in
  clinic) bound_fields="service.summary service.price_note" ;;
esac
# skip_schemas lists plugin/schema pairs a kit leaves out on purpose
skip_schemas=""
case $name in
  # venue: its own types are space, package and story; no project or service-area pages
  venue) skip_schemas="quotes/project quotes/service-area" ;;
esac
for p in "${plugs[@]}"; do
  for f in "plugins/$p"/kit-schemas/*.json; do
    [ -f "$f" ] || continue
    [[ $f == *.settings.json ]] && continue
    s=$(basename "$f" .json)
    [[ " $skip_schemas " == *" $p/$s "* ]] && continue
    if ! jq -e --arg s "$s" 'any(.schemas[]? | objects; .slug == $s)' "$k" >/dev/null; then
      probs+="$p: kit has no schema $s"$'\n'; continue
    fi
    kitdel='.'
    for bf in $bound_fields; do
      [[ $bf == "$s."* ]] && kitdel+=" | del(.properties.\"${bf#*.}\".maxLength)"
    done
    if ! diff -q <(jq -S --arg s "$s" '.schemas[]? | objects | select(.slug == $s) | .schema | '"$kitdel" "$k") <(jq -S . "$f") >/dev/null; then
      probs+="$p: kit schema $s differs from $f"$'\n'
    fi
    sf=plugins/$p/kit-schemas/$s.settings.json
    [ -f "$sf" ] || continue
    jq -e 'type == "object"' "$sf" >/dev/null 2>&1 || { probs+="$p: $sf is not a JSON object"$'\n'; continue; }
    while IFS=$'\t' read -r key want; do
      [[ " $own_settings " == *" $s.$key "* ]] && continue
      got=$(jq -c --arg s "$s" --arg key "$key" '[.schemas[]? | objects | select(.slug == $s) | .settings[$key]?] | first // "(unset)"' "$k")
      [ "$got" = "$want" ] || probs+="$p: kit schema $s $key is $got, want $want"$'\n'
    done < <(jq -r 'to_entries[] | [.key, (.value | tojson)] | @tsv' "$sf")
  done
done
report "schema parity" "$probs" "${plugs[*]:-no plugin}: kit schema equals the plugin schema file"

# 5. sections: every block type is a built-in or a section of a kit plugin or theme
strict=${CHECK_KIT_STRICT:-0}
probs=$(jq -r --argjson known "$all_sections" --argjson theme "$theme_sections" --argjson pending "$pending" --arg builtin "$builtin" --arg strict "$strict" '
  ($builtin | split(" ")) as $b | (if $strict == "1" then [] else $pending | map(.s) end) as $ps
  | .pages[]? | .slug as $s | .blocks[]?.type
  | select(. as $t | ($b + $known + $theme + $ps) | index($t) | not)
  | . as $t
  | (first($pending[] | select(.s == $t)) // null) as $pe
  | if $pe != null then "page \($s): block type \($t) is a pending section of \($pe.p) (declared in \($pe.f), plugins/\($pe.p)/sections/\($t).html does not exist), not allowed in a release build"
    else "page \($s): block type \($t) is no section of a kit plugin or theme, or built-in" end' "$k")
report sections "$probs" "every block type is a plugin or theme section, or built-in"
[ "$strict" = 1 ] || jq -r --argjson pending "$pending" --arg kit "$name" '
  .pages[]? | .slug as $s | ([.blocks[]?.type | strings] | unique)[] as $t
  | $pending[] | select(.s == $t)
  | "                      note: \($kit) page \($s) uses \(.p) \(.s), declared in \(.f), not built yet"' "$k"

# 5b. headings: a page whose theme layout prints the page name as h1 (TITLE_LAYOUTS) must not
# repeat it as a content block headline (the page would show its title twice)
probs=$(jq -r --arg tl "$title_layouts" '
  def norm: ascii_downcase | gsub("[^a-z0-9]"; "");
  ($tl | split(" ") | map(select(. != "") | split(":"))) as $pairs
  | [.themes[]? | objects | .name? | strings] as $th
  | .pages[]? | objects | . as $p
  | (($p.schema // "page") | tostring) as $s
  | select(any($pairs[]; .[1] == $s and (.[0] as $t | any($th[]; . == $t))))
  | (($p.name // "") | tostring | norm) as $n
  | select($n != "")
  | .blocks[]? | objects
  | select(.type == "content" and (((.props? // {}) | .headline? // "") | strings | norm) == $n)
  | "page \($p.slug): content headline \(.props.headline | @json) repeats the page name \($p.name | @json), which the \($s) layout already prints"' "$k")
report headings "$probs" "no content headline repeats a page title its layout prints"

# 5c. block props: a contact_info block's address is an object (core's section reads address.street etc.;
# a string renders the section empty). Band blocks (koi-no-yokan) must not ship empty, or a fresh page is bare
# headings: a link_list needs a link with a label and a url, a press_bio a short bio, a press_contacts a row
# with a role, and a press_photos without a photo needs a content block (the owner hint) straight after it.
# The narrowest prop checks; section schemas are not readable offline.
probs=$(jq -r '
  def blank: (. // "") | tostring | gsub("<[^>]*>"; "") | test("\\S") | not;
  .pages[]? | objects | .slug as $s | [.blocks[]? | objects] as $bs
  | ($bs[] | select(.type == "contact_info") | (.props? // {}) | select(has("address") and .address != null and (.address | type) != "object")
     | "page \($s): contact_info address is a \(.address | type), want an object like {\"street\": \"...\"}"),
    ($bs | to_entries[] | .key as $i | .value as $b | ($b.props? // {}) as $p
     | if $b.type == "link_list" and ([($p.links? // [])[]? | objects | select((.url | blank | not) and (.label | blank | not))] | length) == 0
         then "page \($s): link_list has no link with a label and a url (the page shows only the next show)"
       elif $b.type == "press_bio" and ($p.short | blank)
         then "page \($s): press_bio short is empty (the page shows a bare heading)"
       elif $b.type == "press_contacts" and ([($p.contacts? // [])[]? | objects | select(.role | blank | not)] | length) == 0
         then "page \($s): press_contacts has no contact row with a role"
       elif $b.type == "press_photos" and ([($p.photos? // [])[]? | objects | select(.image | blank | not)] | length) == 0 and (($bs[$i + 1].type? // "") != "content")
         then "page \($s): press_photos has no photo and no content block straight after it (the owner hint)"
       else empty end)' "$k")
report "block props" "$probs" "every contact_info address is an object; no empty link_list or press block"

# 6. page parity: one kit page per plugin page path (bar a per-kit omission or a path in
# scripts/kit-optional-paths.txt), and no stray plugin page
# courses: no plans page by owner decision; members serves nothing at /subscribe without a page
# members /directory is the member directory: only a kit built for an association carries that page
# quotes /dates is the date check and calendar: only a kit built for dated resources carries that page
omit_paths="members:/directory quotes:/dates"
case $name in
  # association: no courses, so no enrol page; it still carries /directory
  association) omit_paths=" members:/enrol quotes:/dates" ;;
  courses) omit_paths+=" members:/subscribe" ;;
  # band: no courses, so no enrol page (members /enrol is the course enrol page)
  band) omit_paths+=" members:/enrol" ;;
  # club: no courses, so no enrol page (members /enrol is the course enrol page)
  club) omit_paths+=" members:/enrol" ;;
  # hotel: no house guide page
  hotel) omit_paths+=" stay-booking:/my-stay" ;;
  # museum: no courses, so no enrol page; cart /collections (collection pages) is not used: the museum's
  # /collection is the object archive
  museum) omit_paths+=" members:/enrol cart:/collections" ;;
  # podcast: no courses, so no enrol page
  podcast) omit_paths+=" members:/enrol" ;;
  # parish: no courses, so no enrol page
  parish) omit_paths+=" members:/enrol" ;;
  # venue: no postcode cover check, so no /coverage page; it carries /dates (the date check and calendar)
  venue) omit_paths="members:/directory quotes:/coverage" ;;
  # winery: no courses, so no enrol page; browsing is /shop plus category archives, so no collections page
  winery) omit_paths+=" members:/enrol cart:/collections" ;;
esac
# paths any kit may leave out: "<plugin> <path>" lines of scripts/kit-optional-paths.txt
while read -r p q; do omit_paths+=" $p:$q"; done < <({ [ ! -f scripts/kit-optional-paths.txt ] || awk '!/^#/ && NF == 2 {print $1, $2}' scripts/kit-optional-paths.txt; })
probs=""
for p in "${plugs[@]}"; do
  psec=$(sections_of "$p" | jq -R . | jq -cs .)
  out=$(jq -r --slurpfile m "plugins/$p/plugin.json" --argjson psec "$psec" --argjson anchors "$anchor_plugins" --argjson free "$free_sections" --arg p "$p" --arg omit "$omit_paths" "$fp_def"'
    def has_sec: ($psec | map(select(. as $s | ($free | index($p + " " + $s)) | not))) as $paged
      | any(.blocks[]?; (.type as $t | $paged | index($t) != null) or (($anchors | index($p)) != null and (.props.anchor? // "") == $p));
    # a section in render_page.sections calls render.page by itself: its page needs no declared path
    def has_path_sec: ($psec | map(select(. as $s | (($free | index($p + " " + $s)) | not) and (($m[0].render_page.sections // []) | index($s) | not)))) as $paged
      | any(.blocks[]?; (.type as $t | $paged | index($t) != null) or (($anchors | index($p)) != null and (.props.anchor? // "") == $p));
    . as $root
    | ($m[0].page_paths // []) as $paths
    | ($m[0].page_path_prefixes // []) as $prefixes
    | (.pages // []) as $pages
    | ($root.switches.homepage // "") as $hp
    | [$pages[] | . as $x | {pg: $x, path: ($x | fp($pages; ($root.schemas // []))), home: (($x.homepage // false) or $x.slug == $hp)}] as $fp
    | ($paths[] | select(. != "/") | . as $path
       | select(($omit | split(" ") | index($p + ":" + $path)) == null)
       | select(any($fp[]; .path == $path and (.pg | has_sec)) | not)
       | "\($p): page path \($path) has no kit page at that path with a \($p) section"),
      ($fp[] | select((($paths + $prefixes) | length) > 0 and (.pg | has_path_sec) and (.home | not)) | .path as $path | .pg.slug as $s
       | select(($paths | index($path) | not) and (any($prefixes[]; . as $x | $path | startswith($x)) | not))
       | "\($p): kit page \($s) (\($path)) carries a \($p) section but \($path) is not in its page_paths or page_path_prefixes")' "$k")
  [ -z "$out" ] || probs+="$out"$'\n'
done
report "page parity" "${probs%$'\n'}" "every page path (except /) has a kit page at its full path, no stray plugin page"

# 7. comments: ranges core checks only at apply
probs=$(jq -r '
  .schemas[]? | objects | select(.settings.comments != null) | .slug as $s | .settings.comments as $c
  | (if ($c.order // "") != "" and (["newest","oldest","rank"] | index($c.order) | not)
       then "schema \($s): comments order \($c.order) is not newest, oldest or rank" else empty end),
    ($c.policy // {}) as $p
  | (if $p.max_depth != null and (($p.max_depth | type) != "number" or ($p.max_depth | floor) != $p.max_depth or $p.max_depth < 1 or $p.max_depth > 32)
       then "schema \($s): policy max_depth \($p.max_depth) is not 1-32" else empty end),
    (if $p.edit_window_minutes != null and (($p.edit_window_minutes | type) != "number" or ($p.edit_window_minutes | floor) != $p.edit_window_minutes or $p.edit_window_minutes < 1 or $p.edit_window_minutes > 1440)
       then "schema \($s): policy edit_window_minutes \($p.edit_window_minutes) is not 1-1440" else empty end),
    (if $p.slow_mode_seconds != null and (($p.slow_mode_seconds | type) != "number" or ($p.slow_mode_seconds | floor) != $p.slow_mode_seconds or $p.slow_mode_seconds < 0 or $p.slow_mode_seconds > 86400)
       then "schema \($s): policy slow_mode_seconds \($p.slow_mode_seconds) is not 0-86400" else empty end)' "$k")
report comments "$probs" "comment settings in range"

# 8. menu targets: a kit page, a kit plugin page path or a path prefix of one,
#    a listed public GET route without {params} of a kit plugin (scripts/kit-public-routes.txt, /p/<plugin><path>),
#    a kit content type archive, the RSS/Atom feed (<archive>/feed.xml, /atom.xml) of a kit content type with
#    settings.feed true, or a path core serves itself; on a url starting with /
#    a #fragment is ignored (it points into the page), so /#x is the homepage
paths='[]' prefixes='[]'
for p in "${plugs[@]}"; do
  paths=$(jq -c --slurpfile m "plugins/$p/plugin.json" --arg p "$p" --argjson ok "$public_routes" '. + ($m[0].page_paths // [])
    + [$m[0].routes[]? | objects | select(.method == "GET" and .public == true and (.path | type == "string") and (.path | startswith("/")) and (.path | contains("{") | not))
       | select(($p + " " + .path) as $r | $ok | index($r)) | "/p/" + $p + .path]' <<<"$paths")
  prefixes=$(jq -c --slurpfile m "plugins/$p/plugin.json" '. + ($m[0].page_path_prefixes // [])' <<<"$prefixes")
done
probs=$(jq -r --argjson paths "$paths" --argjson prefixes "$prefixes" --arg core "$builtin_paths" "$fp_def"'
  known_paths($core) as $pages
  | .menus[]? | .name as $m | .items[]? | .url as $u0
  | ($u0 | if type == "string" then (if startswith("/") then sub("#.*$"; "") else . end) else tostring end) as $u
  | select(($pages | index($u)) == null and ($paths | index($u)) == null
           and (any($prefixes[]; . as $x | $u | startswith($x)) | not))
  | "menu \($m): \($u0) is no kit page, plugin page path, listed public plugin route or prefix, content type archive, feed or core path"' "$k")
report "menu targets" "$probs" "every menu url is a kit page, a plugin page path, a listed public plugin route, a content type archive, a feed or a core path"

# 8b. forms: a form a page names ([form slug="x"] in a block prop, or a contact_form block
#     form_slug) is one of the kit forms[], and a form success_redirect_url is a path step 8 accepts (a listed public plugin route too)
probs=$(jq -r --argjson paths "$paths" --argjson prefixes "$prefixes" --arg core "$builtin_paths" "$fp_def"'
  known_paths($core) as $pages
  | [.forms[]? | objects | .slug? | strings] as $fs
  | ((.pages[]? | objects | .slug as $s | .blocks[]? | objects
      | ( ((.props // {}) | .. | strings | scan("\\[form((?:\\s+[a-z][a-z0-9_-]*\\s*=\\s*(?:\"[^\"]*\"|\u0027[^\u0027]*\u0027))*)\\s*\\]") | .[0]
            | scan("\\sslug\\s*=\\s*(?:\"([^\"]*)\"|\u0027([^\u0027]*)\u0027)") | map(select(. != null)) | .[0]),
          (select(.type == "contact_form") | ((.props // {}) | .form_slug // .formSlug // "contact")) )
      | select(. as $f | ($fs | index($f)) == null)
      | "page \($s): names form \(.), which is not in the kit forms[]"),
     (.forms[]? | objects | .slug as $f | (.settings.success_redirect_url? // empty) | strings | select(. != "") | . as $u0
      | sub("[?#].*$"; "") as $u
      | select(($pages | index($u)) == null and ($paths | index($u)) == null
               and (any($prefixes[]; . as $x | $u | startswith($x)) | not))
      | "form \($f): success_redirect_url \($u0) is no kit page, plugin page path, listed public plugin route or prefix, content type archive, feed or core path"))' "$k")
report forms "$probs" "every form a page names is a kit form; every success redirect is a kit path"

# 9. grants: care permissions are the owner's own ticks, never in a grant list
probs=$(jq -r --arg care "$care" '
  ($care | split(" ")) as $c
  | .plugins[]? | select((.grant | type) == "array") | .name as $n
  | .grant[] | select(. as $g | ($c | index($g)) != null or ($g | startswith("ui.allow:")))
  | "plugin \($n): grant lists \(.), which only the owner can tick"' "$k")
notes=""
for p in "${plugs[@]}"; do
  for perm in $(jq -r '.permissions[]? | select(. != "")' "plugins/$p/plugin.json"); do
    if [[ " $care " == *" $perm "* || $perm == ui.allow:* ]]; then
      grep -qF "$perm" "$dir/README.md" 2>/dev/null || probs+="plugin $p declares $perm but $dir/README.md does not name it as the owner's own tick"$'\n'
      notes+="$p $perm "
    fi
  done
done
report grants "${probs%$'\n'}" "no care permission in a grant list; owner ticks: ${notes:-none}"
[ -z "$notes" ] || echo "                      note: the review screen's reason text for these comes from core, not from the plugin manifest"

# 9b. ranges: core's kit apply resolves each plugin and theme against the ONE version the registry
# serves and refuses one outside the kit's range (core backend/internal/kit/plan.go). Offline:
# the same test against scripts/kit-registry-fixture.json. sat below ports core's sdk.Satisfies
# (backend/pkg/sdk/semver.go); the registry has no prerelease versions, so those are stripped.
reg=${KIT_REGISTRY:-scripts/kit-registry-fixture.json}
known_file=${KIT_RANGE_KNOWN:-scripts/kit-range-known.txt}
if [ ! -r "$reg" ] || ! jq -e '(.packages | type) == "array"' "$reg" >/dev/null 2>&1; then
  bad ranges "registry fixture $reg is missing or not {issued_at, packages[]}: refresh it (see the header)"
else
  known=$( { grep -vE '^[[:space:]]*(#|$)' "$known_file" 2>/dev/null || true; } | jq -R . | jq -s -c .)
  repo=$(jq -n -c '[inputs | select(.name) | {(.name): .version}] | add // {}' plugins/*/plugin.json)
  out=$(jq -r --slurpfile reg "$reg" --argjson known "$known" --argjson repo "$repo" --arg kit "$name" '
    def parse: ltrimstr("v") | split("+")[0] | split("-")[0] | split(".") as $f
      | {v: ([$f[] | tonumber] + [0, 0] | .[:3]), parts: ($f | length)};
    def term:
      if startswith("^") then (.[1:] | parse) as $p
        | (if $p.v[0] == 0 and $p.parts >= 2
            then (if $p.v[1] == 0 and $p.parts == 3 then [0, 0, $p.v[2] + 1] else [0, $p.v[1] + 1, 0] end)
            else [$p.v[0] + 1, 0, 0] end) as $up
        | [{op: ">=", v: $p.v}, {op: "<", v: $up}]
      elif startswith("~") then (.[1:] | parse) as $p
        | [{op: ">=", v: $p.v}, {op: "<", v: (if $p.parts == 1 then [$p.v[0] + 1, 0, 0] else [$p.v[0], $p.v[1] + 1, 0] end)}]
      else capture("^(?<op>>=|<=|>|<|=)?(?<rest>.*)$") as $m | [{op: ($m.op // "="), v: ($m.rest | parse).v}] end;
    def comps: split(" ") | map(select(. != "") | term) | if length == 0 then error("empty") else add end;
    def holds($v): if .op == ">=" then $v >= .v elif .op == ">" then $v > .v elif .op == "<=" then $v <= .v elif .op == "<" then $v < .v else $v == .v end;
    def sat($ver; $r): ($ver | parse).v as $v | $r | comps | all(holds($v));
    def below($ver; $r): ($ver | parse).v as $v | $r | comps | any((.op == ">=" or .op == ">") and (holds($v) | not));
    . as $k
    | ([($k.plugins // [])[] | {kind: "plugin", name, range}] + [($k.themes // [])[] | {kind: "theme", name, range}])[]
    | . as $e
    | ([$reg[0].packages[] | select(.kind == $e.kind and .name == $e.name)] | first) as $r
    | "\($kit) \($e.kind) \($e.name)" as $id
    | if $r == null then "N \($e.kind) \($e.name): not in the registry fixture: unreleased, or refresh it"
      else (try sat($r.version; $e.range) catch null) as $in
      | if $in == null then "F \($e.kind) \($e.name): range \($e.range) is not a version range"
        elif $in then (if ($known | index($id)) != null then "F \($id) is in range now: remove it from scripts/kit-range-known.txt" else empty end)
        elif ($known | index($id)) != null then "N known: \($e.kind) \($e.name) \($r.version) outside \($e.range)"
        elif $e.kind == "plugin" and below($r.version; $e.range) and ($repo[$e.name] != null) and sat($repo[$e.name]; $e.range)
          then "N waits for \($e.name) \($repo[$e.name]) in the registry"
        else "F \($e.kind) \($e.name) \($r.version) (registry fixture \($reg[0].issued_at // "undated")) is outside the range \($e.range) the kit asks for" end
      end' "$k")
  probs=$(sed -n 's/^F //p' <<<"$out")
  report ranges "$probs" "every plugin and theme range accepts the registry version (fixture $(jq -r '.issued_at // "undated"' "$reg"))"
  sed -n 's/^N /                      note: /p' <<<"$out"
fi

# 10. neutrality: the generic public bans (the private list stays in the gate)
mail=$(printf '%s|' gmail googlemail yahoo hotmail outlook icloud 'proton(mail)?')
ban="/ho[m]e/[a-z]|/Users/[A-Za-z]|Goland[P]rojects|[.]pi/|@(${mail%|})[.]"
mapfile -t files < <(git ls-files --cached --others --exclude-standard -- "$dir")
hits=""
if [ ${#files[@]} -gt 0 ]; then
  hits=$({ grep -HnIiE "$ban" "${files[@]}" || true; } | cut -d: -f1,2 | sed 's/^/ban match at /')
fi
report neutrality "$hits" "no private path or address in $dir"

# 11. pack: signed with a throwaway key no site trusts (core always signs a pack)
if "$BIN" keys generate --dir "$tmp" --name throwaway >/dev/null 2>"$tmp/pack" \
  && "$BIN" kit pack "$dir" --key "$tmp/throwaway.key" --out "$tmp/$name-$version.kit.hmp" --expect-name "$name" >/dev/null 2>>"$tmp/pack" \
  && "$BIN" kit check "$tmp/$name-$version.kit.hmp" --expect-name "$name" >/dev/null 2>>"$tmp/pack"; then
  ok pack "$name-$version.kit.hmp (throwaway key, not trusted by any site) packs and re-checks"
else
  bad pack "$(cat "$tmp/pack")"
fi

((fails == 0)) || die "kit $name $version: $fails problem(s)"
echo "kit $name $version: all checks passed"
