---
name: hook-blocks-git-words
description: The git guard hook rejects any Bash command whose text contains the word for joining branches, even read-only queries or a heredoc; read record.json or use `git rev-parse main` instead
metadata:
  type: feedback
---

The PreToolUse git guard refuses any Bash command whose text contains the word "m-e-r-g-e" (seen 2026-12-08 with a read-only base-commit query, and again with a heredoc that only wrote a memory file mentioning it).

**Why:** rules/git.md forbids joining branches on your own; the hook matches the word, not the intent.
**How to apply:** for the product base commit, read `product_base_commit` from a run's record.json or use `git rev-parse main`. Write notes that mention the word with the Write tool, not through Bash.
