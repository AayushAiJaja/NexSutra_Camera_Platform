"""Run: python3 -B -m unittest -q test_invariants (from this folder)."""
import json
import tempfile
import unittest
from pathlib import Path

import invariants as inv

SRC = '''//go:build verification

package x

// "not a literal" in a comment
type Check struct {
	ID string `json:"id"`
}

func f(run R) {
	/* "nor this" */
	run.Expect("G1", "a refused claim leaves an audit record \\"quoted\\"", 'x')
}
'''


class Invariants(unittest.TestCase):
    def snap(self, src):
        with tempfile.TemporaryDirectory() as tmp:
            (Path(tmp) / "a.go").write_text(src)
            return inv.snapshot(tmp)

    def test_literals_and_comments(self):
        lits = self.snap(SRC)["a.go"]["literals"]
        self.assertIn('`json:"id"`', lits)
        self.assertIn('"G1"', lits)
        self.assertIn('"a refused claim leaves an audit record \\"quoted\\""', lits)
        self.assertNotIn('"not a literal"', lits)
        self.assertNotIn('"nor this"', lits)

    def test_formatting_and_renames_pass(self):
        after = SRC.replace("func f(run R)", "func expectAuditGap(scoreboard R)").replace("run.Expect", "scoreboard.Expect")
        after = after.replace("\tID string", "\tID     string")
        self.assertEqual(inv.compare(self.snap(SRC), self.snap(after)), [])

    def test_changes_are_caught(self):
        for old, new in [('"G1"', '"G01"'), ('`json:"id"`', '`json:"ID"`'), ("//go:build verification", "//go:build ignore"),
                         ("audit record", "audit entry")]:
            self.assertNotEqual(inv.compare(self.snap(SRC), self.snap(SRC.replace(old, new))), [], old)

    def test_check_lists(self):
        with tempfile.TemporaryDirectory() as tmp:
            a, b = Path(tmp) / "a.json", Path(tmp) / "b.json"
            rec = {"checks": [{"id": "D01", "action": "x", "expected": "y", "observed": "1"}]}
            a.write_text(json.dumps(rec))
            rec["checks"][0]["observed"] = "2"
            b.write_text(json.dumps(rec))
            self.assertEqual(inv.checks(a), inv.checks(b))
            rec["checks"][0]["expected"] = "z"
            b.write_text(json.dumps(rec))
            self.assertNotEqual(inv.checks(a), inv.checks(b))


if __name__ == "__main__":
    unittest.main()
