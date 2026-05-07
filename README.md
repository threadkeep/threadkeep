# Threadkeep

Threadkeep is a campaign wiki for long-running tabletop games. It keeps the DM in control while using LLMs for session bookkeeping: ingest notes, propose structured diffs, preserve provenance, and surface continuity issues before they become player-facing canon.

This repository is the open-source self-hosted product. The hosted service is planned as operational infrastructure around the same core product, not a separate feature-gated edition.

## Status

Early foundation. The product design lives in `~/Notes/threadkeep` for now, with `AGENTS.md` listing the current source documents and reading order.

## Development

```sh
make migrate
make dev
```

Then open `http://localhost:8080`.

Local configuration defaults to:

- `THREADKEEP_ADDR=:8080`
- `THREADKEEP_DB_PATH=data/threadkeep.db`
- `THREADKEEP_LLM_BASE_URL=http://127.0.0.1:1234`
- `THREADKEEP_LLM_MODEL=local-model`

You can also copy `threadkeep.example.json` to `threadkeep.json` and edit it. Environment variables override file values.

Useful local targets:

```sh
make test
make lint
make llm-smoke
```

Developer seed data can be loaded from the sample campaign:

```sh
THREADKEEP_DB_PATH=/tmp/threadkeep-veshren.db go run ./cmd/threadkeep dev seed samples/veshren-inheritance
```

## License

Threadkeep is licensed under AGPL-3.0-or-later.
