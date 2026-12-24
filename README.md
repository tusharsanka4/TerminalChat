# Terminal Chat

A small Go terminal chat app. Multiple clients connect with unique IDs, send messages to each other, and store messages in PostgreSQL.

## What the code does

**Client (`client/main.go`)**

- `main()` reads your ID and the server address.
- `run()` validates your ID, connects to the server, and handles messaging.
- `closeConnection()` tells the server you're leaving and waits briefly before the socket closes.

**Server (`server/main.go`)**

- `main()` connects to PostgreSQL, prepares the tables, and starts the server.
- `wsHandler()` accepts clients and reads their messages.
- `route()` checks the recipient and saves the message before forwarding it.
- `send()` sends the message to that client.
- `shutdown()` closes connections when the server stops.

## Run it

Install Go (the version in `go.mod`) and Docker Desktop. Start Docker Desktop, clone this repo, and open a terminal in its folder.

Start PostgreSQL:

```powershell
docker compose up -d --wait
```

Set the database URL and start the server in PowerShell:

```powershell
$env:DATABASE_URL = 'postgres://chat:password123@127.0.0.1:5433/websocket_chat?sslmode=disable'
go run ./server
```

On macOS/Linux, use `export DATABASE_URL='postgres://chat:password123@127.0.0.1:5433/websocket_chat?sslmode=disable'` instead of the PowerShell assignment.

Open a separate terminal in the repo for each client:

```powershell
go run ./client -id user1
```

```powershell
go run ./client -id user2
```

In user1's terminal, type:

```text
To:user2, Hello!
```

User2 receives:

```text
From: user1, Message - Hello!
```

Both users must be connected. IDs have no passwords; this is a local demo. Press **Ctrl+C** to exit. Stop PostgreSQL with `docker compose stop`.
