# Ingest Eval Cases

These cases are manual Phase 8 fixtures for the session-ingest pipeline. Each
case uses the seeded `samples/veshren-inheritance` campaign as its starting
state and contains a `case.yaml` assertion file plus the `notes.md` session
input.

The sample campaign is intentionally small. Case labels should describe the
local test scene rather than imply a long campaign history.

Run all cases manually from the repo root:

```sh
go run ./cmd/threadkeep eval ingest
```

Run a single case:

```sh
go run ./cmd/threadkeep eval ingest eval/ingest/cases/new_moon_work
```

Write inspectable step outputs for Codex review:

```sh
go run ./cmd/threadkeep eval ingest --output-dir /tmp/threadkeep-eval eval/ingest/cases/new_moon_work
```

The harness uses the currently configured LLM provider/model from the active
campaign settings in the normal dev database, falling back to `threadkeep.json`
only when no campaign-level settings are saved. It creates a fresh temporary
SQLite database for each case, seeds it from the named fixture, runs the ingest
pipeline, and scores the normalized outputs against `case.yaml`. When
`--output-dir` is set, each case writes `mentions.json`, `resolution.json`,
`context.json`, `proposals.json`, `continuity.json`, raw LLM JSON files, the
input notes, and `report.json` under that directory.

Cases should prefer behavioral assertions over exact generated prose. Use
`proposals.max_create_entities` when a scene should not create low-value pages
for rumor markers or explicit DM-skip asides, and use `continuity.max_total`
when a case should catch noisy continuity output without depending on warning
wording.
