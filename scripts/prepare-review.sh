#!/usr/bin/env bash
# Generic, model-agnostic helper to prepare an isolated detached Git worktree,
# save a NEAF-aligned independent review request prompt (to both a /tmp file
# and refs/notes/review-requests), and print a one-line instruction for any
# second LLM model or human reviewer. Review reports are stored locally in Git
# via refs/notes/reviews without mutating the candidate commit SHA or tree.
# (Read-only source/tree review is a procedural mandate; git worktree add
# --detach does not enforce OS read-only perms.)
#
# Usage:
#   scripts/prepare-review.sh <base-sha> <candidate-sha> [options]
#   scripts/prepare-review.sh --attach-review <candidate-sha> [file|-]
#   scripts/prepare-review.sh --show-review <candidate-sha>
#   scripts/prepare-review.sh --cleanup <worktree-path> [--force]
#
# Options:
#   --prev <sha>               Previously reviewed candidate SHA (prints incremental delta)
#   --spec <path>              Authoritative specification / contract / PR scope path
#   --risk <tier>              LOW | MEDIUM | HIGH (default: MEDIUM)
#   --dir <path>               Custom detached worktree path (default: /tmp/nex-review-<repo>-<short-sha>)
#   --print                    Also print the full generated prompt to stdout
#   --allow-dirty              Allow running when the current repo working tree has uncommitted changes
#   --attach-review <sha> [f]  Attach a review report file (default .report.md or stdin) to refs/notes/reviews
#   --show-review <sha>        Print the review stored in refs/notes/reviews for <sha> and exit
#   --cleanup <path> [--force] Remove a generated detached review worktree and sidecars (refuses dirty unless --force)
#   -h, --help                 Show this help text

set -euo pipefail

usage() {
  sed -n '2,26p' "$0" | sed 's/^# \{0,1\}//'
}

die() {
  printf 'ERROR: %s\n' "$*" >&2
  exit 1
}

repo_name_from_root() {
  basename "$1"
}

default_prefix() {
  local repo_name="$1"
  local short_sha="$2"
  printf '/tmp/nex-review-%s-%s' "$repo_name" "$short_sha"
}

cleanup_worktree() {
  local wt_path="$1"
  local force_remove="${2:-0}"
  [[ -n "$wt_path" ]] || die "--cleanup requires a worktree path"
  local repo_root repo_name dir_name base_name expected_prefix wt_real
  repo_root="$(git rev-parse --show-toplevel 2>/dev/null)" || die "Not inside a Git repository"
  repo_name="$(repo_name_from_root "$repo_root")"

  # Check directory/name identity against this repository's generated review paths.
  local check_path="$wt_path"
  if [[ -e "$wt_path" ]]; then
    wt_real="$(cd "$wt_path" && pwd -P)"
    check_path="$wt_real"
  else
    wt_real="$wt_path"
  fi
  dir_name="$(dirname "$check_path")"
  base_name="$(basename "$check_path")"
  if [[ ( "$dir_name" != "/tmp" && "$dir_name" != "/private/tmp" ) || ! "$base_name" =~ ^nex-review-${repo_name}-([0-9a-f]{7,40})$ ]]; then
    die "Refusing to clean up path that does not match a generated review worktree for '$repo_name': $wt_path"
  fi
  expected_prefix="${BASH_REMATCH[1]}"

  if [[ -e "$wt_real" ]]; then
    if ! git worktree list --porcelain | grep -Fqx "worktree $wt_real" && \
       ! git worktree list --porcelain | grep -Fqx "worktree $wt_path"; then
      die "Refusing to remove path not registered as a git worktree: $wt_path"
    fi
    if git -C "$wt_real" symbolic-ref -q HEAD >/dev/null 2>&1; then
      die "Refusing to remove non-detached worktree (expected detached review HEAD): $wt_real"
    fi
    local wt_head
    wt_head="$(git -C "$wt_real" rev-parse HEAD)"
    if [[ "$wt_head" != "${expected_prefix}"* ]]; then
      die "Refusing to remove worktree whose HEAD ($wt_head) does not match path SHA prefix ($expected_prefix)"
    fi
    if [[ "$force_remove" -eq 0 && -n "$(git -C "$wt_real" status --short)" ]]; then
      die "Refusing to remove dirty review worktree (pass --force to override): $wt_real"
    fi
    if [[ "$force_remove" -eq 1 ]]; then
      git worktree remove --force "$wt_real"
    else
      git worktree remove "$wt_real"
    fi
    printf 'Removed review worktree: %s\n' "$wt_real"
  else
    printf 'Worktree path does not exist (matched generated review prefix for %s): %s\n' "$repo_name" "$wt_path" >&2
  fi
  for suffix in ".prompt.md" ".report.md"; do
    local sidecar="${wt_path}${suffix}"
    local sidecar_real="${wt_real}${suffix}"
    if [[ -f "$sidecar_real" ]]; then
      rm -f "$sidecar_real"
      printf 'Removed: %s\n' "$sidecar_real"
    elif [[ -f "$sidecar" ]]; then
      rm -f "$sidecar"
      printf 'Removed: %s\n' "$sidecar"
    fi
  done
}

if [[ $# -eq 0 ]]; then
  usage >&2
  exit 1
fi

if [[ "$1" == "-h" || "$1" == "--help" ]]; then
  usage
  exit 0
fi

if [[ "$1" == "--attach-review" ]]; then
  [[ $# -ge 2 && $# -le 3 ]] || die "Usage: scripts/prepare-review.sh --attach-review <candidate-sha> [file|-]"
  REPO_ROOT="$(git rev-parse --show-toplevel 2>/dev/null)" || die "Not inside a Git repository"
  REPO_NAME="$(repo_name_from_root "$REPO_ROOT")"
  ATT_FULL="$(git rev-parse --verify "${2}^{commit}" 2>/dev/null)" || die "Invalid commit ref: $2"
  ATT_SHORT="${ATT_FULL:0:7}"
  DEFAULT_REPORT="$(default_prefix "$REPO_NAME" "$ATT_SHORT").report.md"
  REPORT_SRC="${3:-$DEFAULT_REPORT}"
  if [[ "$REPORT_SRC" == "-" ]]; then
    git -C "$REPO_ROOT" notes --ref=reviews add -f -F - "$ATT_FULL"
  else
    [[ -f "$REPORT_SRC" ]] || die "Report file not found: $REPORT_SRC"
    git -C "$REPO_ROOT" notes --ref=reviews add -f -F "$REPORT_SRC" "$ATT_FULL"
  fi
  printf 'Attached review note to refs/notes/reviews on %s\n' "$ATT_FULL"
  exit 0
fi

if [[ "$1" == "--show-review" ]]; then
  [[ $# -eq 2 ]] || die "--show-review expects exactly one commit SHA/ref"
  REPO_ROOT="$(git rev-parse --show-toplevel 2>/dev/null)" || die "Not inside a Git repository"
  REPO_NAME="$(repo_name_from_root "$REPO_ROOT")"
  SHOW_FULL="$(git rev-parse --verify "${2}^{commit}" 2>/dev/null)" || die "Invalid commit ref: $2"
  SHOW_SHORT="${SHOW_FULL:0:7}"
  if git -C "$REPO_ROOT" notes --ref=reviews show "$SHOW_FULL" 2>/dev/null; then
    exit 0
  fi
  FALLBACK_REPORT="$(default_prefix "$REPO_NAME" "$SHOW_SHORT").report.md"
  if [[ -f "$FALLBACK_REPORT" ]]; then
    printf 'INFO: No note in refs/notes/reviews for %s, but found pending report: %s\n' "$SHOW_FULL" "$FALLBACK_REPORT" >&2
    printf 'INFO: Attach it with: scripts/prepare-review.sh --attach-review %s "%s"\n' "$SHOW_SHORT" "$FALLBACK_REPORT" >&2
    cat "$FALLBACK_REPORT"
    exit 0
  fi
  die "No review note found in refs/notes/reviews for $SHOW_FULL"
fi

if [[ "$1" == "--cleanup" ]]; then
  shift
  [[ $# -ge 1 && $# -le 2 ]] || die "Usage: scripts/prepare-review.sh --cleanup <worktree-path> [--force]"
  WT_TARGET="$1"
  FORCE_CLEAN=0
  if [[ $# -eq 2 ]]; then
    [[ "$2" == "--force" ]] || die "Unknown --cleanup option: $2"
    FORCE_CLEAN=1
  fi
  cleanup_worktree "$WT_TARGET" "$FORCE_CLEAN"
  exit 0
fi

[[ $# -ge 2 ]] || die "Usage: scripts/prepare-review.sh <base-sha> <candidate-sha> [options]"

BASE_REF="$1"
CANDIDATE_REF="$2"
shift 2

PREV_REF=""
SPEC_PATH=""
RISK_TIER="MEDIUM"
WT_DIR=""
PRINT_FULL=0
ALLOW_DIRTY=0

while [[ $# -gt 0 ]]; do
  case "$1" in
    --prev)
      [[ $# -ge 2 ]] || die "--prev requires a commit SHA/ref"
      PREV_REF="$2"
      shift 2
      ;;
    --spec)
      [[ $# -ge 2 ]] || die "--spec requires a file path"
      SPEC_PATH="$2"
      shift 2
      ;;
    --risk)
      [[ $# -ge 2 ]] || die "--risk requires LOW, MEDIUM, or HIGH"
      RISK_TIER="$2"
      shift 2
      ;;
    --dir)
      [[ $# -ge 2 ]] || die "--dir requires a directory path"
      WT_DIR="$2"
      shift 2
      ;;
    --print)
      PRINT_FULL=1
      shift
      ;;
    --allow-dirty)
      ALLOW_DIRTY=1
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

case "$RISK_TIER" in
  LOW|MEDIUM|HIGH) ;;
  *) die "Invalid --risk value '$RISK_TIER' (expected LOW, MEDIUM, or HIGH)" ;;
esac

# Ensure we are inside a git repository.
REPO_ROOT="$(git rev-parse --show-toplevel 2>/dev/null)" || die "Not inside a Git repository"
REPO_NAME="$(repo_name_from_root "$REPO_ROOT")"

# Guard against reviewing from a dirty working tree unintentionally.
if [[ "$ALLOW_DIRTY" -eq 0 ]]; then
  if [[ -n "$(git status --porcelain --untracked-files=no)" ]]; then
    die "Current working tree has uncommitted tracked changes. Commit/stash first or pass --allow-dirty."
  fi
fi

# Resolve immutable 40-char commit SHAs.
BASE_FULL="$(git rev-parse --verify "${BASE_REF}^{commit}" 2>/dev/null)" || die "Invalid base commit ref: $BASE_REF"
CANDIDATE_FULL="$(git rev-parse --verify "${CANDIDATE_REF}^{commit}" 2>/dev/null)" || die "Invalid candidate commit ref: $CANDIDATE_REF"

if [[ "$BASE_FULL" == "$CANDIDATE_FULL" ]]; then
  die "Base and candidate resolve to the same commit ($CANDIDATE_FULL); nothing to review."
fi

PREV_FULL=""
if [[ -n "$PREV_REF" ]]; then
  PREV_FULL="$(git rev-parse --verify "${PREV_REF}^{commit}" 2>/dev/null)" || die "Invalid --prev commit ref: $PREV_REF"
fi

CANDIDATE_SHORT="${CANDIDATE_FULL:0:7}"
if [[ -z "$WT_DIR" ]]; then
  WT_DIR="$(default_prefix "$REPO_NAME" "$CANDIDATE_SHORT")"
fi

# Create or reuse detached review worktree safely.
if [[ -e "$WT_DIR" ]]; then
  WT_REAL="$(cd "$WT_DIR" && pwd -P)"
  if git worktree list --porcelain | grep -Fqx "worktree $WT_REAL"; then
    EXISTING_HEAD="$(git -C "$WT_REAL" rev-parse HEAD)"
    EXISTING_STATUS="$(git -C "$WT_REAL" status --short)"
    if [[ "$EXISTING_HEAD" != "$CANDIDATE_FULL" || -n "$EXISTING_STATUS" ]]; then
      die "Existing worktree at $WT_REAL is dirty or at a different SHA ($EXISTING_HEAD). Run: $0 --cleanup $WT_REAL"
    fi
    WT_DIR="$WT_REAL"
  else
    die "Target path already exists and is not a registered git worktree: $WT_DIR"
  fi
else
  git worktree add --detach "$WT_DIR" "$CANDIDATE_FULL" >/dev/null
  WT_DIR="$(cd "$WT_DIR" && pwd -P)"
fi

PROMPT_FILE="${WT_DIR}.prompt.md"
REPORT_FILE="${WT_DIR}.report.md"

# Verify exact HEAD and clean state inside the detached worktree.
WT_HEAD="$(git -C "$WT_DIR" rev-parse HEAD)"
[[ "$WT_HEAD" == "$CANDIDATE_FULL" ]] || die "Worktree HEAD mismatch: got $WT_HEAD, want $CANDIDATE_FULL"
WT_STATUS="$(git -C "$WT_DIR" status --short)"
[[ -z "$WT_STATUS" ]] || die "Detached worktree is not clean: $WT_DIR"

# Collect read-only NEAF & diff metadata.
NEAF_SHA="NOT_PRESENT"
if [[ -d "$REPO_ROOT/.neaf/neaf/.git" || -f "$REPO_ROOT/.neaf/neaf/.git" ]]; then
  NEAF_SHA="$(git -C "$REPO_ROOT/.neaf/neaf" rev-parse --short HEAD 2>/dev/null || echo 'UNINITIALIZED')"
fi

DIFF_STAT="$(git -C "$WT_DIR" diff --stat "${BASE_FULL}..${CANDIDATE_FULL}")"
CHANGED_FILES="$(git -C "$WT_DIR" diff --name-only "${BASE_FULL}..${CANDIDATE_FULL}")"

PREV_SECTION=""
if [[ -n "$PREV_FULL" ]]; then
  PREV_STAT="$(git -C "$WT_DIR" diff --stat "${PREV_FULL}..${CANDIDATE_FULL}")"
  PREV_SECTION="$(cat <<EOF

Incremental delta since previous reviewed commit:
- Previous reviewed SHA: ${PREV_FULL}
- Incremental diff command: git -C "${WT_DIR}" diff ${PREV_FULL}..${CANDIDATE_FULL}
- Incremental stat:
${PREV_STAT}
EOF
)"
fi

# Print flagged sensitive/boundary paths if present.
BOUNDARY_NOTES=""
for prefix in "migrations/" ".neaf/" ".agent_kits/" ".github/workflows/"; do
  if printf '%s\n' "$CHANGED_FILES" | grep -q "^${prefix}"; then
    BOUNDARY_NOTES="${BOUNDARY_NOTES}- Touches boundary path: ${prefix}"$'\n'
  fi
done
if [[ -z "$BOUNDARY_NOTES" ]]; then
  BOUNDARY_NOTES="- None of migrations/, .neaf/, .agent_kits/, .github/workflows/ modified."
fi

SPEC_LINE="${SPEC_PATH:-NOT_SPECIFIED (inspect repo docs/PR scope directly)}"

cat > "$PROMPT_FILE" <<EOF
You are an independent, strictly READ-ONLY reviewer (builder != reviewer).
Do NOT modify source/test files, create commits, push branches, merge, or approve on behalf of the human owner.
The ONLY permitted local Git write is attaching your review report via \`git notes --ref=reviews\` on the exact reviewed commit SHA (never modifying the branch or candidate SHA).

=== Review Subject ===
- Repository: ${REPO_NAME}
- Detached review worktree: ${WT_DIR} (procedural read-only mandate; writable on disk)
- Primary repo root (for pinned submodules not checked out in worktree): ${REPO_ROOT}
- Base SHA: ${BASE_FULL}
- Expected Candidate SHA: ${CANDIDATE_FULL}
- NEAF Pin: ${NEAF_SHA}
- Risk Tier: ${RISK_TIER}
- Spec / Contract: ${SPEC_LINE}
${PREV_SECTION}

=== Diff Summary (${BASE_FULL:0:7}..${CANDIDATE_SHORT}) ===
${DIFF_STAT}

=== Boundary Path Check ===
${BOUNDARY_NOTES}

=== Mandatory Context (Read Directly) ===
Read applicable governance files if present (submodules such as .neaf/neaf may
only be populated under the primary repo root rather than the detached worktree):
- ${REPO_ROOT}/.neaf/neaf/AGENTS.md
- ${REPO_ROOT}/.neaf/neaf/templates/evidence-report.md
- ${WT_DIR}/AGENTS.md
- ${WT_DIR}/.agents/project-context.md

=== Required Review Procedure ===
1. Verify exact state first:
   - git -C "${WT_DIR}" rev-parse HEAD   # MUST equal ${CANDIDATE_FULL}
   - git -C "${WT_DIR}" status --short   # MUST be empty
2. Inspect the real Git diff and source files directly:
   - git -C "${WT_DIR}" diff ${BASE_FULL}..${CANDIDATE_FULL}
   Do NOT trust any builder prose summary without verifying it in code/tests.
3. Evaluate for:
   - Correctness, concurrency/race bugs, security defects, and secret/credential leaks
   - Broken invariants, unapproved scope drift, or unintended changes to migrations/contracts
   - False-positive tests (discarded errors, invalid fixtures, weak assertions, unverified cleanup)
   - Missing or skipped live/integration verification evidence
4. Produce a NEAF-aligned review report:
   - Verdict: ACCEPT | CONDITIONAL ACCEPT | REJECT
   - Verified HEAD SHA
   - Findings table: ID | Severity | file:line | Issue | Required Fix / Proof
   - Checks actually executed vs unrun, strictly labeled: PASS | FAIL | INCONCLUSIVE | NOT_RUN
   - Explicit distinction between candidate regressions, pre-existing baseline failures, and environment limits
   - Items requiring explicit human owner decision and residual risks (no pilot/production claims from synthetic tests)

=== Save Review Output (Fallback Chain — Do NOT Bypass Sandbox Restrictions) ===
1. First choice — attach directly to local Git (refs/notes/reviews):
     git -C "${REPO_ROOT}" notes --ref=reviews add -f -F - ${CANDIDATE_FULL} <<'REVIEW_EOF'
     <paste your complete review report here>
     REVIEW_EOF
2. Second choice (if sandbox blocks writing "${REPO_ROOT}/.git") — write the report file and note \`NOTE_WRITE_BLOCKED\`:
     ${REPORT_FILE}
3. Third choice (if sandbox also blocks writing /tmp) — print the full report to stdout and note \`NOTE_WRITE_BLOCKED\`.
Do NOT edit any source, test, or tracked repository files.

=== Operator Read-Back & Cleanup ===
- Read review (note or pending .report.md): scripts/prepare-review.sh --show-review ${CANDIDATE_FULL}
- Attach pending .report.md to git notes:   scripts/prepare-review.sh --attach-review ${CANDIDATE_SHORT} "${REPORT_FILE}"
- Clean up after review (operator only):     scripts/prepare-review.sh --cleanup "${WT_DIR}"
EOF

# Store the exact prompt in refs/notes/review-requests without touching HEAD or tree.
git -C "$REPO_ROOT" notes --ref=review-requests add -f -F "$PROMPT_FILE" "$CANDIDATE_FULL"

if [[ "$PRINT_FULL" -eq 1 ]]; then
  cat "$PROMPT_FILE"
  printf '\n'
fi

cat <<EOF
Review prepared cleanly (exact HEAD verified, zero tree changes):
  Worktree:       ${WT_DIR}
  Prompt file:    ${PROMPT_FILE}
  Request note:   refs/notes/review-requests -> ${CANDIDATE_SHORT}

Send this one-line prompt to your second LLM:
  Perform the independent review in ${PROMPT_FILE}

When finished:
  Read review:    scripts/prepare-review.sh --show-review ${CANDIDATE_SHORT}
  Attach (if needed): scripts/prepare-review.sh --attach-review ${CANDIDATE_SHORT}
  Cleanup:        scripts/prepare-review.sh --cleanup "${WT_DIR}"
EOF
