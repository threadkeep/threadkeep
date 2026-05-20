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

- `addr=:8080`
- `db_path=data/threadkeep.db`
- `auth.username=admin`
- `auth.password=threadkeep`
- `auth.cookie_secret=threadkeep-dev-cookie-secret-change-me`
- `llm.provider=openai_compatible`
- LLM endpoint, key, and model values are blank until configured.

You can copy `threadkeep.example.json` to `threadkeep.json` and edit it. Set
`THREADKEEP_CONFIG` only if you want to load a config file from a different
path.

For any non-local install, change the default auth password and cookie secret
before exposing the server.

Useful local targets:

```sh
make test
make lint
make stop
make llm-smoke
make backlinks
make search-index
make templ
make templ-watch
```

`make templ` regenerates `internal/web/views_templ.go` from `internal/web/views.templ`. Run it after editing any `.templ` file. `make templ-watch` runs the generator in watch mode for iterative UI work. Both invoke the pinned `templ` version via `go run` so no separate install is required.

`make stop` stops the process listening on the configured server port. It uses
`threadkeep.json` or `THREADKEEP_CONFIG` like the server does. To stop a
different port directly, run `make stop ADDR=8081`.

`make llm-smoke` uses saved Model Provider settings when present, otherwise
falls back to `threadkeep.json`. It checks the OpenAI-compatible `/v1/models`
and `/v1/chat/completions` endpoints, and checks `/v1/embeddings` only when an
embedding model is configured.

`make backlinks` rebuilds the explicit wikilink backlink index for the current
database.

`make search-index` rebuilds the SQLite FTS entity search index for the current
database.

Developer seed data can be loaded from the sample campaign:

```sh
go run ./cmd/threadkeep dev seed samples/veshren-inheritance
```

## License

Threadkeep is licensed under AGPL-3.0-or-later.
