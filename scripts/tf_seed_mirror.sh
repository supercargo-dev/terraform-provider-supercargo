#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=scripts/go_env.sh
source "$SCRIPT_DIR/go_env.sh"

ALLOW_NETWORK="${ALLOW_NETWORK:-0}"
TF_PLUGIN_CACHE_DIR="${TF_PLUGIN_CACHE_DIR:-$HOME/.terraform.d/plugin-cache}"

if [ "$ALLOW_NETWORK" != "1" ]; then
  printf '%s\n' "Error: network seeding is disabled (ALLOW_NETWORK=${ALLOW_NETWORK})." >&2
  printf '%s\n' "Hint: re-run with explicit network opt-in: ALLOW_NETWORK=1 make seed-plugin-cache" >&2
  exit 1
fi

if ! command -v terraform >/dev/null 2>&1; then
  printf '%s\n' "Error: terraform binary not found on PATH." >&2
  exit 1
fi

case "$TF_PLUGIN_CACHE_DIR" in
  /*) ;;
  *) TF_PLUGIN_CACHE_DIR="$(pwd)/$TF_PLUGIN_CACHE_DIR" ;;
esac

CREATED_SEED_TMP=""
cleanup() {
  if [ -n "${CREATED_SEED_TMP:-}" ] && [ -d "$CREATED_SEED_TMP" ]; then
    rm -rf "$CREATED_SEED_TMP"
  fi
}
trap cleanup EXIT

CREATED_SEED_TMP="$( (umask 077 && mktemp -d) )"

cat << 'EOF' > "$CREATED_SEED_TMP/versions.tf"
terraform {
  required_version = ">= 1.5.0"
  required_providers {
    google = {
      source  = "hashicorp/google"
      version = ">= 7.0.0, < 8.0.0"
    }
    google-beta = {
      source  = "hashicorp/google-beta"
      version = ">= 6.0.0, < 8.0.0"
    }
    time = {
      source  = "hashicorp/time"
      version = ">= 0.9.0"
    }
    random = {
      source  = "hashicorp/random"
      version = ">= 3.0.0"
    }
  }
}
EOF

mkdir -p "$TF_PLUGIN_CACHE_DIR"

mirror_args=()
if [ -n "${TF_MIRROR_PLATFORMS:-}" ]; then
  for plat in $TF_MIRROR_PLATFORMS; do
    mirror_args+=("-platform=${plat}")
  done
fi

set +e
mirror_out="$(
  cd "$CREATED_SEED_TMP" && \
  unset TF_CLI_CONFIG_FILE && \
  terraform providers mirror ${mirror_args[@]+"${mirror_args[@]}"} "$TF_PLUGIN_CACHE_DIR" 2>&1
)"
mirror_rc=$?
set -e

if [ "$mirror_rc" -ne 0 ]; then
  printf '%s\n' "$mirror_out" | redact_secrets >&2
  exit "$mirror_rc"
fi

for provider in google google-beta time random; do
  provider_dir="$(printf '%s/%s/%s/%s' "$TF_PLUGIN_CACHE_DIR" "registry.terraform.io" "hashicorp" "$provider")"
  if [ ! -d "$provider_dir" ] || [ -z "$(find "$provider_dir" -type f \( -name '*.zip' -o -name "terraform-provider-${provider}*" \) 2>/dev/null | head -n 1)" ]; then
    printf 'Error: mirror verification failed for registry.terraform.io/hashicorp/%s at %s.\n' "$provider" "$TF_PLUGIN_CACHE_DIR" >&2
    exit 1
  fi
done

printf 'Seeded offline Terraform plugin mirror at %s\n' "$TF_PLUGIN_CACHE_DIR"
