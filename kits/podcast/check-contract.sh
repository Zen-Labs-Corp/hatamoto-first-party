#!/usr/bin/env bash
# check-contract.sh: acceptance of kits/podcast/kit.json and README.md (episode editor, page copy, existing sites).
# Usage: bash kits/podcast/check-contract.sh      Env: KIT_DIR (absolute; default kits/podcast)
set -euo pipefail
export LC_ALL=C.UTF-8
cd "$(git rev-parse --show-toplevel)"

d=${KIT_DIR:-kits/podcast}
kj=$d/kit.json
fails=0
ok() { printf 'ok    %-4s %s\n' "$1" "$2"; }
bad() { printf 'FAIL  %-4s %s\n' "$1" "${2//$'\n'/$'\n'            }"; fails=$((fails + 1)); }
check() { # id, message, jq filter
  if jq -e "$3" "$kj" >/dev/null; then ok "$1" "$2"; else bad "$1" "$2"; fi
}
ep='.schemas[] | select(.slug == "episode")'
pg='.pages[] | select(.slug == "%s") | .blocks[]'

check P1 "episode has show notes (content string, first) and the post editor" \
  "$ep | (.schema.properties.content.type == \"string\") and (.schema[\"x-hm-order\"][0] == \"content\") and (.settings.editor == \"post\")"
check P2 "access comes from core's card: no own access property, content.access required, members in the kit" \
  "($ep | .schema.properties | has(\"access\") | not) and (.requires | index(\"content.access\")) and ([.plugins[].name] | index(\"members\"))"
check P3 "guests is a reference field to guest, several, and the help names the ID" \
  "$ep | .schema.properties.guests | (.type == \"array\") and (.items.type == \"string\") and (.[\"x-entity-schema\"] == \"guest\") and (.[\"x-multiple\"] == true) and (.description | test(\"guest's ID\"))"
check P4 "no square-bracket placeholder in any page block" \
  "[.pages[].blocks[].props | .. | strings | select(test(\"\\\\[[^\\\\]]+\\\\]\"))] | length == 0"
check P5 "Home sign-up asks for new episodes" \
  "[$(printf "$pg" home) | select(.type == \"members_signup\") | .props.heading] == [\"Get new episodes by email\"]"
check P6 "Listen shows the members podcast feed" \
  "[$(printf "$pg" listen) | select(.type == \"listen_links\") | .props.feed_url] == [\"/p/members/podcast.xml\"]"

p=
grep -qF 'without menu links' "$d/README.md" || p="$p"$'\n'"README must say new pages come without menu links"
grep -qF 'Settings > Menus' "$d/README.md" || p="$p"$'\n'"README must name Settings > Menus"
grep -qF 'Settings > General' "$d/README.md" || p="$p"$'\n'"README must name Settings > General"
grep -qF 'Post editor' "$d/README.md" || p="$p"$'\n'"README must tell a 0.1.0 site to set the Post editor"
grep -qF 'More actions > Details' "$d/README.md" || p="$p"$'\n'"README must say the episode fields are under More actions > Details"
grep -qF 'needs audio set there before publishing' "$d/README.md" || p="$p"$'\n'"README must say an episode needs audio before publishing"
grep -qF 'under More actions > Details' "$d/CHANGELOG.md" || p="$p"$'\n'"CHANGELOG must say the episode fields are under More actions > Details"
grep -qF 'needs audio set there before publishing' "$d/CHANGELOG.md" || p="$p"$'\n'"CHANGELOG must say an episode needs audio before publishing"
[ -z "$p" ] && ok P7 "README: existing sites and the 0.1.0 upgrade" || bad P7 "${p#$'\n'}"

v=$(jq -r .version "$kj")
if [ "$(grep -m1 '^## ' "$d/CHANGELOG.md")" = "## $v" ]; then ok P8 "CHANGELOG starts with $v"; else bad P8 "CHANGELOG must start with ## $v"; fi

files=("$d"/*.*)
if LC_ALL=C grep -nP '\xe2\x80[\x93\x94]' "${files[@]}" >/dev/null; then bad dash "en or em dash found"; else ok dash "no en or em dash"; fi
priv="\.p""i/|Goland""Projects|/ho""me/"
if grep -nE "$priv" "${files[@]}" >/dev/null; then bad priv "private path found"; else ok priv "no private path"; fi

exit $((fails > 0))
