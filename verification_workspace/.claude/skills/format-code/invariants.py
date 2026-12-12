"""Prove a formatting pass did not change what the verification code declares or records.

  snapshot <dir>            print the invariants of every .go file under <dir>, as JSON
  compare <before> <after>  compare two snapshots; exit 1 and list differences if any
  checks <a.json> <b.json>  compare the check lists (id, action, expected) of two record.json files

Invariants: every Go string literal (interpreted and raw, so check IDs, expected texts, fault names
and struct tags such as json:"id"), counted per file, and every //go:build line. Comments are ignored.
Identifier names, spacing and order may change; these may not, unless the change is listed and accepted.
"""
import json
import sys
from collections import Counter
from pathlib import Path


def literals(src):
    out, i, n = [], 0, len(src)
    while i < n:
        c = src[i]
        if src.startswith("//", i):
            j = src.find("\n", i)
            i = n if j < 0 else j
        elif src.startswith("/*", i):
            j = src.find("*/", i + 2)
            i = n if j < 0 else j + 2
        elif c == '"':
            j = i + 1
            while j < n and src[j] != '"':
                j += 2 if src[j] == "\\" else 1
            out.append(src[i:j + 1])
            i = j + 1
        elif c == "`":
            j = src.find("`", i + 1)
            j = n - 1 if j < 0 else j
            out.append(src[i:j + 1])
            i = j + 1
        elif c == "'":
            j = i + 1
            while j < n and src[j] != "'":
                j += 2 if src[j] == "\\" else 1
            i = j + 1
        else:
            i += 1
    return out


def snapshot(root):
    root = Path(root)
    files = {}
    for path in sorted(root.rglob("*.go")):
        src = path.read_text()
        builds = [l.strip() for l in src.splitlines() if l.startswith("//go:build")]
        files[str(path.relative_to(root))] = {"literals": dict(Counter(literals(src))), "build": builds}
    return files


def compare(a, b):
    diffs = []
    for name in sorted(set(a) | set(b)):
        if name not in a or name not in b:
            diffs.append(f"{name}: file {'added' if name in b else 'removed'}")
            continue
        if a[name]["build"] != b[name]["build"]:
            diffs.append(f"{name}: build lines {a[name]['build']} -> {b[name]['build']}")
        la, lb = Counter(a[name]["literals"]), Counter(b[name]["literals"])
        for lit in sorted((la - lb) + (lb - la)):
            diffs.append(f"{name}: literal {lit[:120]} count {la[lit]} -> {lb[lit]}")
    return diffs


def checks(path):
    record = json.loads(Path(path).read_text())
    return [(c.get("id"), c.get("action"), c.get("expected")) for c in record.get("checks", [])]


def main(argv):
    if len(argv) == 2 and argv[0] == "snapshot":
        print(json.dumps(snapshot(argv[1]), indent=1, sort_keys=True))
        return 0
    if len(argv) == 3 and argv[0] == "compare":
        diffs = compare(*(json.loads(Path(p).read_text()) for p in argv[1:]))
    elif len(argv) == 3 and argv[0] == "checks":
        a, b = checks(argv[1]), checks(argv[2])
        diffs = [] if a == b else [f"check list differs:\n  before {a}\n  after  {b}"]
    else:
        print(__doc__)
        return 2
    print("\n".join(diffs) if diffs else "unchanged")
    return 1 if diffs else 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
