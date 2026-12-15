#!/usr/bin/env bash
set -euo pipefail

# Option A2 Fail-Closed Zero-Destroy / Zero-Replace Plan Gate
# Inspects `terraform show -json tfplan` BEFORE `terraform apply` and rejects
# any "delete" or replacement (["delete","create"] / ["create","delete"]) action
# unless exact lowercase allow_destructive_apply="true" AND a non-empty audit note
# are explicitly supplied on valid JSON.
#
# Exit codes:
#   0 - Safe plan (add/update/no-op only) or audited break-glass override
#   1 - Destructive/replacement action(s) blocked under Zero-Destroy policy
#   2 - Fail-closed error (missing/empty/malformed JSON, invalid flags/audit note)

allow_destructive="${ALLOW_DESTRUCTIVE_APPLY:-false}"
audit_note="${BREAK_GLASS_AUDIT_NOTE:-}"
plan_input=""

mask_auth_tokens() {
  printf '%s' "$1" | LC_ALL=C sed -E 's/[Bb][Ee][Aa][Rr][Ee][Rr][[:space:]]+[A-Za-z0-9._~+\/=-]+/Bearer [REDACTED]/g'
}

err_exit() {
  local msg
  msg="$(mask_auth_tokens "$1")"
  printf '[PLAN-GATE] ERROR: %s\n' "$msg" >&2
  printf "Remediation Hint: Generate plan JSON with 'terraform show -json tfplan > tfplan.json' (or supply a non-empty audit note when allow_destructive_apply=\"true\").\n" >&2
  exit 2
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --allow-destructive)
      if [[ $# -lt 2 ]]; then
        err_exit "missing value for --allow-destructive"
      fi
      allow_destructive="$2"
      shift 2
      ;;
    --allow-destructive=*)
      allow_destructive="${1#*=}"
      shift
      ;;
    --audit-note)
      if [[ $# -lt 2 ]]; then
        err_exit "missing value for --audit-note"
      fi
      audit_note="$2"
      shift 2
      ;;
    --audit-note=*)
      audit_note="${1#*=}"
      shift
      ;;
    -h|--help)
      printf 'Usage: %s [--allow-destructive true|false] [--audit-note <reason>] <tfplan.json | ->\n' "$0"
      exit 0
      ;;
    -)
      if [[ -n "$plan_input" ]]; then
        err_exit "unexpected extra positional argument: -"
      fi
      plan_input="-"
      shift
      ;;
    -*)
      err_exit "unknown flag: $1"
      ;;
    *)
      if [[ -n "$plan_input" ]]; then
        err_exit "unexpected extra positional argument: $1"
      fi
      plan_input="$1"
      shift
      ;;
  esac
done

if ! command -v jq >/dev/null 2>&1; then
  err_exit "jq is required on PATH to validate Terraform plan JSON"
fi

if [[ -z "$allow_destructive" ]]; then
  allow_destructive="false"
fi

case "$allow_destructive" in
  true|false)
    ;;
  *)
    err_exit "allow_destructive_apply must be exact lowercase 'true' or 'false' (got '$allow_destructive')"
    ;;
esac

if [[ "$allow_destructive" == "true" ]]; then
  stripped_note="$(printf '%s' "$audit_note" | LC_ALL=C tr -d '[:space:]')"
  if [[ -z "$stripped_note" ]]; then
    err_exit "break-glass override (allow_destructive_apply=\"true\") requires a non-empty break_glass_audit_note"
  fi
fi

if [[ -z "$plan_input" ]]; then
  err_exit "missing required plan JSON file argument (pass path or '-' for stdin)"
fi

tmp_stdin=""
cleanup() {
  if [[ -n "$tmp_stdin" && -f "$tmp_stdin" ]]; then
    rm -f "$tmp_stdin"
  fi
}
trap cleanup EXIT

plan_file="$plan_input"
if [[ "$plan_input" == "-" ]]; then
  tmp_stdin="$(mktemp "${TMPDIR:-/tmp}/plan_gate_stdin.XXXXXX")"
  cat > "$tmp_stdin"
  plan_file="$tmp_stdin"
fi

if [[ ! -f "$plan_file" ]]; then
  err_exit "plan JSON file not found: $plan_file"
fi

if [[ ! -r "$plan_file" ]]; then
  err_exit "plan JSON file is not readable: $plan_file"
fi

if [[ ! -s "$plan_file" ]]; then
  err_exit "plan JSON file is empty (0 bytes): $plan_file"
fi

schema_filter='
  length == 1 and
  (.[0] | type == "object" and
    (.resource_changes | type == "array") and
    all(.resource_changes[];
      type == "object" and
      (.change | type == "object") and
      (.change.actions | type == "array" and length > 0 and all(.[]; type == "string"))
    )
  )
'

if ! jq_diag="$(jq -e -s "$schema_filter" "$plan_file" 2>&1 >/dev/null)"; then
  if [[ -n "$jq_diag" ]]; then
    err_exit "invalid or malformed Terraform plan JSON in ${plan_file}: ${jq_diag}"
  fi
  err_exit "malformed Terraform plan JSON in ${plan_file}: expected object with array resource_changes and non-empty string array change.actions"
fi

total_count="$(jq -r '.resource_changes | length' "$plan_file")"
destructive_count="$(jq -r '[.resource_changes[] | select(.change.actions | index("delete") != null)] | length' "$plan_file")"

if [[ "$destructive_count" -gt 0 ]]; then
  if [[ "$allow_destructive" == "true" ]]; then
    scrubbed_note="$(mask_auth_tokens "$audit_note")"
    destructive_summary="$(jq -r '[.resource_changes[] | select(.change.actions | index("delete") != null) | "\(.address // "<unknown>") (\(.change.actions | join(",")))"] | join(", ")' "$plan_file")"
    scrubbed_summary="$(mask_auth_tokens "$destructive_summary")"
    printf '[PLAN-GATE] BREAK-GLASS OVERRIDE: proceeding with %s destructive/replacement resource change(s) [audit_note="%s"]: %s\n' \
      "$destructive_count" "$scrubbed_note" "$scrubbed_summary" >&2
    printf '[PLAN-GATE] PASS (break-glass): %s destructive action(s) approved with audit note.\n' "$destructive_count"
    exit 0
  fi

  destructive_lines="$(jq -r '.resource_changes[] | select(.change.actions | index("delete") != null) | "  - \(.address // "<unknown>") (actions: \(.change.actions | join(",")))"' "$plan_file")"
  scrubbed_lines="$(mask_auth_tokens "$destructive_lines")"
  printf '[PLAN-GATE] FAIL: blocked %s destructive or replacement resource change(s) under Option A2 Zero-Destroy policy:\n' "$destructive_count" >&2
  printf '%s\n' "$scrubbed_lines" >&2
  printf 'Remediation Hint: Refactor the Terraform change to avoid destroy/replace, or re-run with allow_destructive_apply="true" and a non-empty break_glass_audit_note.\n' >&2
  exit 1
fi

printf '[PLAN-GATE] PASS: 0 destructive or replacement actions across %s resource_changes (add/update/no-op only).\n' "$total_count"
exit 0
