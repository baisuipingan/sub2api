#!/usr/bin/env bash
set -Eeuo pipefail
umask 077

die() { printf '[hahacode-release] %s\n' "$*" >&2; exit 1; }
log() { printf '[hahacode-release] %s\n' "$*" >&2; }

configure() {
  : "${HAHACODE_DEPLOY_DIR:?set the verified HaHaCode deployment directory}"
  : "${HAHACODE_SERVICE:?set the HaHaCode Compose application service}"
  : "${HAHACODE_DB_CONTAINER:?set the HaHaCode PostgreSQL container}"
  : "${HAHACODE_HEALTH_URL:?set the HaHaCode health URL}"
  : "${HAHACODE_IMAGE_REPOSITORY:?set the HaHaCode image repository}"
  base="${HAHACODE_BASE_COMPOSE:-$HAHACODE_DEPLOY_DIR/docker-compose.yml}"
  overlay="${HAHACODE_RELEASE_COMPOSE:-$HAHACODE_DEPLOY_DIR/docker-compose.hahacode.yml}"
  env_file="${HAHACODE_ENV_FILE:-$HAHACODE_DEPLOY_DIR/.env}"
  state="${HAHACODE_RELEASE_DIR:-$HAHACODE_DEPLOY_DIR/hahacode-releases}"
  current="$state/current.json"
  previous="$state/previous.json"
  pending="$state/pending.json"
  service="$HAHACODE_SERVICE"
  database="$HAHACODE_DB_CONTAINER"
  health_url="$HAHACODE_HEALTH_URL"
  repo="$HAHACODE_IMAGE_REPOSITORY"
  health_timeout="${HAHACODE_HEALTH_TIMEOUT:-120}"
  min_free_kb="${HAHACODE_MIN_FREE_KIB:-5242880}"
  keep_backups="${HAHACODE_KEEP_RELEASE_BACKUPS:-7}"
  backup_grace_days="${HAHACODE_RELEASE_BACKUP_GRACE_DAYS:-14}"
  [[ "$health_timeout" =~ ^[1-9][0-9]*$ && "$min_free_kb" =~ ^[1-9][0-9]*$ ]] || die 'invalid health timeout or minimum free space'
  [[ "$keep_backups" =~ ^[1-9][0-9]*$ && "$backup_grace_days" =~ ^[1-9][0-9]*$ ]] || die 'invalid release backup retention'
  [[ "$repo" =~ ^[a-z0-9][a-z0-9._:-]*/[a-z0-9][a-z0-9._/-]*$ ]] || die 'invalid HaHaCode image repository'
  [[ -d "$HAHACODE_DEPLOY_DIR" && -f "$base" && -f "$overlay" && -f "$env_file" ]] || die 'existing deployment directory, Compose files and env file are required'
}

compose() {
  docker compose --project-directory "$HAHACODE_DEPLOY_DIR" --env-file "$env_file" -f "$base" -f "$overlay" "$@"
}

container_id() {
  HAHACODE_IMAGE="$1" compose ps -q "$service"
}

inspect_image_label() {
  docker image inspect --format "{{index .Config.Labels \"$2\"}}" "$1"
}

inspect_image() {
  docker inspect --format '{{.Image}}' "$1"
}

get_record() {
  python3 - "$1" "$2" <<'PY'
import json, sys
with open(sys.argv[1], encoding="utf-8") as source:
    print(json.load(source)[sys.argv[2]])
PY
}

write_record() {
  python3 - "$@" <<'PY'
import json, os, sys
from datetime import datetime, timezone
keys = ["image", "version", "schema_epoch", "database_rollback", "backup",
        "env_backup", "upstream_version", "upstream_commit", "source_commit"]
if len(keys) != len(sys.argv[2:]):
    raise SystemExit("invalid release record")
record = dict(zip(keys, sys.argv[2:]))
record["schema_epoch"] = int(record["schema_epoch"])
record["recorded_at"] = datetime.now(timezone.utc).isoformat()
tmp = sys.argv[1] + ".tmp"
with open(tmp, "w", encoding="utf-8") as target:
    json.dump(record, target, indent=2, sort_keys=True)
    target.write("\n")
    target.flush()
    os.fsync(target.fileno())
os.replace(tmp, sys.argv[1])
PY
}

prepare() {
  for cmd in docker curl python3 gzip flock; do
    command -v "$cmd" >/dev/null || die "required tool $cmd is unavailable"
  done
  mkdir -p "$state/backups" "$state/env" "$state/records"
  exec 9>"$state/release.lock"
  flock -n 9 || die 'another HaHaCode release is in progress'
  [[ ! -f "$pending" ]] || die "review interrupted release $pending and reconcile the running image, database and records first"

  local free_kb database_bytes docker_root docker_free_kb
  free_kb="$(df -Pk "$state" | awk 'NR == 2 {print $4}')"
  [[ "$free_kb" =~ ^[0-9]+$ ]] || die 'could not read free disk space'
  database_bytes="$(docker exec "$database" sh -ec 'psql -X -A -t -U "$POSTGRES_USER" -d "${POSTGRES_DB:-$POSTGRES_USER}" -c "SELECT pg_database_size(current_database())"')"
  [[ "$database_bytes" =~ ^[0-9]+$ ]] || die 'could not read database size'
  (( free_kb > min_free_kb + database_bytes / 1024 )) || die 'insufficient disk space for backup and image'
  docker_root="$(docker info --format '{{.DockerRootDir}}')"
  docker_free_kb="$(df -Pk "$docker_root" | awk 'NR == 2 {print $4}')"
  [[ "$docker_free_kb" =~ ^[0-9]+$ ]] || die 'could not read Docker storage free space'
  (( docker_free_kb > min_free_kb )) || die 'insufficient disk space for the Docker image'
}

wait_for_health() {
  local image="$1" expected_version="$2" expected_id="$3" id actual
  local deadline=$((SECONDS + health_timeout))
  while (( SECONDS < deadline )); do
    id="$(container_id "$image" 2>/dev/null || true)"
    if [[ "$id" != "" && "$id" != *$'\n'* && "$(inspect_image "$id" 2>/dev/null || true)" == "$expected_id" ]]; then
      if [[ "$(docker inspect --format '{{if .State.Health}}{{.State.Health.Status}}{{else}}{{.State.Status}}{{end}}' "$id" 2>/dev/null)" =~ ^(healthy|running)$ ]]; then
        actual="$(docker exec "$id" /app/sub2api --version 2>&1 || true)"
        if [[ "$actual" == *"Sub2API $expected_version (commit:"* ]] && curl -fsS --max-time 5 "$health_url" >/dev/null; then return 0; fi
      fi
    fi
    sleep 2
  done
  log "health check timed out for $expected_version"
  return 1
}

snapshot_current() {
  local id actual_id image version epoch policy recorded_id
  id="$(container_id "$repo:inspection")"
  [[ -n "$id" && "$id" != *$'\n'* ]] || die 'expected exactly one existing Compose application container'
  [[ "$(docker inspect --format '{{if .State.Health}}{{.State.Health.Status}}{{else}}{{.State.Status}}{{end}}' "$id")" =~ ^(healthy|running)$ ]] || die 'current HaHaCode container is unhealthy'
  curl -fsS --max-time 5 "$health_url" >/dev/null || die 'current HaHaCode health endpoint is unavailable'
  actual_id="$(inspect_image "$id")"
  if [[ -f "$current" ]]; then
    image="$(get_record "$current" image)"
    recorded_id="$(docker image inspect --format '{{.Id}}' "$image")"
    [[ "$recorded_id" == "$actual_id" ]] || die 'running container differs from current release record'
    return
  fi
  image="$(docker image inspect --format '{{if .RepoDigests}}{{index .RepoDigests 0}}{{end}}' "$actual_id")"
  [[ "$image" =~ @sha256:[0-9a-f]{64}$ ]] || die 'current application image has no immutable repository digest'
  version="$(docker exec "$id" /app/sub2api --version 2>&1 | grep -oE '([0-9]+\.){2}[0-9]+(-haha\.[0-9]+)?' | head -n 1)"
  [[ -n "$version" ]] || die 'current application version is unreadable'
  epoch="$(inspect_image_label "$actual_id" io.hahacode.database.schema-epoch)"
  policy="$(inspect_image_label "$actual_id" io.hahacode.database.rollback)"
  [[ "$epoch" =~ ^[1-9][0-9]*$ ]] || epoch=1
  [[ "$policy" == image-only || "$policy" == backup-required ]] || policy=backup-required
  local upstream upstream_commit source_commit
  upstream="$(inspect_image_label "$actual_id" io.hahacode.upstream.version)"
  upstream_commit="$(inspect_image_label "$actual_id" io.hahacode.upstream.commit)"
  source_commit="$(inspect_image_label "$actual_id" org.opencontainers.image.revision)"
  write_record "$current" "$image" "$version" "$epoch" "$policy" '' '' "${upstream:-$version}" "$upstream_commit" "$source_commit"
}

backup_database() {
  local destination="$1" temporary="$1.incomplete"
  log "backing up PostgreSQL to $destination"
  if ! docker exec "$database" sh -ec 'exec pg_dump -U "$POSTGRES_USER" -d "${POSTGRES_DB:-$POSTGRES_USER}" -Fc' | gzip -c > "$temporary"; then
    rm -f -- "$temporary"
    die 'PostgreSQL backup failed'
  fi
  # pg_restore --list reads only the TOC. Drain the rest after a successful
  # listing so gzip can verify its trailer under pipefail.
  if ! gzip -t "$temporary" || ! gzip -dc "$temporary" | docker exec -i "$database" sh -ec 'pg_restore --list; cat >/dev/null' >/dev/null; then
    rm -f -- "$temporary"
    die 'PostgreSQL archive verification failed'
  fi
  mv -- "$temporary" "$destination"
}

rotate_release_backups() {
  python3 - "$state" "${keep_backups:-7}" "${backup_grace_days:-14}" <<'PY'
import json
import re
import sys
import time
from pathlib import Path

root = Path(sys.argv[1]).resolve()
keep = int(sys.argv[2])
cutoff = time.time() - int(sys.argv[3]) * 86400
protected = set()
for name in ("current.json", "previous.json", "pending.json"):
    record = root / name
    if record.exists():
        data = json.loads(record.read_text())
        for key in ("backup", "env_backup"):
            if data.get(key):
                protected.add(Path(data[key]).resolve())

backups = sorted(
    (path for path in (root / "backups").glob("hahacode-*.dump.gz")
     if path.is_file() and not path.is_symlink()
     and re.fullmatch(r"hahacode-\d{8}T\d{6}Z-\d+\.dump\.gz", path.name)),
    key=lambda path: (path.stat().st_mtime, path.name),
    reverse=True,
)
for backup in backups[keep:]:
    env = root / "env" / backup.name.replace(".dump.gz", ".env")
    if backup in protected or env in protected or backup.stat().st_mtime >= cutoff:
        continue
    backup.unlink()
    if env.is_file() and not env.is_symlink():
        env.unlink()
    print(f"[hahacode-release] rotated backup {backup.name}", file=sys.stderr)

# Env copies are normally removed together with their dump above. Copies whose
# dump is already gone would otherwise stay forever, and each holds full
# secrets, so apply the same grace period and record protection to them.
dumps = {path.name[:-len(".dump.gz")] for path in (root / "backups").glob("hahacode-*.dump.gz")}
for env in sorted((root / "env").glob("hahacode-*.env")):
    if (env.is_symlink() or not env.is_file()
            or not re.fullmatch(r"hahacode-\d{8}T\d{6}Z-\d+\.env", env.name)):
        continue
    if (env.name[:-len(".env")] in dumps or env.resolve() in protected
            or env.stat().st_mtime >= cutoff):
        continue
    env.unlink()
    print(f"[hahacode-release] rotated orphan env backup {env.name}", file=sys.stderr)
PY
}

select_image() {
  local image="$1" tmp
  tmp="$(mktemp "$env_file.release.XXXXXXXX")" || return 1
  if ! TARGET_IMAGE="$image" awk '
    /^[[:space:]]*(export[[:space:]]+)?HAHACODE_IMAGE=/ {
      if (!seen++) print "HAHACODE_IMAGE=" ENVIRON["TARGET_IMAGE"]
      next
    }
    {print}
    END {if (!seen) print "HAHACODE_IMAGE=" ENVIRON["TARGET_IMAGE"]}
  ' "$env_file" > "$tmp" || ! mv -- "$tmp" "$env_file"; then
    rm -f -- "$tmp"
    return 1
  fi
  HAHACODE_IMAGE="$image" compose up -d --no-deps --no-build --pull never --force-recreate "$service"
}

change_image() {
  local image="$1" version="$2" epoch="$3" policy="$4"
  local upstream_version="$5" upstream_commit="$6" source_commit="$7"
  local stamp file env_copy image_id old_epoch old_image old_version old_id
  image_id="$(docker image inspect --format '{{.Id}}' "$image")"
  old_image="$(get_record "$current" image)"
  [[ "$old_image" != "$image" ]] || die "$image is already current"
  old_epoch="$(get_record "$current" schema_epoch)"
  (( epoch >= old_epoch )) || die "schema epoch would move backwards ($old_epoch -> $epoch)"
  old_version="$(get_record "$current" version)"
  old_id="$(docker image inspect --format '{{.Id}}' "$old_image")"
  HAHACODE_IMAGE="$image" compose config --quiet
  [[ "$(HAHACODE_IMAGE="$image" compose config --format json | python3 -c 'import json, sys; print(json.load(sys.stdin)["services"][sys.argv[1]]["image"])' "$service")" == "$image" ]] || die 'Compose overlay must reference HAHACODE_IMAGE for the selected application'

  stamp="$(date -u +%Y%m%dT%H%M%SZ)-$$"
  file="$state/backups/hahacode-$stamp.dump.gz"
  env_copy="$state/env/hahacode-$stamp.env"
  backup_database "$file"
  cp -- "$env_file" "$env_copy"
  chmod 600 "$env_copy"
  write_record "$pending" "$image" "$version" "$epoch" "$policy" "$file" "$env_copy" "$upstream_version" "$upstream_commit" "$source_commit"
  if ! select_image "$image" || ! wait_for_health "$image" "$version" "$image_id"; then
    if [[ "$policy" == image-only && "$epoch" == "$old_epoch" ]]; then
      if select_image "$old_image" && wait_for_health "$old_image" "$old_version" "$old_id"; then
        rm -f -- "$pending"
        die "release failed, previous image is healthy again. Backups retained under $state"
      fi
    fi
    die "release failed, database backup and recovery metadata are available at $pending"
  fi

  cp -- "$current" "$previous"
  cp -- "$pending" "$state/records/$version-$stamp.json"
  mv -- "$pending" "$current"
  log "running HaHaCode $version. Backup: $file"
  rotate_release_backups || log 'release is healthy; automatic backup rotation failed'
}

deploy_image() {
  local image="$1" version epoch policy upstream upstream_commit source_commit
  [[ "$image" == "$repo"@sha256:* && "$image" =~ @sha256:[0-9a-f]{64}$ ]] || die "use an immutable image reference from $repo"
  prepare
  snapshot_current
  docker pull "$image" >/dev/null
  version="$(inspect_image_label "$image" org.opencontainers.image.version)"
  epoch="$(inspect_image_label "$image" io.hahacode.database.schema-epoch)"
  policy="$(inspect_image_label "$image" io.hahacode.database.rollback)"
  upstream="$(inspect_image_label "$image" io.hahacode.upstream.version)"
  upstream_commit="$(inspect_image_label "$image" io.hahacode.upstream.commit)"
  source_commit="$(inspect_image_label "$image" org.opencontainers.image.revision)"
  [[ "$(inspect_image_label "$image" io.hahacode.build.type)" == fork ]] || die 'image lacks the HaHaCode fork marker'
  [[ "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+-haha\.[1-9][0-9]*$ && "$version" == "$upstream"-haha.* && "$epoch" =~ ^[1-9][0-9]*$ ]] || die 'invalid release version or schema epoch'
  [[ "$upstream_commit" =~ ^[0-9a-f]{40}$ && "$source_commit" =~ ^[0-9a-f]{40}$ ]] || die 'invalid release commit metadata'
  [[ "$policy" == image-only || "$policy" == backup-required ]] || die 'invalid database rollback policy'
  change_image "$image" "$version" "$epoch" "$policy" "$upstream" "$upstream_commit" "$source_commit"
}

rollback_image() {
  prepare
  snapshot_current
  [[ -f "$previous" ]] || die 'previous release record is missing'
  [[ "$(get_record "$current" database_rollback)" == image-only ]] || die 'current release requires reviewed DB recovery'
  [[ "$(get_record "$current" schema_epoch)" == "$(get_record "$previous" schema_epoch)" ]] || die 'database schema epochs differ'
  local image
  image="$(get_record "$previous" image)"
  docker pull "$image" >/dev/null
  change_image "$image" "$(get_record "$previous" version)" "$(get_record "$previous" schema_epoch)" \
    "$(get_record "$previous" database_rollback)" "$(get_record "$previous" upstream_version)" \
    "$(get_record "$previous" upstream_commit)" "$(get_record "$previous" source_commit)"
}

main() {
  configure
  case "${1:-}" in
    status)
      [[ $# == 1 ]] || die 'usage: hahacode-release.sh status'
      HAHACODE_IMAGE="$repo:inspection" compose ps
      if [[ -f "$current" ]]; then cat -- "$current"; fi
      if [[ -f "$pending" ]]; then log 'interrupted release'; cat -- "$pending"; fi
      ;;
    deploy)
      [[ $# == 2 ]] || die 'usage: hahacode-release.sh deploy <image@sha256:digest>'
      deploy_image "$2"
      ;;
    rollback)
      [[ $# == 1 ]] || die 'usage: hahacode-release.sh rollback'
      rollback_image
      ;;
    *) die 'usage: hahacode-release.sh {status|deploy <image@sha256:digest>|rollback}' ;;
  esac
}

if [[ "${BASH_SOURCE[0]}" == "$0" ]]; then main "$@"; fi
