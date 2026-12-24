# WebSocket Chat: Study Guide

This guide explains the current terminal chat application. Read it alongside the linked source files. Function names refer to our own functions, rather than every function imported from Go or a library.

## 1. What we built

Multiple terminal clients connect to one Go server. Each client chooses an ID. The server keeps track of connected IDs, saves accepted messages in PostgreSQL, and forwards them to the chosen recipient.

```text
user1 terminal                    Go server                 user2 terminal
To:user2, Hello!  ───────────────► validate recipient
                                 save in PostgreSQL
                                 forward ─────────────────► From: user1, Message - Hello!
                 ◄────────────── confirmation
```

Each client keeps one persistent WebSocket connection. Sending and receiving can happen independently over that same connection: this is full-duplex communication.

There is no fixed two-client limit in the application. The practical limit depends on resources such as memory, socket limits, and database capacity.

## 2. Files and responsibilities

| File | Responsibility |
| --- | --- |
| [client/main.go](client/main.go) | Terminal input, WebSocket connection, receiving, sending, and client shutdown. |
| [server/main.go](server/main.go) | Connection registry, HTTP upgrade, routing, heartbeat, and server shutdown. |
| [internal/chat/message.go](internal/chat/message.go) | Shared ID and message validation. |
| [server/database.go](server/database.go) | Opens and verifies the PostgreSQL connection pool. |
| [server/store.go](server/store.go) | Schema initialization, old-schema migration, user registration, and message inserts. |
| [server/schema.sql](server/schema.sql) | Defines the two active application tables and an index. |
| [compose.yaml](compose.yaml) | Runs PostgreSQL in Docker with persistent storage. |
| `*_test.go` files | Automated checks and test helpers. |

Recommended reading order: shared validation → database schema → storage → server → client → tests.

## 3. One message, step by step

Assume `user1` and `user2` are connected.

1. User1 types `To:user2, Hello!` and presses Enter.
2. The client scanner reads the line and sends it through the `lines` channel.
3. The client main loop calls `chat.ParseMessage` to validate it.
4. The client writes the original line as a WebSocket text message.
5. The server's `wsHandler` reads it and calls `route`.
6. `route` parses it again. The server must validate input even if our client already checked it.
7. The server looks up `user2` in its connected-client map.
8. The storage implementation inserts the sender, recipient, and body into PostgreSQL.
9. After the insert succeeds, the server sends `From: user1, Message - Hello!` to user2.
10. The server sends a confirmation to user1.
11. Each client's network reader prints the incoming text.

The sender ID comes from the registered connection, not from a sender field supplied inside the message.

## 4. Shared validation: every function

Source: [internal/chat/message.go](internal/chat/message.go).

### `ValidID(id string) bool`

Checks the ID against a compiled regular expression:

```text
^[a-zA-Z0-9][a-zA-Z0-9._@-]{0,63}$
```

- First character: a letter or digit.
- Remaining characters: letters, digits, dot, underscore, `@`, or hyphen.
- Total length: 1–64 characters.
- IDs are case sensitive.

Examples: `user1`, `alice@example.local`, and `user-2` are valid. `user 1` is invalid because it contains a space.

### `ParseMessage(line string) (string, string, error)`

Validates and splits an outgoing message.

1. Rejects input larger than `MaxMessage` or without the exact `To:` prefix.
2. Removes the prefix.
3. Splits at the first comma using `strings.Cut`.
4. Trims surrounding whitespace from the recipient and body.
5. Requires a valid recipient ID and a nonempty body.
6. Returns recipient, body, and error.

```go
to, body, err := chat.ParseMessage("To:user2, Hello, friend!")
// to: "user2"
// body: "Hello, friend!"
// err: nil
```

Only the first comma separates the recipient, so commas inside the message are preserved. Leading and trailing whitespace in the body is removed.

`MaxMessage = 64 * 1024` means 65,536 bytes. This limit applies to the outgoing text frame, including the addressing prefix.

## 5. PostgreSQL and Docker

Docker Compose runs PostgreSQL 17. The Go processes run on the host machine.

```text
Go server → 127.0.0.1:5433 → Docker port mapping → PostgreSQL:5432
```

The named `chat_data` volume stores PostgreSQL's files. Restarting the server or container does not delete those files. Deleting the volume does.

The Compose health check uses `pg_isready`. A healthy database container does not by itself mean the application tables have been created; the Go server initializes those tables.

### Active tables

| Table | Column | Meaning |
| --- | --- | --- |
| `users` | `id` | User-selected text ID; primary key. |
| `users` | `created_at` | Time the user record was first created. |
| `messages` | `id` | Automatically generated message primary key. |
| `messages` | `sender_id` | Foreign key to `users.id`. |
| `messages` | `recipient_id` | Foreign key to `users.id`. |
| `messages` | `body` | Nonempty message text. |
| `messages` | `created_at` | Time of insertion, unless explicitly supplied during migration. |

A primary key uniquely identifies a row. Foreign keys require sender and recipient IDs to exist in `users`.

The index on `(recipient_id, id)` supports efficient recipient-specific message queries. The application currently has no history command or offline replay.

The database holds persistent user records. The server map holds live connections. A user row can exist while that user is offline.

## 6. Database connection: every function

Source: [server/database.go](server/database.go).

### `connectDatabase(ctx context.Context) (*pgxpool.Pool, error)`

1. Reads `DATABASE_URL` from the environment.
2. Returns an error if it is missing.
3. Uses `pgxpool.New` to configure a connection pool.
4. Calls `Ping` to verify connectivity.
5. Closes the pool if the connectivity check fails.
6. Returns the usable pool on success.

A pool manages reusable database connections. Individual operations borrow connections rather than opening a fresh connection for every message.

The context supplies cancellation and timeout information. The server gives initial connection and schema setup a shared ten-second context.

## 7. Storage: types and every function

Source: [server/store.go](server/store.go).

### `chatStore` interface

```go
type chatStore interface {
    register(context.Context, string) error
    save(context.Context, string, string, string) error
}
```

The server needs only these two operations during messaging. PostgreSQL implements them in production; tests use an in-memory implementation.

### `postgresStore` type

Wraps the PostgreSQL connection pool. Its methods execute the actual SQL statements.

### `postgresStore.initialize(ctx)`

Begins a transaction, calls `initializeSchema`, and commits if it succeeds. A deferred rollback handles failure paths. After a successful commit, the deferred rollback has no effect.

A transaction makes the schema migration atomic: changes commit together or are rolled back together.

### `initializeSchema(ctx, tx)`

First acquires a transaction-scoped PostgreSQL advisory lock. Multiple server processes using this initialization code therefore serialize their migrations.

It checks whether the current schema's `messages` table has the legacy `chat_id` column.

**If the old column is absent:** executes the embedded schema SQL to create missing tables and the index.

**If the old column exists:**

1. Determines the current database schema.
2. Creates an archive schema, normally `public_pair_archive`.
3. Moves the old `messages` and `chats` tables into it.
4. Creates the new active `users` and `messages` tables.
5. Creates two synthetic users for every old chat.
6. Copies old message bodies and timestamps into the active table.

For chat 7, the synthetic IDs are `legacy-chat-7-user1` and `legacy-chat-7-user2`. The expression `3 - sender_number` calculates the other participant: sender 1 means recipient 2, and sender 2 means recipient 1.

The archive preserves the original records and chat metadata. New active message IDs are generated. An existing archive is not overwritten. If a migration statement fails, the surrounding transaction rolls back.

The `//go:embed schema.sql` directive includes the SQL text in the executable, so startup does not depend on locating a separate SQL file.

### `postgresStore.register(ctx, id)`

Executes:

```sql
INSERT INTO users(id) VALUES($1) ON CONFLICT DO NOTHING;
```

Creates a persistent user record if needed. Reconnecting with an existing ID does not create another row or update its original creation timestamp.

This does not authenticate the person using that ID.

### `postgresStore.save(ctx, from, to, body)`

Executes:

```sql
INSERT INTO messages(sender_id, recipient_id, body)
VALUES($1, $2, $3);
```

PostgreSQL supplies the generated ID and default timestamp. `$1`, `$2`, and `$3` are parameter placeholders: values are passed separately from SQL text.

## 8. Server: types and every function

Source: [server/main.go](server/main.go).

### `clientSession` type

Holds one WebSocket connection and a write mutex. Each connected client has its own instance.

### `chatServer` type

| Field | Role |
| --- | --- |
| `clients` | Maps connected user IDs to sessions. |
| `mu` | Protects the shared map and shutdown state. |
| `store` | Supplies storage operations through the interface. |
| `stopping` | Rejects new connections once shutdown starts. |
| `sessions` | WaitGroup tracking active connection handlers. |

Example registry:

```text
user1 → connection A
user2 → connection B
user3 → connection C
```

### `clientSession.send(message)`

Locks the session's write mutex, sets a five-second write deadline, and sends a WebSocket text message. It unlocks on return.

Several senders may target the same recipient. This mutex prevents their ordinary writes from running concurrently on that connection, as required by Gorilla WebSocket.

### `chatServer.wsHandler(w, r)`

Handles HTTP requests to `/ws` and owns the resulting connection's read loop.

1. Extracts `id` from the URL query.
2. Validates it; invalid IDs receive HTTP 400.
3. Checks shutdown state; shutdown receives HTTP 503.
4. Checks whether the ID is already connected; duplicates receive HTTP 409.
5. Registers the user in PostgreSQL with a five-second timeout.
6. Upgrades HTTP to WebSocket using Gorilla's default origin checks.
7. Adds the connection to the map and increments the session WaitGroup.
8. Sets the message size limit and read deadline.
9. Configures pong handling and starts heartbeat pings.
10. Sends the welcome notice.
11. Reads messages; text frames go to `route`, while other data-frame types receive an error notice.

On return, deferred cleanup stops heartbeat signaling, removes the map entry, closes the socket, and marks the session finished.

Registration happens before the upgrade. Consequently, a failed upgrade can leave a user row without a live connection; this is harmless to routing because the live map determines online status.

Anonymous functions inside `wsHandler`:

- **Cleanup function:** removes the ID and closes its connection.
- **Pong handler:** extends the read deadline to 60 seconds from the latest pong.
- **Heartbeat goroutine:** sends a ping every 20 seconds using `WriteControl`; it exits when `done` closes or a ping fails.

### `chatServer.route(ctx, from, sender, line)`

Parses a message, looks up the recipient, saves the message, then forwards it.

| Condition | Behavior |
| --- | --- |
| Malformed message | Reports a format error to the sender. |
| Recipient offline or unknown | Does not save or forward. |
| Database insert fails | Reports storage failure and does not forward. |
| Save succeeds but recipient write fails | Keeps the stored message and reports live delivery failure. |
| Save and write succeed | Sends confirmation to the sender. |

Database insertion has a five-second timeout. The map lock is released before database insertion and forwarding.

The recipient can disconnect after lookup. This is why a message can be saved successfully but fail live delivery.

### `chatServer.shutdown()`

1. Sets `stopping` under the map mutex.
2. Copies the connected sessions into a snapshot.
3. Sends each session a WebSocket going-away close frame.
4. Waits for connection handlers to finish.
5. After a two-second wait, forcibly closes remaining snapshot connections.
6. Waits for handler cleanup to finish.

The close-frame writes happen sequentially, each with a one-second deadline. The final WaitGroup wait has no separate timeout, so two seconds is not a strict bound on total shutdown time.

The anonymous waiting goroutine calls `sessions.Wait()` and closes a channel when all handlers have finished.

### Server `main()`

1. Creates a Ctrl+C-aware context using `signal.NotifyContext`.
2. Connects to PostgreSQL.
3. Initializes or migrates the schema.
4. Creates the chat server and HTTP router.
5. Registers `/ws` and starts listening on `127.0.0.1:8080` in a goroutine.
6. Waits for cancellation or an HTTP server error.
7. Calls WebSocket shutdown explicitly.
8. Calls HTTP shutdown with a five-second context.
9. Closes the database pool when returning normally.

The HTTP goroutine sends the result of `ListenAndServe` through a buffered channel.

`http.Server.Shutdown` does not close hijacked WebSocket connections. That is why WebSocket shutdown is a separate step.

## 9. Client: every function

Source: [client/main.go](client/main.go).

### Client `main()`

Reads `-id` and `-server` flags, creates the Ctrl+C context, and calls `run` with `os.Stdin` and `os.Stdout`.

```powershell
go run ./client -id user1
```

The server URL defaults to `ws://localhost:8080/ws`.

### `run(ctx, address, id, input, output)`

Owns the complete client session:

1. Validates the ID.
2. Adds the ID to the URL query, such as `/ws?id=user1`.
3. Connects with a five-second handshake timeout.
4. Configures the incoming message size limit.
5. Starts a network-reader goroutine.
6. Starts a single terminal-scanner goroutine.
7. Uses a `select` loop to react to typed lines, input completion, network failure, or cancellation.

Passing `io.Reader` and `io.Writer` arguments allows input and output to be injected rather than hardwired inside the session logic.

| Channel | What it communicates |
| --- | --- |
| `lines` | A scanned terminal line ready for processing. |
| `inputDone` | Scanner completion with EOF or an input error. |
| `done` | Network-reader or output failure. |

Anonymous functions inside `run`:

- **Network-reader goroutine:** reads frames and prints their contents. Gorilla also processes incoming control frames during reads, including replying to pings.
- **Scanner goroutine:** reads lines, applies a scanner size limit, and sends lines through `lines`. Cancellation can stop channel delivery, but cannot portably interrupt an already blocked stdin read.

The main select loop validates typed lines again before sending and uses a five-second write deadline. Expected normal/going-away close codes return without an error; unexpected receive errors are reported.

### Local `closeConnection()` function

Defined inside `run`, it sends a normal close frame containing `Goodbye`, then waits for network-reader completion for up to two seconds. The deferred socket close releases the connection afterward.

Used when Ctrl+C cancels the context or terminal input reaches EOF. A scanner error also attempts this closure before returning the error.

There is one stdin scanner per client process. There is no in-process reconnect loop. A blocked stdin read may remain until the process exits.

## 10. Concurrency concepts to understand

| Concept | How this app uses it |
| --- | --- |
| Goroutine | Runs terminal scanning, network reading, heartbeat, or HTTP serving independently. |
| Channel | Passes input, errors, or completion between goroutines. |
| `select` | Waits for whichever input, cancellation, failure, or timer event becomes ready. |
| Mutex | Protects a shared map or serializes writes to one connection. |
| WaitGroup | Tracks active server connection handlers during shutdown. |
| Context | Carries cancellation and deadlines into connection and database operations. |
| `defer` | Schedules cleanup for when the surrounding function returns. |
| Deadline | Limits how long a read or write may wait. |

Each WebSocket connection has one ordinary data reader. The server serializes ordinary data writes with a per-session mutex. Gorilla permits `WriteControl` and `Close` concurrently with other methods, which is why heartbeat and shutdown can use those operations.

The registry mutex and session mutex solve different problems. One protects shared routing state; the other protects writes to a particular socket.

## 11. Tests: every named function

| Function | File | Purpose |
| --- | --- | --- |
| `memoryStore.register` | `server/main_test.go` | Fake registration that succeeds without PostgreSQL. |
| `memoryStore.save` | `server/main_test.go` | Records messages under a mutex or simulates storage failure. |
| `connectClient` | `server/main_test.go` | Connects a test WebSocket and registers cleanup. |
| `expectMessage` | `server/main_test.go` | Reads with a deadline and compares exact text. |
| `send` | `server/main_test.go` | Writes a test text message. |
| `setup` | `server/main_test.go` | Creates an HTTP test server with injected in-memory storage. |
| `TestRoutingAndStorage` | `server/main_test.go` | Checks four clients, bursts, routing, stored content, invalid input, offline recipients, and simulated storage failure. |
| `TestHandshakeAndDuplicateID` | `server/main_test.go` | Checks invalid/missing IDs and an ID already connected. |
| `TestCloseReconnectAndShutdown` | `server/main_test.go` | Checks self messaging, a normal close, cleanup, and shutdown rejection. Despite its name, it does not currently test successful reconnection. |
| `TestDatabaseConnection` | `server/database_test.go` | Checks a real database connection and `SELECT 1`. |
| `TestLegacyMigration` | `server/database_test.go` | Builds an isolated old schema in a transaction, runs migration twice, verifies copied and archived data, and rolls the fixture back. |
| `TestPostgresStorage` | `server/database_test.go` | Registers a test ID twice, inserts and reads a real message, then deletes its test records. |
| `TestUnavailableServer` | `client/main_test.go` | Checks that connecting to an unavailable server returns an error. |
| `TestParseMessage` | `internal/chat/message_test.go` | Rejects malformed messages and checks a valid body containing commas. |

Database tests skip unless `TEST_DATABASE_URL` is set. The suite does not cover every failure path; for example, it does not currently exercise heartbeat timeout or a successful reconnect.

## 12. Commands for practice

From the project root, start PostgreSQL and the server:

```powershell
docker compose up -d --wait
$env:DATABASE_URL = 'postgres://chat:password123@127.0.0.1:5433/websocket_chat?sslmode=disable'
go run ./server
```

These credentials match Compose's local defaults. A previously initialized volume retains its original credentials.

Run each client command in its own terminal:

```powershell
go run ./client -id user1
```

```powershell
go run ./client -id user2
```

Type in user1's terminal:

```text
To:user2, Hello!
```

Inspect saved messages in another terminal:

```powershell
docker compose exec db psql -U chat -d websocket_chat -c "SELECT id, sender_id, recipient_id, body, created_at FROM messages ORDER BY id DESC LIMIT 20;"
```

Inspect registered users:

```powershell
docker compose exec db psql -U chat -d websocket_chat -c "SELECT * FROM users;"
```

Validation commands:

```powershell
gofmt -l client server internal
go build ./...
go vet ./...
go test ./...
go test -race ./...
```

Run real database tests in a terminal with DATABASE_URL configured:

```powershell
$env:TEST_DATABASE_URL = $env:DATABASE_URL
go test ./server -run 'TestDatabaseConnection|TestPostgresStorage|TestLegacyMigration' -v
```

The race detector requires a supported platform and C toolchain. These commands describe how to validate the project; their presence here is not a claim that all checks passed in the agent environment.

## 13. Current limitations and guarantees

- IDs are self-selected and unauthenticated. Anyone can reuse an ID after its previous connection leaves.
- Recipients must be online. There is no offline queue, inbox command, or history replay.
- A successful database insert happens before forwarding.
- Database storage and network delivery are separate operations, not one atomic transaction.
- A successful socket write does not prove the recipient read or displayed the message.
- Retrying a message can create duplicates; there is no deduplication or exactly-once delivery.
- The server registry is local to one process; multiple server instances do not share live routing state.
- Plain `ws://` and the supplied credentials are intended for local development. Remote deployment requires appropriate authentication, credentials, and TLS.

## 14. Review questions

1. Why does the server validate a message even though the client already validated it?
2. What is the difference between a user row and an entry in the connected-client map?
3. Why do we save before forwarding? What failure case still exists afterward?
4. Why does every session need its own write mutex?
5. What happens if two clients choose the same ID simultaneously?
6. What does `ON CONFLICT DO NOTHING` allow during reconnection?
7. Why do we split the outgoing text at only the first comma?
8. What is the purpose of the heartbeat, and how does a pong affect the read deadline?
9. Why does HTTP shutdown need separate WebSocket cleanup?
10. What can a context cancel, and why might stdin remain blocked anyway?
11. Why does a transaction help when migrating the old tables?
12. Why is a delivery confirmation different from a read receipt?

### Suggested exercises

1. Connect three clients and send several messages without waiting for replies.
2. Try an invalid message, an empty body, and a disconnected recipient. Inspect which messages appear in PostgreSQL.
3. Restart a client using the same ID and compare its `users.created_at` value.
4. Open two clients with the same ID and explain the HTTP 409 response using `wsHandler`.
5. Trace each statement of `route` while comparing it with the database and both terminals.
6. Read the tests and identify which shutdown and heartbeat scenarios still need coverage.
