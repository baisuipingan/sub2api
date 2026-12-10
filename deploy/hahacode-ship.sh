#!/usr/bin/env bash
# One-command HaHaCode release from the developer machine:
# push main, build the linux/amd64 image locally, publish it to GHCR, wait for
# CI on the same commit, then deploy the immutable digest on the server.
#
# Every check fails explicitly: macOS /bin/bash 3.2 does not stop under set -e
# when a [[ ]] test fails.
set -Eeuo pipefail
umask 077

die() { printf '\n[ship] FAILED: %s\n' "$*" >&2; exit 1; }
step() { printf '\n[ship] == %s\n' "$*" >&2; }
log() { printf '[ship] %s\n' "$*" >&2; }

usage() {
  cat >&2 <<'EOF'
Usage: deploy/hahacode-ship.sh [--sequence N] [--migrations-reviewed]

  --sequence N            build <upstream>-haha.N instead of the next unused number
  --migrations-reviewed   migrations changed but schema_epoch did not, and you have
                          confirmed the previous image still works on the new schema

Environment (defaults in brackets):
  HAHACODE_SSH               ssh host alias [hahacode]
  HAHACODE_REMOTE_DIR        deployment directory on the server [/opt/sub2api/deploy]
  HAHACODE_IMAGE_REPOSITORY  [ghcr.io/baisuipingan/hahacode-sub2api]
  HAHACODE_GITHUB_REPO       [baisuipingan/hahacode-sub2api]
  HAHACODE_GOPROXY, HAHACODE_GOSUMDB, HAHACODE_NPM_REGISTRY  optional build mirrors
EOF
  exit 2
}

sequence=''
migrations_reviewed=false
while [[ $# -gt 0 ]]; do
  case "$1" in
    --sequence) [[ $# -ge 2 ]] || usage; sequence="$2"; shift 2 ;;
    --migrations-reviewed) migrations_reviewed=true; shift ;;
    *) usage ;;
  esac
done
[[ -z "$sequence" || "$sequence" =~ ^[1-9][0-9]*$ ]] || usage

ssh_target="${HAHACODE_SSH:-hahacode}"
remote_dir="${HAHACODE_REMOTE_DIR:-/opt/sub2api/deploy}"
repo="${HAHACODE_IMAGE_REPOSITORY:-ghcr.io/baisuipingan/hahacode-sub2api}"
gh_repo="${HAHACODE_GITHUB_REPO:-baisuipingan/hahacode-sub2api}"
upstream_repo="${HAHACODE_UPSTREAM_REPO:-https://github.com/Wei-Shaw/sub2api.git}"
platform=linux/amd64
required_workflows=('CI' 'Security Scan')

cd "$(dirname "$0")/.."
for cmd in git gh docker ssh scp python3 shasum; do
  command -v "$cmd" >/dev/null || die "required tool $cmd is unavailable"
done

remote() { ssh -o BatchMode=yes -o ConnectTimeout=15 -o ServerAliveInterval=30 "$ssh_target" "$@"; }
remote_release() {
  remote "cd '$remote_dir' && set -a && . ./hahacode-release.env && set +a && ./hahacode-release.sh $*"
}
json_field() { python3 -c 'import json, sys; print(json.load(sys.stdin)[sys.argv[1]])' "$1"; }

# ---------------------------------------------------------------------------
step '1/8 source'
[[ "$(git rev-parse --abbrev-ref HEAD)" == main ]] || die 'check out main first'
[[ -z "$(git status --porcelain)" ]] || die 'commit or stash every change first'
git fetch --quiet origin main || die 'git fetch origin main failed'
source_commit="$(git rev-parse HEAD)"
if [[ "$source_commit" != "$(git rev-parse origin/main)" ]]; then
  git merge-base --is-ancestor origin/main HEAD || die 'local main has diverged from origin/main; rebase first'
  log "pushing $(git rev-list --count origin/main..HEAD) commit(s) to origin/main"
  git push --quiet origin HEAD:main || die 'git push failed'
fi

fields="$(python3 - <<'PY'
import json, re
release = json.load(open(".hahacode-release.json", encoding="utf-8"))
version, epoch, policy = release["upstream_version"], release["schema_epoch"], release["database_rollback"]
if not re.fullmatch(r"[0-9]+\.[0-9]+\.[0-9]+", version):
    raise SystemExit("invalid upstream_version")
if type(epoch) is not int or epoch <= 0:
    raise SystemExit("invalid schema_epoch")
if policy not in {"image-only", "backup-required"}:
    raise SystemExit("invalid database_rollback")
print(version, epoch, policy)
PY
)" || die 'invalid .hahacode-release.json'
read -r upstream epoch policy <<< "$fields"
[[ "$(tr -d '[:space:]' < backend/cmd/server/VERSION)" == "$upstream" ]] || die "backend/cmd/server/VERSION does not match upstream_version $upstream"
upstream_commit="$(git rev-parse -q --verify "refs/tags/v${upstream}^{commit}" || true)"
if [[ -z "$upstream_commit" ]]; then
  git fetch --quiet --no-tags "$upstream_repo" "refs/tags/v${upstream}" || die "cannot fetch upstream tag v$upstream"
  upstream_commit="$(git rev-parse 'FETCH_HEAD^{commit}')"
fi
git merge-base --is-ancestor "$upstream_commit" HEAD || die "HEAD does not contain upstream v$upstream"
log "commit ${source_commit:0:12}, upstream $upstream, schema epoch $epoch, $policy"

# ---------------------------------------------------------------------------
step '2/8 server state'
remote true || die "cannot reach the server through ssh $ssh_target"
remote "test ! -e '$remote_dir/hahacode-releases/pending.json'" \
  || die 'the server has an interrupted release (pending.json); reconcile it before shipping'
current_json="$(remote "cat '$remote_dir/hahacode-releases/current.json'")" || die 'cannot read server current.json'
current_version="$(json_field version <<< "$current_json")"
current_image="$(json_field image <<< "$current_json")"
current_epoch="$(json_field schema_epoch <<< "$current_json")"
current_commit="$(json_field source_commit <<< "$current_json")"
current_upstream="$(json_field upstream_version <<< "$current_json")"
log "server runs $current_version (commit ${current_commit:0:12}, schema epoch $current_epoch)"
[[ "$current_commit" != "$source_commit" ]] || die "the server already runs commit ${source_commit:0:12}"
(( epoch >= current_epoch )) || die "schema_epoch would move backwards ($current_epoch -> $epoch)"
git cat-file -e "${current_commit}^{commit}" 2>/dev/null || die "server commit $current_commit is not in this repository"
migrations="$(git diff --name-only "$current_commit" HEAD -- backend/migrations)"
if [[ -n "$migrations" && "$epoch" == "$current_epoch" && "$migrations_reviewed" != true ]]; then
  printf '%s\n' "$migrations" >&2
  die "migrations changed since $current_version but schema_epoch is still $epoch.
If the previous image cannot use the new schema, raise schema_epoch and set database_rollback to backup-required.
If it can, rerun with --migrations-reviewed."
fi
docker manifest inspect "$current_image" >/dev/null 2>&1 || die "cannot read $repo from GHCR; run docker login ghcr.io"

# ---------------------------------------------------------------------------
step '3/8 version'
if [[ -z "$sequence" ]]; then
  sequence=1
  if [[ "$current_upstream" == "$upstream" && "$current_version" =~ -haha\.([0-9]+)$ ]]; then
    sequence=$(( BASH_REMATCH[1] + 1 ))
  fi
  while docker manifest inspect "$repo:$upstream-haha.$sequence" >/dev/null 2>&1; do
    sequence=$(( sequence + 1 ))
  done
elif docker manifest inspect "$repo:$upstream-haha.$sequence" >/dev/null 2>&1; then
  die "$repo:$upstream-haha.$sequence already exists; pick an unused sequence"
fi
version="$upstream-haha.$sequence"
log "releasing $version"

# ---------------------------------------------------------------------------
step '4/8 deployment script checks'
/bin/bash deploy/tests/hahacode-release-test.sh >/dev/null 2>&1 || die 'deploy/tests/hahacode-release-test.sh failed'

# ---------------------------------------------------------------------------
step "5/8 build and publish $platform image (CI runs in parallel)"
build_args=(--build-arg "VERSION=$version" --build-arg "COMMIT=$source_commit" --build-arg BUILD_TYPE=managed-image)
[[ -z "${HAHACODE_GOPROXY:-}" ]] || build_args+=(--build-arg "GOPROXY=$HAHACODE_GOPROXY")
[[ -z "${HAHACODE_GOSUMDB:-}" ]] || build_args+=(--build-arg "GOSUMDB=$HAHACODE_GOSUMDB")
[[ -z "${HAHACODE_NPM_REGISTRY:-}" ]] || build_args+=(--build-arg "NPM_CONFIG_REGISTRY=$HAHACODE_NPM_REGISTRY")
docker buildx build --platform "$platform" --push \
  "${build_args[@]}" \
  --label "org.opencontainers.image.source=https://github.com/$gh_repo" \
  --label "org.opencontainers.image.title=HaHaCode Sub2API" \
  --label "org.opencontainers.image.version=$version" \
  --label "org.opencontainers.image.revision=$source_commit" \
  --label "io.hahacode.build.type=fork" \
  --label "io.hahacode.upstream.version=$upstream" \
  --label "io.hahacode.upstream.commit=$upstream_commit" \
  --label "io.hahacode.database.schema-epoch=$epoch" \
  --label "io.hahacode.database.rollback=$policy" \
  --tag "$repo:$version" --tag "$repo:sha-${source_commit:0:12}" \
  . || die 'image build or push failed'
digest="$(docker buildx imagetools inspect "$repo:$version" --format '{{.Manifest.Digest}}')" || die 'cannot read the published digest'
[[ "$digest" =~ ^sha256:[0-9a-f]{64}$ ]] || die "unexpected digest: $digest"
image="$repo@$digest"
log "published $image"

# ---------------------------------------------------------------------------
step '6/8 verify published image'
docker pull --quiet --platform "$platform" "$image" >/dev/null || die "cannot pull $image"
[[ "$(docker image inspect --format '{{.Os}}/{{.Architecture}}' "$image")" == "$platform" ]] || die "image is not $platform"
actual="$(docker run --rm --platform "$platform" --network none --entrypoint /app/sub2api "$image" --version 2>&1)" || die "binary failed to start: $actual"
[[ "$actual" == *"Sub2API $version (commit: $source_commit,"* ]] || die "binary reports: $actual"
check_label() {
  local value
  value="$(docker image inspect --format "{{index .Config.Labels \"$1\"}}" "$image")"
  [[ "$value" == "$2" ]] || die "label $1 is '$value', expected '$2'"
}
check_label org.opencontainers.image.version "$version"
check_label org.opencontainers.image.revision "$source_commit"
check_label io.hahacode.upstream.commit "$upstream_commit"
check_label io.hahacode.database.schema-epoch "$epoch"
check_label io.hahacode.database.rollback "$policy"
log "$actual"

# ---------------------------------------------------------------------------
step "7/8 wait for ${required_workflows[*]} on ${source_commit:0:12}"
started=$SECONDS
while true; do
  verdict="$(gh run list -R "$gh_repo" --commit "$source_commit" --limit 50 \
      --json workflowName,event,status,conclusion,databaseId,url \
    | python3 -c '
import json, sys
runs, required = json.load(sys.stdin), sys.argv[1:]
pending = []
for name in required:
    matching = [r for r in runs if r["workflowName"] == name and r["event"] == "push"]
    if not matching:
        pending.append(name + "=missing"); continue
    run = max(matching, key=lambda r: r["databaseId"])
    if run["status"] != "completed":
        pending.append(name + "=" + run["status"]); continue
    if run["conclusion"] != "success":
        print("fail", name, run["conclusion"], run["url"]); sys.exit()
print("wait " + " ".join(pending) if pending else "ok")
' "${required_workflows[@]}")" || die 'cannot read GitHub Actions status'
  case "$verdict" in
    ok) break ;;
    fail*) die "CI did not pass, nothing was deployed: ${verdict#fail }" ;;
  esac
  if [[ "$verdict" == *missing* && $(( SECONDS - started )) -gt 300 ]]; then
    die "required workflows never started: ${verdict#wait }"
  fi
  (( SECONDS - started < 5400 )) || die "CI still running after 90 minutes: ${verdict#wait }"
  log "${verdict#wait } ($(( (SECONDS - started) / 60 )) min)"
  sleep 30
done
log 'CI passed'

# ---------------------------------------------------------------------------
step '8/8 deploy'
for file in hahacode-release.sh docker-compose.hahacode.yml; do
  local_sum="$(shasum -a 256 "deploy/$file" | cut -d' ' -f1)"
  remote_sum="$(remote "sha256sum '$remote_dir/$file'" | cut -d' ' -f1)" || die "cannot read server $file"
  if [[ "$local_sum" != "$remote_sum" ]]; then
    scp -q -o BatchMode=yes "deploy/$file" "$ssh_target:$remote_dir/.$file.ship" || die "cannot upload $file"
    remote "cd '$remote_dir' && chmod --reference='$file' '.$file.ship' && mv -f '.$file.ship' '$file'" || die "cannot install $file"
    log "updated server $file"
  fi
done
remote "bash -n '$remote_dir/hahacode-release.sh'" || die 'server release script has a syntax error'

remote_release deploy "$image" || die "server deploy failed; read the server output above before doing anything else"

after_json="$(remote "cd '$remote_dir' && test ! -e hahacode-releases/pending.json && cat hahacode-releases/current.json")" \
  || die 'pending.json is still present after deploy'
[[ "$(json_field image <<< "$after_json")" == "$image" ]] || die 'server current.json does not record the new image'
[[ "$(json_field version <<< "$after_json")" == "$version" ]] || die 'server current.json does not record the new version'
remote "cd '$remote_dir' && set -a && . ./hahacode-release.env && set +a && curl -fsS \"\$HAHACODE_HEALTH_URL\" >/dev/null" \
  || die 'health check failed after deploy'

rollback='rollback needs a database restore (see HAHACODE_RELEASE.md)'
if [[ "$policy" == image-only && "$epoch" == "$current_epoch" ]]; then
  rollback="one-command rollback to $current_version is available"
fi
printf '\n[ship] DONE: %s is live\n  image    %s\n  commit   %s\n  previous %s, %s\n' \
  "$version" "$image" "$source_commit" "$current_version" "$rollback" >&2
