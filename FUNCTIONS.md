# Code map

- `internal/chat/message.go`: shared ID validation and strict `To:<ID>, message` parsing.
- `server/main.go`: connected-client registry, direct routing, heartbeat, HTTP and signal shutdown.
- `server/store.go`: storage interface, PostgreSQL schema initialization and inserts.
- `server/schema.sql`: users and messages tables.
- `server/database.go`: DATABASE_URL pool connection and connectivity check.
- `client/main.go`: client flags, single terminal scanner, network reader and bounded closure.
- `server/main_test.go`: HTTP/WebSocket integration tests with injected storage.
- `server/database_test.go`: opt-in real PostgreSQL connection and storage tests.
- `client/main_test.go`: unavailable server behavior.
- `internal/chat/message_test.go`: protocol validation.

`Remove-ChatDatabase.ps1` is an existing destructive cleanup helper; normal startup never calls it.
