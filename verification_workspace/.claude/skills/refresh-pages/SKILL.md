---
name: refresh-pages
description: Regenerate the owner's private pages (plan and contracts) after the plan, spec or audit changes.
---

# Refresh the pages

Paths are relative to `verification_workspace/`; `../` is the repository root; `../../nexsutra_verification/` is the earlier worktree (branch `test/verification-infra`).

1. `python3 -B tools/plan_view.py` and `python3 -B tools/contracts_view.py`. They write to `verification_htmls/` by default.
2. The pages are private: never commit, push, publish or share them. Read `verification_htmls/README.md` before adding or changing a page.
3. Only when the owner asks for it (it runs the Level 0 test 20 times): `python3 -B tools/level0_view.py` writes `verification_htmls/level0-tests.html` from the hand-written template `tools/level0_view.html`. Its runs go to a temporary folder that is deleted: they are never evidence. If the Level 0 leaves or controls change, it refuses to run until the template's scenes are updated.
4. After changing a generator, check the page headless (it loads, no console errors, links resolve), with the Playwright environment in `~/.local/share/techmind-verify/`.
