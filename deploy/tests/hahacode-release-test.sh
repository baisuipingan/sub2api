#!/usr/bin/env bash
set -Eeuo pipefail

root="$(cd "$(dirname "$0")/../.." && pwd)"
temp="$(mktemp -d)"
trap 'rm -rf -- "$temp"' EXIT
# macOS /bin/bash 3.2 does not exit under set -e when a [[ ]] test fails, so
# every assertion must fail explicitly.
fail() { printf 'FAIL: %s\n' "$*" >&2; exit 1; }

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
  # Called from an || list, where set -e is off in every bash version.
  [[ -s "$pending" ]] || return 1
  grep -q 'HAHACODE_IMAGE=' "$env_file" || return 1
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
[[ -s "$temp/success/current.json" && -s "$temp/success/previous.json" && ! -e "$temp/success/pending.json" ]] || fail 'success: release records not rotated'
grep -q '"version": "0.2.25-haha.1"' "$temp/success/current.json" || fail 'success: current version'
grep -q '"database_rollback": "backup-required"' "$temp/success/current.json" || fail 'success: current policy'
grep -q '"version": "0.2.25"' "$temp/success/previous.json" || fail 'success: previous version'
find "$temp/success/backups" -type f -name '*.dump.gz' | grep -q . || fail 'success: no database backup'

for scenario in dump_failure verification_failure changed_schema_failure same_schema_failure; do
  if run_case "$scenario"; then
    echo "$scenario incorrectly succeeded" >&2
    exit 1
  fi
done
[[ ! -e "$temp/dump_failure/switches" && ! -e "$temp/verification_failure/switches" ]] || fail 'image switched after a failed backup'
[[ -f "$temp/changed_schema_failure/pending.json" ]] || fail 'changed_schema_failure: pending.json missing'
[[ "$(wc -l < "$temp/changed_schema_failure/switches" | tr -d ' ')" == 1 ]] || fail 'changed_schema_failure: expected 1 switch'
[[ ! -e "$temp/same_schema_failure/pending.json" ]] || fail 'same_schema_failure: pending.json left behind'
[[ "$(wc -l < "$temp/same_schema_failure/switches" | tr -d ' ')" == 2 ]] || fail 'same_schema_failure: expected 2 switches'

rotation="$temp/rotation"
mkdir -p "$rotation/backups" "$rotation/env" "$rotation/records"
RELEASE_ROOT="$root" RELEASE_TEST_STATE="$rotation" bash <<'BASH'
set -Eeuo pipefail
source "$RELEASE_ROOT/deploy/hahacode-release.sh"
state="$RELEASE_TEST_STATE"
keep_backups=1
backup_grace_days=14
fixture() { : > "$state/$1"; touch -t "${2:-202001010000}" "$state/$1"; }
fixture backups/hahacode-20200101T000000Z-1.dump.gz
fixture env/hahacode-20200101T000000Z-1.env
fixture backups/hahacode-20200102T000000Z-2.dump.gz 202001020000
fixture env/hahacode-20200102T000000Z-2.env
fixture env/hahacode-20200103T000000Z-3.env
fixture env/hahacode-20200104T000000Z-5.env
fixture env/hahacode-manual.env
ln -s hahacode-manual.env "$state/env/hahacode-20200105T000000Z-6.env"
: > "$state/env/hahacode-20200106T000000Z-7.env"
write_record "$state/current.json" test/hahacode@sha256:aa 0.2.25 1 image-only '' "$state/env/hahacode-20200104T000000Z-5.env" 0.2.25 c c
rotate_release_backups
BASH
# Rotated dump takes its env with it; the newest dump and its env stay.
[[ ! -e "$rotation/backups/hahacode-20200101T000000Z-1.dump.gz" && ! -e "$rotation/env/hahacode-20200101T000000Z-1.env" ]] || fail 'rotation: old dump or its env kept'
[[ -e "$rotation/backups/hahacode-20200102T000000Z-2.dump.gz" && -e "$rotation/env/hahacode-20200102T000000Z-2.env" ]] || fail 'rotation: newest dump or its env removed'
# Old orphan env is removed.
[[ ! -e "$rotation/env/hahacode-20200103T000000Z-3.env" ]] || fail 'rotation: old orphan env kept'
# Protected, unrecognised, symlinked and recent orphans are kept.
[[ -e "$rotation/env/hahacode-20200104T000000Z-5.env" ]] || fail 'rotation: protected env removed'
[[ -e "$rotation/env/hahacode-manual.env" ]] || fail 'rotation: unrecognised env removed'
[[ -L "$rotation/env/hahacode-20200105T000000Z-6.env" ]] || fail 'rotation: symlinked env removed'
[[ -e "$rotation/env/hahacode-20200106T000000Z-7.env" ]] || fail 'rotation: recent orphan env removed'

echo 'HaHaCode release checks passed'
