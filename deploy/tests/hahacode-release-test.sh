#!/usr/bin/env bash
set -Eeuo pipefail

root="$(cd "$(dirname "$0")/../.." && pwd)"
temp="$(mktemp -d)"
trap 'rm -rf -- "$temp"' EXIT

run_case() {
  local scenario="$1"
  mkdir -p "$temp/$scenario"
  CASE="$scenario" RELEASE_ROOT="$root" RELEASE_TEST_STATE="$temp/$scenario" bash <<'BASH'
set -Eeuo pipefail
source "$RELEASE_ROOT/deploy/hahacode-release.sh"
state="$RELEASE_TEST_STATE"
current="$state/current.json"
previous="$state/previous.json"
pending="$state/pending.json"
env_file="$state/.env"
service="sub2api"
database="test-postgres"
old_image="test/hahacode@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
new_image="test/hahacode@sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
mkdir -p "$state/backups" "$state/env" "$state/records"
printf 'HAHACODE_IMAGE=%s\n' "$old_image" > "$env_file"
write_record "$current" "$old_image" 0.2.25 1 image-only '' '' 0.2.25 old_commit old_commit

docker() {
  case "$*" in
    'image inspect '*) printf '%s\n' "$*" ;;
    'exec test-postgres sh -ec exec pg_dump '*)
      [[ "$CASE" != dump_failure ]] || return 2
      printf 'verified dump fixture'
      ;;
    'exec -i test-postgres sh -ec pg_restore --list; cat >/dev/null')
      cat >/dev/null
      [[ "$CASE" != verification_failure ]]
      ;;
    *) return 1 ;;
  esac
}
compose() {
  [[ "$*" == 'config --quiet' ]] && return 0
  printf '{"services":{"sub2api":{"image":"%s"}}}\n' "$HAHACODE_IMAGE"
}
select_image() {
  [[ -s "$pending" ]]
  grep -q 'HAHACODE_IMAGE=' "$env_file"
  printf '%s\n' "$1" >> "$state/switches"
}
wait_for_health() {
  [[ "$CASE" == success || "$1" == "$old_image" ]]
}
if [[ "$CASE" == same_schema_failure ]]; then
  change_image "$new_image" 0.2.25-haha.1 1 image-only 0.2.25 commit source
else
  change_image "$new_image" 0.2.25-haha.1 2 backup-required 0.2.25 commit source
fi
BASH
}

run_case success
[[ -s "$temp/success/current.json" && -s "$temp/success/previous.json" && ! -e "$temp/success/pending.json" ]]
grep -q '"version": "0.2.25-haha.1"' "$temp/success/current.json"
grep -q '"database_rollback": "backup-required"' "$temp/success/current.json"
grep -q '"version": "0.2.25"' "$temp/success/previous.json"
find "$temp/success/backups" -type f -name '*.dump.gz' | grep -q .

for scenario in dump_failure verification_failure changed_schema_failure same_schema_failure; do
  if run_case "$scenario"; then
    echo "$scenario incorrectly succeeded" >&2
    exit 1
  fi
done
[[ ! -e "$temp/dump_failure/switches" && ! -e "$temp/verification_failure/switches" ]]
[[ -f "$temp/changed_schema_failure/pending.json" ]]
[[ "$(wc -l < "$temp/changed_schema_failure/switches" | tr -d ' ')" == 1 ]]
[[ ! -e "$temp/same_schema_failure/pending.json" ]]
[[ "$(wc -l < "$temp/same_schema_failure/switches" | tr -d ' ')" == 2 ]]

echo 'HaHaCode release checks passed'
