---
description: Propose the next leaf to work on, by the goal-tree order
---

Run `python3 -B tools/state.py goals ready` and show its output; use `goals show <id>` and spec section 10.2 for detail. Propose the next leaf (or the two it marks as a possible parallel pair, after checking they share no files, ports, database or live state) by rules `goal-tree.md`. For each: ID, the one input and expected outcome, its tag, what must be fetched or written, the worker you would use. Ask before starting. $ARGUMENTS
