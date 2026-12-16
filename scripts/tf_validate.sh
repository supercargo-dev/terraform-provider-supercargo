#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
# shellcheck source=scripts/go_env.sh
source "$SCRIPT_DIR/go_env.sh"

DEFAULT_PLUGIN_CACHE_DIR="$HOME/.terraform.d/plugin-cache"
FALLBACK_PLUGIN_CACHE_DIR="$HOME/.cache/terraform/plugin-cache"
TF_PLUGIN_CACHE_DIR="${TF_PLUGIN_CACHE_DIR:-$DEFAULT_PLUGIN_CACHE_DIR}"
MODULES_DIR="${MODULES_DIR:-modules}"

case "$TF_PLUGIN_CACHE_DIR" in
  /*) ;;
  *) TF_PLUGIN_CACHE_DIR="$(pwd)/$TF_PLUGIN_CACHE_DIR" ;;
esac

case "$MODULES_DIR" in
  /*) ;;
  *) MODULES_DIR="$REPO_ROOT/$MODULES_DIR" ;;
esac

if [ ! -d "$MODULES_DIR" ]; then
  printf 'Error: modules directory not found at %s.\n' "$MODULES_DIR" >&2
  exit 1
fi

if ! command -v terraform >/dev/null 2>&1; then
  printf '%s\n' "Error: terraform binary not found on PATH." >&2
  exit 1
fi

provider_is_seeded() {
  local cache_dir="$1"
  local provider="$2"
  local provider_dir="$cache_dir/registry.terraform.io/hashicorp/$provider"
  [ -r "$cache_dir" ] && [ -x "$cache_dir" ] || return 1
  [ -d "$provider_dir" ] || return 1
  [ -n "$(find "$provider_dir" -type f \( -name '*.zip' -o -name "terraform-provider-${provider}*" \) 2>/dev/null | head -n 1)" ]
}

detect_required_hashicorp_providers() {
  local mods_dir="$1"
  local providers="google"

  if grep -rn -E '(hashicorp/google-beta|[[:space:]=]"?google-beta"?)' "$mods_dir" --include='*.tf' >/dev/null 2>&1; then
    providers="$providers google-beta"
  fi
  if grep -rn -E '(hashicorp/time|(resource|data)[[:space:]]+"time_)' "$mods_dir" --include='*.tf' >/dev/null 2>&1; then
    providers="$providers time"
  fi
  if grep -rn -E '(hashicorp/random|(resource|data)[[:space:]]+"random_)' "$mods_dir" --include='*.tf' >/dev/null 2>&1; then
    providers="$providers random"
  fi

  printf '%s\n' "$providers"
}

all_providers_seeded() {
  local cache_dir="$1"
  local required_list="$2"
  local p
  for p in $required_list; do
    if ! provider_is_seeded "$cache_dir" "$p"; then
      return 1
    fi
  done
  return 0
}

REQUIRED_PROVIDERS="$(detect_required_hashicorp_providers "$MODULES_DIR")"

if [ "$TF_PLUGIN_CACHE_DIR" = "$DEFAULT_PLUGIN_CACHE_DIR" ]; then
  if ! all_providers_seeded "$TF_PLUGIN_CACHE_DIR" "$REQUIRED_PROVIDERS"; then
    if all_providers_seeded "$FALLBACK_PLUGIN_CACHE_DIR" "$REQUIRED_PROVIDERS"; then
      TF_PLUGIN_CACHE_DIR="$FALLBACK_PLUGIN_CACHE_DIR"
    fi
  fi
fi

for provider in $REQUIRED_PROVIDERS; do
  if ! provider_is_seeded "$TF_PLUGIN_CACHE_DIR" "$provider"; then
    printf 'Error: offline Terraform plugin mirror not seeded at %s (missing registry.terraform.io/hashicorp/%s).\n' \
      "$TF_PLUGIN_CACHE_DIR" "$provider" >&2
    printf 'Hint: seed the local mirror once with network access: ALLOW_NETWORK=1 make seed-plugin-cache (or terraform providers mirror %s), then re-run make hygiene.\n' \
      "$TF_PLUGIN_CACHE_DIR" >&2
    exit 1
  fi
done

CREATED_WORK_TMP=""
CREATED_MIRROR_TMP=""
CREATED_OVERRIDES_TMP=""

cleanup() {
  if [ -n "${CREATED_WORK_TMP:-}" ] && [ -d "$CREATED_WORK_TMP" ]; then
    rm -rf "$CREATED_WORK_TMP"
  fi
  if [ -n "${CREATED_MIRROR_TMP:-}" ] && [ -d "$CREATED_MIRROR_TMP" ]; then
    rm -rf "$CREATED_MIRROR_TMP"
  fi
  if [ -n "${CREATED_OVERRIDES_TMP:-}" ] && [ -d "$CREATED_OVERRIDES_TMP" ]; then
    rm -rf "$CREATED_OVERRIDES_TMP"
  fi
}
trap cleanup EXIT

if [ -n "${TF_DEV_OVERRIDES_DIR:-}" ]; then
  case "$TF_DEV_OVERRIDES_DIR" in
    /*) OVERRIDES_DIR="$TF_DEV_OVERRIDES_DIR" ;;
    *) OVERRIDES_DIR="$(pwd)/$TF_DEV_OVERRIDES_DIR" ;;
  esac
  mkdir -p "$OVERRIDES_DIR"
else
  CREATED_OVERRIDES_TMP="$( (umask 077 && mktemp -d) )"
  OVERRIDES_DIR="$CREATED_OVERRIDES_TMP"
fi

CREATED_MIRROR_TMP="$( (umask 077 && mktemp -d) )"
CREATED_WORK_TMP="$( (umask 077 && mktemp -d) )"

set +e
build_out="$(cd "$REPO_ROOT" && go build -o "$OVERRIDES_DIR/terraform-provider-supercargo" . 2>&1)"
build_rc=$?
set -e
if [ "$build_rc" -ne 0 ]; then
  printf '%s\n' "$build_out" | redact_secrets >&2
  exit "$build_rc"
fi

TF_OS="$(go env GOOS)"
TF_ARCH="$(go env GOARCH)"
SC_VER="0.1.0"
SC_BIN="terraform-provider-supercargo"
SC_MIRROR_BIN_DIR="$(printf '%s/%s/%s/%s/%s/%s_%s' "$CREATED_MIRROR_TMP" "registry.terraform.io" "supercargo-dev" "supercargo" "$SC_VER" "$TF_OS" "$TF_ARCH")"
SC_MIRROR_BIN_PATH="$(printf '%s/%s_v%s' "$SC_MIRROR_BIN_DIR" "$SC_BIN" "$SC_VER")"
mkdir -p "$SC_MIRROR_BIN_DIR"
cp "$OVERRIDES_DIR/$SC_BIN" "$SC_MIRROR_BIN_PATH"
chmod 0755 "$SC_MIRROR_BIN_PATH"

validate_hcl_path() {
  local label="$1"
  local val="$2"
  case "$val" in
    *\"*|*$'\n'*|*$'\r'*)
      printf 'Error: %s contains unsupported quote or newline characters.\n' "$label" >&2
      exit 1
      ;;
  esac
}

validate_hcl_path "TF_DEV_OVERRIDES_DIR" "$OVERRIDES_DIR"
validate_hcl_path "CREATED_MIRROR_TMP" "$CREATED_MIRROR_TMP"
validate_hcl_path "TF_PLUGIN_CACHE_DIR" "$TF_PLUGIN_CACHE_DIR"

TERRAFORMRC_PATH="$OVERRIDES_DIR/.terraformrc"
(
  umask 077
  cat << EOF > "$TERRAFORMRC_PATH"
provider_installation {
  dev_overrides {
    "supercargo-dev/supercargo"                      = "$OVERRIDES_DIR"
    "registry.terraform.io/supercargo-dev/supercargo" = "$OVERRIDES_DIR"
  }
  filesystem_mirror {
    path    = "$CREATED_MIRROR_TMP"
    include = ["registry.terraform.io/supercargo-dev/*"]
  }
  filesystem_mirror {
    path    = "$TF_PLUGIN_CACHE_DIR"
    include = ["registry.terraform.io/hashicorp/*"]
  }
}
EOF
)
chmod 0600 "$TERRAFORMRC_PATH"
export TF_CLI_CONFIG_FILE="$TERRAFORMRC_PATH"

WORK_MODULES_DIR="$CREATED_WORK_TMP/modules"
mkdir -p "$WORK_MODULES_DIR"
(cd "$MODULES_DIR" && tar -cf - --exclude='.terraform' --exclude='.terraform.lock.hcl' .) | (cd "$WORK_MODULES_DIR" && tar -xf -)

module_dirs=()
for dir in "$WORK_MODULES_DIR"/*/; do
  if [ -d "$dir" ] && [ -n "$(find "$dir" -maxdepth 1 -name '*.tf' 2>/dev/null | head -n 1)" ]; then
    module_dirs+=("$dir")
  fi
done
if [ "${#module_dirs[@]}" -eq 0 ] && [ -n "$(find "$WORK_MODULES_DIR" -maxdepth 1 -name '*.tf' 2>/dev/null | head -n 1)" ]; then
  module_dirs+=("$WORK_MODULES_DIR")
fi

if [ "${#module_dirs[@]}" -eq 0 ]; then
  printf 'Error: no Terraform module directories with *.tf files found under %s.\n' "$MODULES_DIR" >&2
  exit 1
fi

for dir in "${module_dirs[@]}"; do
  mod_name="$(basename "$dir")"
  printf 'Validating module in %s\n' "$mod_name"

  set +e
  init_out="$(
    cd "$dir" && \
    unset TF_PLUGIN_CACHE_DIR && \
    terraform init -backend=false -input=false -no-color 2>&1
  )"
  init_rc=$?
  set -e
  if [ "$init_rc" -ne 0 ]; then
    printf '%s\n' "$init_out" | redact_secrets >&2
    exit "$init_rc"
  fi

  set +e
  val_out="$(
    cd "$dir" && \
    unset TF_PLUGIN_CACHE_DIR && \
    terraform validate -no-color 2>&1
  )"
  val_rc=$?
  set -e
  if [ "$val_rc" -ne 0 ]; then
    printf '%s\n' "$val_out" | redact_secrets >&2
    exit "$val_rc"
  fi
done

printf 'Validated %d module(s) offline via %s\n' "${#module_dirs[@]}" "$TF_PLUGIN_CACHE_DIR"
