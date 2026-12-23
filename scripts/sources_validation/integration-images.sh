#!/usr/bin/env bash
set -euo pipefail
# Pull once before parallel test packages start. Keep Testcontainers'
# normal image names and versions regardless of the registry used.
prepare_image() {
  local image="$1" repository="$2" registry
  if docker image inspect "$image" >/dev/null 2>&1; then return 0; fi
  for registry in mirror.gcr.io public.ecr.aws/docker docker.io; do
    if [[ "$registry" == public.ecr.aws/docker && "$repository" != library/* ]]; then continue; fi
    if timeout 100 docker pull --quiet "$registry/$repository"; then
      if [[ "$registry" != docker.io ]]; then docker tag "$registry/$repository" "$image"; fi
      docker image inspect "$image" >/dev/null
      return 0
    fi
  done
  echo "::error::Failed to fetch $image for integration tests"
  return 1
}
case "${1:-all}" in
  combined|all)
    prepare_image postgres:18-alpine library/postgres:18-alpine
    ;;
  *) echo "usage: $0 [all|combined]" >&2; exit 2 ;;
esac
prepare_image testcontainers/ryuk:0.13.0 testcontainers/ryuk:0.13.0
if [[ "${1:-all}" == all ]]; then
  prepare_image postgres:18.1-alpine3.23 library/postgres:18.1-alpine3.23
  prepare_image redis:8.4-alpine library/redis:8.4-alpine
fi
