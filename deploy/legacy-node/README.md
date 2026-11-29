# Legacy: the Node stack (five containers)

The v1 architecture: Node app, ClickHouse, Postgres, Valkey and an object store. Kept while the Go
binary replaces it; v2 (PRD tab 38) ships one binary. Use `deploy/compose.yaml` instead.
