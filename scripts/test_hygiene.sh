#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
# shellcheck source=scripts/go_env.sh
source "$SCRIPT_DIR/go_env.sh"

TMP_ROOT=""
cleanup() {
  if [ -n "${TMP_ROOT:-}" ] && [ -d "$TMP_ROOT" ]; then
    rm -rf "$TMP_ROOT"
  fi
}
trap cleanup EXIT

TMP_ROOT="$( (umask 077 && mktemp -d) )"

fail() {
  printf 'FAIL: %s\n' "$*" >&2
  exit 1
}

get_file_mode() {
  local path="$1"
  if stat -f '%Lp' "$path" >/dev/null 2>&1; then
    stat -f '%Lp' "$path"
  else
    stat -c '%a' "$path"
  fi
}

run_isolated_make() {
  env -u MAKEFLAGS -u MAKELEVEL -u MFLAGS make --no-print-directory "$@"
}

# ---------------------------------------------------------------------------
# Test 1: Unformatted Go file fmt-check rejection (combined + stderr check)
# ---------------------------------------------------------------------------
T1_DIR="$TMP_ROOT/test1"
mkdir -p "$T1_DIR/scripts"
cp "$REPO_ROOT/Makefile" "$T1_DIR/Makefile"
cp "$REPO_ROOT/scripts/go_env.sh" "$T1_DIR/scripts/go_env.sh"
cat << 'EOF' > "$T1_DIR/go.mod"
module example.com/fmttest

go 1.21
EOF
cat << 'EOF' > "$T1_DIR/bad_fmt.go"
package fmttest

func    BadlyFormatted(   x int ) int {
return x+1
}
EOF

set +e
t1_combined="$(run_isolated_make -C "$T1_DIR" fmt-check 2>&1)"
t1_rc=$?
set -e
[ "$t1_rc" -ne 0 ] || fail "Test 1: expected make fmt-check to fail on unformatted Go file"

set +e
run_isolated_make -C "$T1_DIR" fmt-check >"$T1_DIR/stdout.txt" 2>"$T1_DIR/stderr.txt"
t1_stderr_rc=$?
set -e
[ "$t1_stderr_rc" -ne 0 ] || fail "Test 1: expected stderr check run to fail"
[ ! -s "$T1_DIR/stdout.txt" ] || fail "Test 1: expected fmt-check stdout to be empty"

t1_stderr="$(cat "$T1_DIR/stderr.txt")"
case "$t1_combined" in
  *bad_fmt.go*) ;;
  *) fail "Test 1: combined output missing unformatted filename bad_fmt.go: $t1_combined" ;;
esac
case "$t1_stderr" in
  *bad_fmt.go*) ;;
  *) fail "Test 1: stderr missing unformatted filename bad_fmt.go: $t1_stderr" ;;
esac
case "$t1_stderr" in
  *"Run 'make fmt'"*) ;;
  *) fail "Test 1: stderr missing \"Run 'make fmt'\" hint: $t1_stderr" ;;
esac

gofmt -w "$T1_DIR/bad_fmt.go"
run_isolated_make -C "$T1_DIR" fmt-check >/dev/null 2>&1 || fail "Test 1: expected make fmt-check to pass after gofmt -w"
printf 'PASS: Test 1 (fmt-check rejection & remediation)\n'

# ---------------------------------------------------------------------------
# Test 2: Unseeded mirror fail-closed exit, verbatim C2 hint & redact_secrets
# ---------------------------------------------------------------------------
T2_EMPTY_MIRROR="$TMP_ROOT/empty_mirror"
mkdir -p "$T2_EMPTY_MIRROR"

expected_err="Error: offline Terraform plugin mirror not seeded at ${T2_EMPTY_MIRROR} (missing registry.terraform.io/hashicorp/google)."
expected_hint="Hint: seed the local mirror once with network access: ALLOW_NETWORK=1 make seed-plugin-cache (or terraform providers mirror ${T2_EMPTY_MIRROR}), then re-run make hygiene."

set +e
t2_unset_out="$(env -u ALLOW_NETWORK TF_PLUGIN_CACHE_DIR="$T2_EMPTY_MIRROR" "$REPO_ROOT/scripts/tf_validate.sh" 2>&1 >/dev/null)"
t2_unset_rc=$?
set -e
[ "$t2_unset_rc" -eq 1 ] || fail "Test 2 (unset ALLOW_NETWORK): expected exit 1, got $t2_unset_rc"
case "$t2_unset_out" in
  *"$expected_err"*) ;;
  *) fail "Test 2 (unset ALLOW_NETWORK): missing verbatim C2 Error line: $t2_unset_out" ;;
esac
case "$t2_unset_out" in
  *"$expected_hint"*) ;;
  *) fail "Test 2 (unset ALLOW_NETWORK): missing verbatim C2 Hint line: $t2_unset_out" ;;
esac

set +e
t2_zero_out="$(ALLOW_NETWORK=0 TF_PLUGIN_CACHE_DIR="$T2_EMPTY_MIRROR" "$REPO_ROOT/scripts/tf_validate.sh" 2>&1 >/dev/null)"
t2_zero_rc=$?
set -e
[ "$t2_zero_rc" -eq 1 ] || fail "Test 2 (ALLOW_NETWORK=0): expected exit 1, got $t2_zero_rc"
case "$t2_zero_out" in
  *"$expected_err"*) ;;
  *) fail "Test 2 (ALLOW_NETWORK=0): missing verbatim C2 Error line: $t2_zero_out" ;;
esac

# Secret redaction verification (construct synthetic secrets dynamically)
synth_tok="eyJsynthetic_token_12345"
synth_bearer="Bearer ${synth_tok}"
redacted_bearer="$(printf 'auth failed: %s\n' "$synth_bearer" | redact_secrets)"
case "$redacted_bearer" in
  *"Bearer [REDACTED]"*) ;;
  *) fail "Test 2: redact_secrets failed to mask Bearer token: $redacted_bearer" ;;
esac
case "$redacted_bearer" in
  *"$synth_tok"*) fail "Test 2: redact_secrets leaked synthetic bearer token" ;;
esac

synth_ghp="ghp""_synthetic_token_12345"
redacted_ghp="$(printf 'pat=%s\n' "$synth_ghp" | redact_secrets)"
case "$redacted_ghp" in
  *"[REDACTED]"*) ;;
  *) fail "Test 2: redact_secrets failed to mask ghp token: $redacted_ghp" ;;
esac
case "$redacted_ghp" in
  *"$synth_ghp"*) fail "Test 2: redact_secrets leaked synthetic ghp token" ;;
esac
printf 'PASS: Test 2 (unseeded mirror fail-closed C2 diagnostics & secret redaction)\n'

# ---------------------------------------------------------------------------
# Test 3: seed-plugin-cache fail-closed without ALLOW_NETWORK=1
# ---------------------------------------------------------------------------
T3_TARGET_MIRROR="$TMP_ROOT/t3_mirror_should_not_exist"
set +e
t3_out="$(ALLOW_NETWORK=0 TF_PLUGIN_CACHE_DIR="$T3_TARGET_MIRROR" "$REPO_ROOT/scripts/tf_seed_mirror.sh" 2>&1)"
t3_rc=$?
set -e
[ "$t3_rc" -eq 1 ] || fail "Test 3: expected tf_seed_mirror.sh to exit 1 with ALLOW_NETWORK=0, got $t3_rc"
[ ! -d "$T3_TARGET_MIRROR" ] || fail "Test 3: expected tf_seed_mirror.sh not to create $T3_TARGET_MIRROR when ALLOW_NETWORK!=1"
case "$t3_out" in
  *"ALLOW_NETWORK=1 make seed-plugin-cache"*) ;;
  *) fail "Test 3: missing ALLOW_NETWORK=1 hint in error output: $t3_out" ;;
esac
printf 'PASS: Test 3 (seed-plugin-cache fail-closed without ALLOW_NETWORK=1)\n'

# ---------------------------------------------------------------------------
# Test 4 & 5: Offline filesystem_mirror + dev_overrides end-to-end validation,
# caller TF_DEV_OVERRIDES_DIR preservation, ambient TF_CLI_CONFIG_FILE override,
# 0600 permissions, zero secret leaks, and zero modules/*/ pollution
# ---------------------------------------------------------------------------
TF_OS="$(go env GOOS)"
TF_ARCH="$(go env GOARCH)"

CALLER_OVERRIDES_DIR="$TMP_ROOT/caller_overrides"
mkdir -p "$CALLER_OVERRIDES_DIR"

AMBIENT_RC="$TMP_ROOT/ambient.terraformrc"
cat << 'EOF' > "$AMBIENT_RC"
provider_installation {
  direct {}
}
EOF

SYNTH_MIRROR="$TMP_ROOT/synth_mirror"
GOOGLE_STUB_DIR="$(printf '%s/%s/%s/%s/%s/%s_%s' "$SYNTH_MIRROR" "registry.terraform.io" "hashicorp" "google" "7.0.0" "$TF_OS" "$TF_ARCH")"
GOOGLE_STUB_BIN="$(printf '%s/%s_v%s' "$GOOGLE_STUB_DIR" "terraform-provider-google" "7.0.0")"
mkdir -p "$GOOGLE_STUB_DIR"
cat << 'EOF' > "$GOOGLE_STUB_BIN"
#!/usr/bin/env sh
exit 0
EOF
chmod 0755 "$GOOGLE_STUB_BIN"

# Fixture A: HCL-only offline validation declaring hashicorp/google ONLY inside required_providers
FIXTURE_HCL_MODS="$TMP_ROOT/fixture_hcl_mods"
mkdir -p "$FIXTURE_HCL_MODS/smoke"
cat << 'EOF' > "$FIXTURE_HCL_MODS/smoke/main.tf"
terraform {
  required_version = ">= 1.5.0"
  required_providers {
    google = {
      source  = "hashicorp/google"
      version = ">= 7.0.0, < 8.0.0"
    }
    supercargo = {
      source  = "supercargo-dev/supercargo"
      version = ">= 0.1.0"
    }
  }
}

variable "team_name" {
  type    = string
  default = "smoke-team"
}

output "team_name" {
  value = var.team_name
}
EOF

set +e
t4_out="$(
  TF_CLI_CONFIG_FILE="$AMBIENT_RC" \
  TF_DEV_OVERRIDES_DIR="$CALLER_OVERRIDES_DIR" \
  TF_PLUGIN_CACHE_DIR="$SYNTH_MIRROR" \
  MODULES_DIR="$FIXTURE_HCL_MODS" \
  "$REPO_ROOT/scripts/tf_validate.sh" 2>&1
)"
t4_rc=$?
set -e
[ "$t4_rc" -eq 0 ] || fail "Test 4 (HCL offline mirror validation): expected exit 0, got $t4_rc: $t4_out"

[ -d "$CALLER_OVERRIDES_DIR" ] || fail "Test 4: caller-supplied TF_DEV_OVERRIDES_DIR was deleted"
[ -x "$CALLER_OVERRIDES_DIR/terraform-provider-supercargo" ] || fail "Test 4: missing compiled provider binary in caller overrides dir"
GENERATED_RC="$CALLER_OVERRIDES_DIR/.terraformrc"
[ -f "$GENERATED_RC" ] || fail "Test 4: generated .terraformrc missing at $GENERATED_RC"

rc_mode="$(get_file_mode "$GENERATED_RC")"
[ "$rc_mode" = "600" ] || [ "$rc_mode" = "0600" ] || fail "Test 4: expected .terraformrc mode 0600, got $rc_mode"

grep -q 'dev_overrides' "$GENERATED_RC" || fail "Test 4: generated .terraformrc missing dev_overrides"
grep -q 'filesystem_mirror' "$GENERATED_RC" || fail "Test 4: generated .terraformrc missing filesystem_mirror"
if grep -q 'direct' "$GENERATED_RC"; then
  fail "Test 4: generated .terraformrc must not contain direct {}"
fi
if grep -qE '(Bearer|SUPERCARGO_DEV_PAT|ghp_|github_pat_)' "$GENERATED_RC"; then
  fail "Test 4: generated .terraformrc leaked credential/token markers"
fi

# Fixture B: Full GetProviderSchema RPC check against compiled supercargo_team resource
FIXTURE_RPC_VALID="$TMP_ROOT/fixture_rpc_valid"
mkdir -p "$FIXTURE_RPC_VALID/team_valid"
cat << 'EOF' > "$FIXTURE_RPC_VALID/team_valid/main.tf"
terraform {
  required_version = ">= 1.5.0"
  required_providers {
    google = {
      source  = "hashicorp/google"
      version = ">= 7.0.0, < 8.0.0"
    }
    supercargo = {
      source  = "supercargo-dev/supercargo"
      version = ">= 0.1.0"
    }
  }
}

resource "supercargo_team" "smoke" {
  name       = "smoke-team"
  data_asset = "go://github.com/supercargo-dev/core/test"
  members    = ["user@example.com"]
}
EOF

set +e
t4_rpc_out="$(
  TF_CLI_CONFIG_FILE="$AMBIENT_RC" \
  TF_DEV_OVERRIDES_DIR="$CALLER_OVERRIDES_DIR" \
  TF_PLUGIN_CACHE_DIR="$SYNTH_MIRROR" \
  MODULES_DIR="$FIXTURE_RPC_VALID" \
  "$REPO_ROOT/scripts/tf_validate.sh" 2>&1
)"
t4_rpc_rc=$?
set -e

if [ "$t4_rpc_rc" -eq 0 ]; then
  FIXTURE_RPC_INVALID="$TMP_ROOT/fixture_rpc_invalid"
  mkdir -p "$FIXTURE_RPC_INVALID/team_invalid"
  cat << 'EOF' > "$FIXTURE_RPC_INVALID/team_invalid/main.tf"
terraform {
  required_version = ">= 1.5.0"
  required_providers {
    google = {
      source  = "hashicorp/google"
      version = ">= 7.0.0, < 8.0.0"
    }
    supercargo = {
      source  = "supercargo-dev/supercargo"
      version = ">= 0.1.0"
    }
  }
}

resource "supercargo_team" "bad" {
  name                  = "smoke-team"
  data_asset            = "go://github.com/supercargo-dev/core/test"
  members               = ["user@example.com"]
  unsupported_test_attr = "invalid"
}
EOF
  set +e
  t4_bad_out="$(
    TF_CLI_CONFIG_FILE="$AMBIENT_RC" \
    TF_DEV_OVERRIDES_DIR="$CALLER_OVERRIDES_DIR" \
    TF_PLUGIN_CACHE_DIR="$SYNTH_MIRROR" \
    MODULES_DIR="$FIXTURE_RPC_INVALID" \
    "$REPO_ROOT/scripts/tf_validate.sh" 2>&1
  )"
  t4_bad_rc=$?
  set -e
  [ "$t4_bad_rc" -ne 0 ] || fail "Test 4: expected GetProviderSchema validation to reject invalid supercargo_team attribute: $t4_bad_out"
  printf 'PASS: Test 4 (offline mirror + dev_overrides + GetProviderSchema RPC validation)\n'
else
  set +e
  t4_trace_out="$(
    TF_LOG=TRACE \
    TF_CLI_CONFIG_FILE="$AMBIENT_RC" \
    TF_DEV_OVERRIDES_DIR="$CALLER_OVERRIDES_DIR" \
    TF_PLUGIN_CACHE_DIR="$SYNTH_MIRROR" \
    MODULES_DIR="$FIXTURE_RPC_VALID" \
    "$REPO_ROOT/scripts/tf_validate.sh" 2>&1
  )"
  set -e
  case "$t4_trace_out" in
    *"connect: operation not permitted"*)
      printf 'SKIP: go-plugin GetProviderSchema RPC sub-check skipped under Darwin Seatbelt (connect AF_UNIX operation not permitted)\n'
      printf 'PASS: Test 4 (offline mirror + dev_overrides HCL validation; caller TF_DEV_OVERRIDES_DIR preserved)\n'
      ;;
    *)
      fail "Test 4 (GetProviderSchema RPC check): unexpected failure: $t4_rpc_out"
      ;;
  esac
fi

# Verify zero .terraform or .terraform.lock.hcl pollution in repo modules/*/
polluted="$(find "$REPO_ROOT/modules" \( -name '.terraform' -o -name '.terraform.lock.hcl' \) 2>/dev/null || true)"
[ -z "$polluted" ] || fail "Test 4: detected Terraform state pollution in repo modules: $polluted"
printf 'PASS: Test 4/5 (clean repo modules/*/ worktree verified)\n'
