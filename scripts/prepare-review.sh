#!/usr/bin/env bash
# Generic, model-agnostic helper to prepare an isolated detached Git worktree
# and print a NEAF-aligned independent review prompt ready to paste into any
# second LLM model or human reviewer. Reviews are stored locally in Git via
# refs/notes/reviews without mutating the candidate commit SHA or working tree.
# (Read-only source/tree review is a procedural mandate; git worktree add
# --detach does not enforce OS read-only perms.)
#
# Usage:
#   scripts/prepare-review.sh <base-sha> <candidate-sha> [options]
#   scripts/prepare-review.sh --show-review <candidate-sha>
#   scripts/prepare-review.sh --cleanup <worktree-path>
#
# Options:
#   --prev <sha>          Previously reviewed candidate SHA (prints incremental delta)
#   --spec <path>         Authoritative specification / contract / PR scope path
#   --risk <tier>         LOW | MEDIUM | HIGH (default: MEDIUM)
#   --dir <path>          Custom detached worktree path (default: /tmp/nex-review-<repo>-<short-sha>)
#   --allow-dirty         Allow running when the current repo working tree has uncommitted changes
#   --show-review <sha>   Print the review stored in refs/notes/reviews for <sha> and exit
#   --cleanup <path>      Remove a previously created detached review worktree and exit
#   -h, --help            Show this help text

set -euo pipefail

usage() {
  sed -n '2,22p' "$0" | sed 's/^# \{0,1\}//'
}

die() {
  printf 'ERROR: %s\n' "$*" >&2
  exit 1
}

cleanup_worktree() {
  local wt_path="$1"
  [[ -n "$wt_path" ]] || die "--cleanup requires a worktree path"
  if [[ ! -e "$wt_path" ]]; then
    printf 'Worktree path does not exist: %s\n' "$wt_path" >&2
    exit 0
  fi
  local wt_real
  wt_real="$(cd "$wt_path" && pwd -P)"
  if ! git worktree list --porcelain | grep -Fqx "worktree $wt_real" && \
     ! git worktree list --porcelain | grep -Fqx "worktree $wt_path"; then
    die "Refusing to remove path not registered as a git worktree: $wt_path"
  fi
  git worktree remove --force "$wt_real"
  printf 'Removed review worktree: %s\n' "$wt_real"
}

if [[ $# -eq 0 ]]; then
  usage >&2
  exit 1
fi

if [[ "$1" == "-h" || "$1" == "--help" ]]; then
  usage
  exit 0
fi

if [[ "$1" == "--show-review" ]]; then
  [[ $# -eq 2 ]] || die "--show-review expects exactly one commit SHA/ref"
  SHOW_FULL="$(git rev-parse --verify "${2}^{commit}" 2>/dev/null)" || die "Invalid commit ref: $2"
  if ! git notes --ref=reviews show "$SHOW_FULL"; then
    die "No review note found in refs/notes/reviews for $SHOW_FULL"
  fi
  exit 0
fi

if [[ "$1" == "--cleanup" ]]; then
  [[ $# -eq 2 ]] || die "--cleanup expects exactly one worktree path"
  cleanup_worktree "$2"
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
REPO_NAME="$(basename "$REPO_ROOT")"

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
  WT_DIR="/tmp/nex-review-${REPO_NAME}-${CANDIDATE_SHORT}"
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

cat <<EOF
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

=== Save Review Directly to Local Git (refs/notes/reviews) ===
Attach your complete review report to the exact reviewed commit SHA so the
builder agent and operator can read it directly from Git without changing HEAD:

  git -C "${REPO_ROOT}" notes --ref=reviews add -f -F - ${CANDIDATE_FULL} <<'REVIEW_EOF'
  <paste your complete review report here>
  REVIEW_EOF

Fallback: if your sandbox cannot write to "${REPO_ROOT}/.git", print the full
review report to stdout and note \`NOTE_WRITE_BLOCKED\`. Do NOT edit any files.

=== Read Review Back From Local Git (Builder / Operator) ===
scripts/prepare-review.sh --show-review ${CANDIDATE_FULL}

=== Cleanup When Review Completes (Run By Operator, Not Sandboxed Reviewer) ===
scripts/prepare-review.sh --cleanup "${WT_DIR}"
EOF
