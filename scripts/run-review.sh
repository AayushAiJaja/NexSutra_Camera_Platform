#!/usr/bin/env bash
# Generic, model-agnostic autonomous single-round review runner wrapping
# scripts/prepare-review.sh and a non-interactive read-only reviewer CLI (default: codex exec).
#
# Preserves all NEAF review invariants:
#   - builder != reviewer (fresh isolated session every round)
#   - strict read-only reviewer sandbox
#   - exact candidate SHA untouched; prompt/report stored in refs/notes/review-{requests,reviews}
#   - automatic worktree & sidecar cleanup (unless --keep-worktree)
#   - NO auto-merge / NO auto-push (human approval always required)
#
# Usage:
#   scripts/run-review.sh <base-sha> <candidate-sha> [options]
#
# Options:
#   --prev <sha>          Previously reviewed candidate SHA (incremental delta)
#   --spec <path>         Authoritative specification / contract path
#   --risk <tier>         LOW | MEDIUM | HIGH (default: MEDIUM)
#   --model <name>        Optional model override passed to codex exec (-m)
#   --reviewer-cmd <cmd>  Optional custom command replacing codex exec (reads prompt on stdin, writes report to stdout)
#   --allow-dirty         Forward --allow-dirty to prepare-review.sh
#   --keep-worktree       Do not delete detached worktree and sidecar files on exit
#   --print-report        Print the attached review report to stdout
#   -h, --help            Show this help text

set -euo pipefail

usage() {
  sed -n '2,23p' "$0" | sed 's/^# \{0,1\}//'
}

die() {
  printf 'ERROR: %s\n' "$*" >&2
  exit 1
}

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd -P)"
PREPARE_SCRIPT="${SCRIPT_DIR}/prepare-review.sh"
[[ -x "$PREPARE_SCRIPT" ]] || die "Missing executable sibling script: $PREPARE_SCRIPT"

if [[ $# -lt 1 ]]; then
  usage >&2
  exit 1
fi
if [[ "$1" == "-h" || "$1" == "--help" ]]; then
  usage
  exit 0
fi
if [[ $# -lt 2 ]]; then
  die "Expected <base-sha> <candidate-sha>"
fi

BASE_SHA="$1"
CANDIDATE_SHA="$2"
shift 2

PREV_SHA=""
SPEC_PATH=""
RISK_TIER="MEDIUM"
MODEL=""
REVIEWER_CMD=""
ALLOW_DIRTY=0
KEEP_WORKTREE=0
PRINT_REPORT=0

while [[ $# -gt 0 ]]; do
  case "$1" in
    --prev)
      [[ $# -ge 2 ]] || die "--prev requires a SHA"
      PREV_SHA="$2"
      shift 2
      ;;
    --spec)
      [[ $# -ge 2 ]] || die "--spec requires a path"
      SPEC_PATH="$2"
      shift 2
      ;;
    --risk)
      [[ $# -ge 2 ]] || die "--risk requires LOW|MEDIUM|HIGH"
      RISK_TIER="$2"
      shift 2
      ;;
    --model)
      [[ $# -ge 2 ]] || die "--model requires a model name"
      MODEL="$2"
      shift 2
      ;;
    --reviewer-cmd)
      [[ $# -ge 2 ]] || die "--reviewer-cmd requires a command string"
      REVIEWER_CMD="$2"
      shift 2
      ;;
    --allow-dirty)
      ALLOW_DIRTY=1
      shift
      ;;
    --keep-worktree)
      KEEP_WORKTREE=1
      shift
      ;;
    --print-report)
      PRINT_REPORT=1
      shift
      ;;
    -h|--help)
      usage
      exit 0
      ;;
    *)
      die "Unknown option: $1"
      ;;
  esac
done

REPO_ROOT="$(git rev-parse --show-toplevel 2>/dev/null)" || die "Not inside a Git repository"
REPO_NAME="$(basename "$REPO_ROOT")"
CANDIDATE_FULL="$(git -C "$REPO_ROOT" rev-parse --verify "${CANDIDATE_SHA}^{commit}" 2>/dev/null)" || die "Invalid candidate SHA: $CANDIDATE_SHA"
CANDIDATE_SHORT="$(git -C "$REPO_ROOT" rev-parse --short=7 "$CANDIDATE_FULL")"

PREP_ARGS=("$BASE_SHA" "$CANDIDATE_FULL" "--risk" "$RISK_TIER")
[[ -n "$PREV_SHA" ]] && PREP_ARGS+=("--prev" "$PREV_SHA")
[[ -n "$SPEC_PATH" ]] && PREP_ARGS+=("--spec" "$SPEC_PATH")
[[ "$ALLOW_DIRTY" -eq 1 ]] && PREP_ARGS+=("--allow-dirty")

# 1. Prepare detached review worktree & save prompt in refs/notes/review-requests.
PREP_OUT="$("$PREPARE_SCRIPT" "${PREP_ARGS[@]}")"
WT_DIR="$(printf '%s\n' "$PREP_OUT" | sed -n 's/^  Worktree:[[:space:]]*//p' | head -n 1)"
PROMPT_FILE="$(printf '%s\n' "$PREP_OUT" | sed -n 's/^  Prompt file:[[:space:]]*//p' | head -n 1)"
[[ -n "$WT_DIR" && -d "$WT_DIR" ]] || die "Could not determine prepared worktree path"
[[ -n "$PROMPT_FILE" && -f "$PROMPT_FILE" ]] || die "Could not determine prepared prompt file path"

REPORT_FILE="${WT_DIR}.report.md"
LAST_MSG_FILE="${WT_DIR}.last.md"

cleanup() {
  rm -f "$LAST_MSG_FILE"
  if [[ "$KEEP_WORKTREE" -eq 0 && -d "$WT_DIR" ]]; then
    "$PREPARE_SCRIPT" --cleanup "$WT_DIR" >/dev/null 2>&1 || true
  fi
}
trap cleanup EXIT

# Capture existing review note timestamp/oid so we detect whether the reviewer wrote a new note directly.
PREV_NOTE_OID="$(git -C "$REPO_ROOT" notes --ref=reviews list "$CANDIDATE_FULL" 2>/dev/null || true)"

# Share read-only GOMODCACHE + writable GOCACHE when Go is available so offline review sandboxes can compile cached deps.
if command -v go >/dev/null 2>&1; then
  export GOMODCACHE="${GOMODCACHE:-$(go env GOMODCACHE 2>/dev/null || true)}"
  export GOCACHE="${GOCACHE:-/tmp/nex-review-gocache}"
fi

# 2. Invoke isolated read-only reviewer CLI.
REVIEW_RC=0
if [[ -n "$REVIEWER_CMD" ]]; then
  bash -c "$REVIEWER_CMD" < "$PROMPT_FILE" > "$LAST_MSG_FILE" || REVIEW_RC=$?
else
  command -v codex >/dev/null 2>&1 || die "codex CLI not found in PATH"
  CODEX_ARGS=(exec --sandbox read-only --skip-git-repo-check -C "$WT_DIR" --output-last-message "$LAST_MSG_FILE")
  [[ -n "$MODEL" ]] && CODEX_ARGS+=("-m" "$MODEL")
  CODEX_ARGS+=("-")
  codex "${CODEX_ARGS[@]}" < "$PROMPT_FILE" || REVIEW_RC=$?
fi

# 3. Attach review report to refs/notes/reviews if the reviewer could not write .git/ directly.
NEW_NOTE_OID="$(git -C "$REPO_ROOT" notes --ref=reviews list "$CANDIDATE_FULL" 2>/dev/null || true)"
if [[ "$NEW_NOTE_OID" == "$PREV_NOTE_OID" ]]; then
  if [[ -s "$REPORT_FILE" ]]; then
    "$PREPARE_SCRIPT" --attach-review "$CANDIDATE_FULL" "$REPORT_FILE" >/dev/null
  elif [[ -s "$LAST_MSG_FILE" ]]; then
    "$PREPARE_SCRIPT" --attach-review "$CANDIDATE_FULL" "$LAST_MSG_FILE" >/dev/null
  else
    printf '=== Review Summary ===\n'
    printf 'REPO=%s\n' "$REPO_NAME"
    printf 'CANDIDATE_SHA=%s\n' "$CANDIDATE_FULL"
    printf 'CANDIDATE_SHORT=%s\n' "$CANDIDATE_SHORT"
    printf 'NOTE_REF=refs/notes/reviews\n'
    printf 'VERDICT=BLOCKED\n'
    printf 'REVIEWER_EXIT_CODE=%s\n' "$REVIEW_RC"
    exit 2
  fi
fi

# 4. Read back authoritative attached note and parse verdict fail-closed.
REPORT_TEXT="$(git -C "$REPO_ROOT" notes --ref=reviews show "$CANDIDATE_FULL")"
VERDICT="UNKNOWN"
if printf '%s\n' "$REPORT_TEXT" | grep -Eiq '(^|[[:space:]*#])verdict[*:[:space:]]+conditional[[:space:]_-]+accept\b'; then
  VERDICT="CONDITIONAL_ACCEPT"
elif printf '%s\n' "$REPORT_TEXT" | grep -Eiq '(^|[[:space:]*#])verdict[*:[:space:]]+reject\b'; then
  VERDICT="REJECT"
elif printf '%s\n' "$REPORT_TEXT" | grep -Eiq '(^|[[:space:]*#])verdict[*:[:space:]]+accept\b'; then
  VERDICT="ACCEPT"
elif printf '%s\n' "$REPORT_TEXT" | grep -Eiq '(^|[[:space:]*#])verdict[*:[:space:]]+blocked\b'; then
  VERDICT="BLOCKED"
fi

if [[ "$PRINT_REPORT" -eq 1 ]]; then
  printf '%s\n\n' "$REPORT_TEXT"
fi

printf '=== Review Summary ===\n'
printf 'REPO=%s\n' "$REPO_NAME"
printf 'CANDIDATE_SHA=%s\n' "$CANDIDATE_FULL"
printf 'CANDIDATE_SHORT=%s\n' "$CANDIDATE_SHORT"
printf 'NOTE_REF=refs/notes/reviews\n'
printf 'VERDICT=%s\n' "$VERDICT"
printf 'REVIEWER_EXIT_CODE=%s\n' "$REVIEW_RC"
printf 'READ_CMD=git notes --ref=reviews show %s\n' "$CANDIDATE_SHORT"
