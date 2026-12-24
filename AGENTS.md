Project overview
This is a small educational Go project implementing a terminal-based WebSocket client and server using github.com/gorilla/websocket. Its goal is to demonstrate persistent, full-duplex communication, concurrency, and reliable connection lifecycle management. Prefer understandable code over unnecessary abstraction.
Repository structure
.
├── client/main.go
├── server/main.go
├── internal/chat/connection.go
├── go.mod
├── go.sum
├── README.md
└── AGENTS.md
This is the intended structure; inspect the actual repository before changing anything. Use the module path declared in go.mod for internal imports.
Expected behavior
- Server listens on port 8080 and upgrades HTTP requests at /ws.
- Client connects to ws://localhost:8080/ws.
- Both endpoints independently send terminal input and receive messages over the same persistent connection.
- Incoming messages are displayed with the peer's label.
- Connection, handshake, read, write, and terminal input failures are handled explicitly.
- Normal closure should use a WebSocket close frame and a bounded wait for the peer's response.
- Initial scope is a single interactive client at a time, not a multi-user chat service.
Architecture and concurrency
- Use net/http for the HTTP server and Gorilla WebSocket for the protocol.
- Keep server and client entry points small; put shared connection behavior in internal/chat.
- Maintain at most one concurrent data reader and one concurrent data writer per WebSocket connection. Do not introduce competing data writes from heartbeat or shutdown goroutines.
- Use goroutines for independent input and network reads, and channels with select to coordinate outgoing messages, cancellation and shutdown.
- Respect Gorilla's concurrency contract: Close and WriteControl may be called concurrently with other methods; configure read-side handlers/deadlines before starting the reader or from the reader itself.
- Make cancellation ownership explicit. Only the owning goroutine should close a channel. Avoid send-on-closed-channel panics, deadlocks and unbounded waits.
- Give terminal input a single owner. Do not start a new competing stdin scanner for every connection or reconnect. Standard input may remain blocked even after cancellation; account for this in the design and document any unavoidable limitation.
- Do not add databases, a frontend, authentication, message persistence or distributed infrastructure unless requested.
Implementation standards
- Write idiomatic Go. Use descriptive names and small functions; avoid premature abstractions.
- Check returned errors, including deadline configuration and scanner errors. Add useful context when logging or wrapping errors.
- Avoid log.Fatal inside reusable packages and HTTP handlers; reserve process exit decisions for entry points.
- Distinguish expected close codes from abnormal disconnections.
- Bound network writes and close-handshake waits. Consider message size limits and input limits.
- Preserve default WebSocket origin validation; do not use an unconditional CheckOrigin override.
- Prefer binding to loopback for local development unless remote access is explicitly required. Plain ws:// is for local development; use TLS (wss://) for deployment over untrusted networks.
- Keep dependencies minimal and format changes with gofmt.
Current status and known gaps
The intended implementation has progressed through HTTP setup, WebSocket upgrade, client dialing, echo messaging, independent read/write loops and a shared lifecycle handler. This status is based on the implementation discussed with the developer, not a verified repository inspection.

Check these gaps against the actual code before making changes:
1. Heartbeats: implement periodic ping frames, pong handling and read deadlines to detect unresponsive peers. Ensure only the designated writer performs ordinary writes.
2. Shutdown: move OS signal handling to process entry points, stop accepting new connections, explicitly close active WebSockets, and shut down the HTTP server with a bounded context. http.Server.Shutdown alone does not close hijacked WebSocket connections.
3. Terminal input: prevent abandoned or competing stdin readers after disconnects and reconnects.
4. Single-client policy: explicitly enforce one active interactive session or implement a deliberate input routing policy; do not silently allow multiple handlers to compete for stdin.
5. Tests and README: verify the behavior and document usage, architecture and limitations.
Development commands
Run from the repository root:
go run ./server
# In a separate terminal:
go run ./client

# Validation:
gofmt -l .
go build ./...
go vet ./...
go test ./...
go test -race ./...
The race detector may require a supported platform and C toolchain. Report any environment limitations rather than claiming a check passed. Run go mod tidy when dependency changes warrant it.
Testing expectations
Prefer automated tests using httptest, local ephemeral ports, injected input/output where practical, and bounded timeouts rather than sleeps or real interactive stdin. Cover:
- Successful upgrade and failed handshake.
- Client connection failure when the server is unavailable.
- Messages flowing independently in both directions, including bursts without replies.
- Normal close handshake and abrupt peer disconnection.
- Read/write errors, heartbeat timeout and cancellation.
- Server shutdown and reconnection without competing input readers.
- Enforcement of the single-client policy if implemented.
Manually run both executables in separate terminals and verify bidirectional messaging, Ctrl+C behavior, and recovery after a peer disconnects.
Agent workflow
1. Inspect go.mod, existing source files, tests and git status before editing.
2. Preserve existing user changes; do not reset or overwrite unrelated work.
3. Identify the smallest change that meets the requested task. Explain any significant architectural decision.
4. Implement and format the change, then run relevant validation commands.
5. Update documentation if behavior, commands or limitations change.
6. Report changed files, actual test results, unresolved issues and assumptions. Never claim tests were run if they were not.
Do not commit, push, deploy or make destructive changes unless explicitly requested.