#!/usr/bin/env bash
set -Eeuo pipefail

usage() {
  echo "Usage: $0 <registry/repository> <release sequence> [--push]" >&2
  exit 2
}

[[ $# == 2 || ( $# == 3 && "$3" == --push ) ]] || usage
repo="$1"
sequence="$2"
[[ "$repo" =~ ^[a-z0-9][a-z0-9._:-]*/[a-z0-9][a-z0-9._/-]*$ && "$sequence" =~ ^[1-9][0-9]*$ ]] || usage

cd "$(dirname "$0")/.."
[[ -z "$(git status --porcelain)" ]] || { echo "Commit all release changes before building" >&2; exit 1; }

release_fields="$(python3 - <<'PY'
import json
import re
with open(".hahacode-release.json", encoding="utf-8") as source:
    release = json.load(source)
version = release["upstream_version"]
epoch = release["schema_epoch"]
policy = release["database_rollback"]
assert re.fullmatch(r"[0-9]+\.[0-9]+\.[0-9]+", version)
assert type(epoch) is int and epoch > 0
assert policy in {"image-only", "backup-required"}
print(version, epoch, policy)
PY
)"
read -r upstream epoch policy <<< "$release_fields"
[[ "$(tr -d '[:space:]' < backend/cmd/server/VERSION)" == "$upstream" ]]
upstream_commit="$(git rev-parse "v${upstream}^{commit}")"
git merge-base --is-ancestor "$upstream_commit" HEAD
source_commit="$(git rev-parse HEAD)"
version="${upstream}-haha.${sequence}"
image="$repo:$version"
metadata="$(mktemp)"
trap 'rm -f "$metadata"' EXIT

destination=--load
if [[ ${3:-} == --push ]]; then destination=--push; fi
build_args=(--build-arg "VERSION=$version" --build-arg "COMMIT=$source_commit" --build-arg BUILD_TYPE=managed-image)
if [[ -n "${HAHACODE_GOPROXY:-}" ]]; then build_args+=(--build-arg "GOPROXY=$HAHACODE_GOPROXY"); fi
if [[ -n "${HAHACODE_GOSUMDB:-}" ]]; then build_args+=(--build-arg "GOSUMDB=$HAHACODE_GOSUMDB"); fi
if [[ -n "${HAHACODE_NPM_REGISTRY:-}" ]]; then build_args+=(--build-arg "NPM_CONFIG_REGISTRY=$HAHACODE_NPM_REGISTRY"); fi
docker buildx build "$destination" --metadata-file "$metadata" \
  --platform "${HAHACODE_BUILD_PLATFORM:-linux/amd64}" \
  "${build_args[@]}" \
  --label "org.opencontainers.image.version=$version" \
  --label "org.opencontainers.image.revision=$source_commit" \
  --label "io.hahacode.build.type=fork" \
  --label "io.hahacode.upstream.version=$upstream" \
  --label "io.hahacode.upstream.commit=$upstream_commit" \
  --label "io.hahacode.database.schema-epoch=$epoch" \
  --label "io.hahacode.database.rollback=$policy" \
  --tag "$image" .

if [[ "$destination" == --push ]]; then
  digest="$(python3 -c 'import json, sys; print(json.load(open(sys.argv[1]))["containerimage.digest"])' "$metadata")"
  [[ "$digest" =~ ^sha256:[0-9a-f]{64}$ ]]
  image="$repo@$digest"
  docker pull "$image" >/dev/null
fi

actual="$(docker run --rm --entrypoint /app/sub2api "$image" --version 2>&1)"
[[ "$actual" == *"Sub2API $version (commit: $source_commit,"* ]]
label="$(docker image inspect --format '{{index .Config.Labels "org.opencontainers.image.revision"}}' "$image")"
[[ "$label" == "$source_commit" ]]
echo "$image"
