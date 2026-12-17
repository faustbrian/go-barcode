# Contributing

## Before Editing

1. Read [`AGENTS.md`](AGENTS.md) and the affected package's documentation.
2. Run ordinary Go tests for the affected package before editing.
3. Inspect direct consumers when changing a public contract.
4. Preserve unrelated work and generated/corpus provenance.

## Changes

Keep commits focused and conventional. Update every affected changelog with
the behavior and migration impact. Public API changes require compatibility
evidence and documentation. Specification behavior requires a decision record,
fixture coverage, and interoperability evidence.

New direct dependencies and dependency updates must follow the
[dependency governance policy](AGENTS.md#dependencies-and-supply-chain). Package-local
update bots are forbidden; the root policy owns every module and action update.

Specification-backed changes must update the
[decision register](docs/specification-decisions.md) and follow the
[specification governance contract](AGENTS.md#design), update
the affected stable decision entries, and complete the Specification Decisions
section of the pull request template. An unresolved interpretation or stale
source pin is release-blocking; peer behavior cannot silently select policy.

Mutation testing is optional and local, not a required PR status.

Do not add machine-specific paths, bypass flags, or aggregate quality metrics
that hide a failing package.

## Verification

`scripts/check.sh` runs the same checks as CI: `go vet`, `go test -race`, the
glippy lint configured in `.glippy.toml`, govulncheck and gosec. Tool versions
are pinned in `tools/go.mod`, so the Go toolchain is the only prerequisite.
Run one step with `scripts/check.sh test` (or `vet`, `lint`, `vuln`, `gosec`).
`API_BASE=<commit> scripts/check.sh api` fails on incompatible API changes
since that commit; CI runs it against the pull request's base. An ordinary
standalone checkout is sufficient, without sibling repositories or goal
ledgers; pinned independent software readers and writers do not require
devices or hardware certification.

CI also runs `scripts/check-dependencies.sh`, `scripts/check-docs.sh`,
`scripts/check-conformance.sh` and a short fuzz smoke for each registered fuzz
target. Select the native fuzz target and package affected by your change for
longer local exploration:

```bash
go test ./imagedecode -run '^$' -fuzz '^FuzzDecodeBoundedImages$' -fuzztime=2s
```

For format, decoder or rendering changes, run the conformance and reciprocal
independent-reader/writer checks:

```bash
scripts/check-conformance.sh
go test ./... -run '^(TestDecodeIndependentWriters|TestSymbolsDecodeWithIndependentReaders)$' -count=1
```

Preserve pinned standard editions and the distinction between software profiles
and physical device certification. Report unavailable or failing checks
without claiming release readiness. CI/configuration-only changes do not
require a library release.

glippy accepts the existing findings recorded in `.glippy-baseline.json`; new
findings fail. Fix a finding, or suppress it inline with
`//glippy:ignore <rule> <reason>`. Regenerate the baseline after fixing
findings with:

```bash
GOWORK=off go tool -modfile=tools/go.mod glippy lint --config=.glippy.toml --generate-baseline=.glippy-baseline.json ./...
```

Secret scanning runs gitleaks with `.gitleaks.toml`. Reviewed false positives
go in `.gitleaksignore` as exact finding fingerprints.

## Adding A Module

Follow [repository structure policy](AGENTS.md#repository-structure). New modules
require an explicit purpose, ownership boundary, dependency review, full
quality gates, documentation, changelog, license, security policy and
compatibility plan.
