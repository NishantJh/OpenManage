#!/usr/bin/env bash
# UI control gate (ratchet). Counts raw controls in web/src outside the shared kit
# (web/src/components/ui/) and compares them with scripts/ui-control-baseline.txt.
# A count above its baseline fails: new code must use the kit (docs/ui.md rule 0).
# Font sizes outside the type scale count too (all of web/src).
# A count below its baseline also fails until the baseline is lowered, so a cleanup cannot
# silently creep back. Usage: scripts/ui-control-gate.sh [--update]
set -euo pipefail
cd "$(dirname "$0")/.."
baseline=scripts/ui-control-baseline.txt
src=web/src

count() { # $1 = extended regex
  grep -rhoE --include='*.tsx' --include='*.ts' --exclude-dir=ui "$1" "$src" | wc -l | tr -d ' '
}

# Font sizes come from the --fs-* tokens in theme.css, so a literal size in CSS or JSX counts.
# SVG drawings (fontSize="9") are in drawing units and are not counted.
count_font() {
  { grep -rhE --include='*.css' 'font(-size)?:[^;]*[0-9](px|rem|em|pt)' "$src" | grep -vE '^ *--' || true
    grep -rhE --include='*.tsx' 'fontSize: *["'"'"']?[0-9]' "$src" || true; } | wc -l | tr -d ' '
}

declare -A now=(
  [raw_select]="$(count '<select\b')"
  [raw_checkbox]="$(count 'type="checkbox"')"
  [raw_button]="$(count '<button\b')"
  [raw_table]="$(count '<table\b')"
  [raw_input]="$(count '<input\b')"
  [raw_textarea]="$(count '<textarea\b')"
  [details_menu]="$(count '<details[^>]*menu')"
  [window_confirm]="$(count 'window\.confirm\(')"
  [inline_style]="$(count 'style=\{\{')"
  [raw_font_size]="$(count_font)"
)
keys=(raw_select raw_checkbox raw_button raw_table raw_input raw_textarea details_menu window_confirm inline_style raw_font_size)

if [ "${1:-}" = "--update" ]; then
  { echo "# Raw UI controls outside web/src/components/ui. Lower only; see scripts/ui-control-gate.sh."
    for k in "${keys[@]}"; do echo "$k ${now[$k]}"; done; } > "$baseline"
  echo "Baseline written to $baseline"; exit 0
fi

test -f "$baseline" || { echo "Missing $baseline. Run scripts/ui-control-gate.sh --update"; exit 1; }
fail=0
for k in "${keys[@]}"; do
  base="$(awk -v k="$k" '$1==k{print $2}' "$baseline")"
  base="${base:-0}"; n="${now[$k]}"
  if [ "$n" -gt "$base" ]; then
    echo "FAIL $k: $n (baseline $base). Use the kit component from web/src/components/ui instead (docs/ui.md rule 0)."
    fail=1
  elif [ "$n" -lt "$base" ]; then
    echo "FAIL $k: $n is below baseline $base. Good cleanup: run scripts/ui-control-gate.sh --update and commit the baseline."
    fail=1
  else
    echo "ok   $k: $n"
  fi
done
exit "$fail"
