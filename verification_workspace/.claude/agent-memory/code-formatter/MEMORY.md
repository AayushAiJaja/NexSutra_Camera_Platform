# code-formatter memory

Seeded 2026-12-08 from the earlier verification code on `test/verification-infra`.

- The earlier code (30 Go files under `verification/`) was already `gofmt`-clean on 2026-12-08. Most gains are in names, structure and comments, not layout.
- Checks are declared through the shared core (`run.Expect(id, action, expected, cases...)`, `run.Observe(id, observed)`) and often through tables. The IDs (M01, O04, D17, G1, …) are aliases of the spec's leaf IDs. Never rename them.
- `core/scoreboard.go` defines the record fields (`json:"id"`, `action`, `expected`, `observed`, `result`, `reason`, `cleared_at`). The roll-up and the status tool read them. Never touch them.
- All verification code carries `//go:build verification`.
- Mutation reviews found checks that asserted too little (D02, D12, D16). Do not "simplify" an assertion into something weaker; if an assertion looks redundant, leave it and say so.
- Tools available: `gofmt` (Homebrew Go 1.25), `go vet`. Not available: goimports, staticcheck, golangci-lint, ruff, black. Do not install them.
- Use `TMPDIR=$(cd "$TMPDIR" && pwd -P)` for Go tests, and one run at a time.
