# Terminal direct messaging

Run any practical number of clients against one server (subject to OS, memory and database limits). Each client chooses a reusable ID, such as `user1` or `alice@example.local`. IDs are case sensitive, 1–64 characters, starting with a letter or digit and containing letters, digits, `.`, `_`, `@`, or `-`. Only one live connection may use an ID.

This is a local educational demo. IDs are self asserted, without authentication: anyone can reuse a disconnected ID. Use loopback locally; remote deployment requires authentication and TLS (`wss://`).

## Start PostgreSQL

Install/start Docker Desktop, then from the repository root:

```powershell
docker compose up -d --wait
$env:DATABASE_URL = 'postgres://chat:password123@127.0.0.1:5433/websocket_chat?sslmode=disable'
go run ./server
```

The example matches the local credentials in `compose.yaml`. Change them before initializing a new deployment. An existing volume retains its original password even when Compose changes. Docker must be available on PATH. The server requires PostgreSQL; it fails startup explicitly if connection or schema setup fails.

The server applies `server/schema.sql` at startup and creates exactly two application tables in a fresh database:

- `users`: stable text ID and creation timestamp.
- `messages`: generated message ID, sender and recipient foreign keys, message body and creation timestamp.

If an earlier `messages` table contains `chat_id`, startup migrates it in one transaction. The original `chats` and `messages` tables (including chat timestamps) are preserved in `public_pair_archive` for the default public schema. Active tables become `users` and `messages`. Old participants receive synthetic IDs such as `legacy-chat-7-user1` and `legacy-chat-7-user2`, since old data did not record real identities. Message bodies and timestamps are copied; new message IDs are generated. A failed migration rolls back all changes. An existing archive is never overwritten. PostgreSQL storage persists in the Compose `chat_data` volume. Stop without deleting data with `docker compose stop`.

Inspect tables and saved messages:

```powershell
docker compose exec db psql -U chat -d websocket_chat -c '\dt'
docker compose exec db psql -U chat -d websocket_chat -c 'SELECT * FROM users;'
docker compose exec db psql -U chat -d websocket_chat -c 'SELECT sender_id, recipient_id, body, created_at FROM messages ORDER BY id;'
```

## Start clients

Open separate terminals:

```powershell
go run ./client -id user1
go run ./client -id user2
go run ./client -id user3
```

Each command runs in its own terminal. Type the recipient on every line:

```text
To:user2, Hello!
To:user3, Another message, with commas.
```

The recipient sees:

```text
From: user1, Message - Hello!
```

Only `To:<ID>, <message>` is accepted for outgoing messages. Empty bodies and malformed IDs are rejected by both client and server. Message frames are limited to 64 KiB. Status/error messages begin with `Server:`. Messages can flow independently without waiting for a reply. Self messaging is supported.

Recipients must be online. Unknown/offline recipients are rejected without saving. Messages are saved before live forwarding; storage failure prevents forwarding. If delivery fails after storage, the sender is told the message was saved but delivery failed. A successful send means a socket write succeeded, not that the recipient read the message. There is no offline replay, history command, retry or exactly once delivery guarantee.

## Architecture and shutdown

The server owns a synchronized ID-to-connection registry and never reads stdin. Each connection has one data reader and serialized data writes with five-second deadlines. Control pings run every 20 seconds; pongs extend a 60-second read deadline. PostgreSQL operations have five-second timeouts. Normal disconnection removes only that client; other clients keep chatting. IDs can be reused after cleanup.

Each client owns one stdin scanner and one network reader. Ctrl+C or EOF sends a normal close frame and waits up to two seconds for the peer. A scanner blocked on stdin cannot be cancelled portably; it exits with the process. There is no in-process reconnect loop or second scanner.

Server Ctrl+C rejects new connections, closes active WebSockets with a bounded handshake wait, and shuts down HTTP with a five-second context. The server binds `127.0.0.1:8080`; clients default to `ws://localhost:8080/ws`. Override the client URL with `-server`.

## Validation

```powershell
gofmt -l client server internal
go build ./...
go vet ./...
go test ./...
go test -race ./...
$env:TEST_DATABASE_URL = $env:DATABASE_URL
go test ./server -run 'TestDatabaseConnection|TestPostgresStorage' -v
```

Database tests skip without TEST_DATABASE_URL. The storage test initializes the schema, checks actual inserts, and deletes only its own test records. The race detector requires a C toolchain. Automated tests cover multiple-client routing, bursts, exact message format, persistence before delivery, failures, duplicate IDs, close frames, and shutdown. Manually verify terminal messaging and Ctrl+C in separate terminals as well.

