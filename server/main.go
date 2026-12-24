package main

import (
	"context"
	"github.com/gorilla/websocket"
	"log"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"time"
	"websocket-project/internal/chat"
)

var upgrader = websocket.Upgrader{}

type clientSession struct {
	conn *websocket.Conn
	mu   sync.Mutex
}

func (c *clientSession) send(message string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.conn.SetWriteDeadline(time.Now().Add(5 * time.Second)); err != nil {
		return err
	}
	return c.conn.WriteMessage(websocket.TextMessage, []byte(message))
}

type chatServer struct {
	mu       sync.Mutex
	clients  map[string]*clientSession
	store    chatStore
	stopping bool
	sessions sync.WaitGroup
}

func (s *chatServer) wsHandler(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	if !chat.ValidID(id) {
		http.Error(w, "choose an ID: 1-64 letters, digits, dot, underscore, @ or hyphen", http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	if s.stopping {
		s.mu.Unlock()
		http.Error(w, "server shutting down", 503)
		return
	}
	if s.clients[id] != nil {
		s.mu.Unlock()
		http.Error(w, "ID already connected", 409)
		return
	}
	// Reserve the ID through registration and upgrade.
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	err := s.store.register(ctx, id)
	cancel()
	if err != nil {
		s.mu.Unlock()
		log.Printf("register user: %v", err)
		http.Error(w, "database unavailable", 503)
		return
	}
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		s.mu.Unlock()
		return
	}
	c := &clientSession{conn: conn}
	if s.clients == nil {
		s.clients = make(map[string]*clientSession)
	}
	s.clients[id] = c
	s.sessions.Add(1)
	s.mu.Unlock()
	defer s.sessions.Done()
	defer func() {
		s.mu.Lock()
		delete(s.clients, id)
		s.mu.Unlock()
		if err := conn.Close(); err != nil {
			log.Printf("close %s: %v", id, err)
		}
	}()
	conn.SetReadLimit(chat.MaxMessage)
	if err := conn.SetReadDeadline(time.Now().Add(60 * time.Second)); err != nil {
		return
	}
	conn.SetPongHandler(func(string) error { return conn.SetReadDeadline(time.Now().Add(60 * time.Second)) })
	done := make(chan struct{})
	defer close(done)
	go func() {
		ticker := time.NewTicker(20 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				if err := conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(5*time.Second)); err != nil {
					_ = conn.Close()
					return
				}
			}
		}
	}()
	if err := c.send("Server: Connected as " + id + ". Send To:user1, message"); err != nil {
		return
	}
	for {
		kind, data, err := conn.ReadMessage()
		if err != nil {
			if !websocket.IsCloseError(err, websocket.CloseNormalClosure, websocket.CloseGoingAway) {
				log.Printf("read %s: %v", id, err)
			}
			return
		}
		if kind != websocket.TextMessage {
			if c.send("Server: Only text messages are supported.") != nil {
				return
			}
			continue
		}
		if err := s.route(r.Context(), id, c, string(data)); err != nil {
			log.Printf("reply %s: %v", id, err)
			return
		}
	}
}
func (s *chatServer) route(ctx context.Context, from string, sender *clientSession, line string) error {
	to, body, err := chat.ParseMessage(line)
	if err != nil {
		return sender.send("Server: " + err.Error())
	}
	s.mu.Lock()
	recipient := s.clients[to]
	s.mu.Unlock()
	if recipient == nil {
		return sender.send("Server: Recipient is offline or unknown. Message was not saved or sent.")
	}
	dbctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	err = s.store.save(dbctx, from, to, body)
	cancel()
	if err != nil {
		log.Printf("save message: %v", err)
		return sender.send("Server: Storage failed; message was not forwarded.")
	}
	if err := recipient.send("From: " + from + ", Message - " + body); err != nil {
		_ = recipient.conn.Close()
		return sender.send("Server: Message saved, but live delivery failed.")
	}
	return sender.send("Server: Message saved and sent to " + to + ".")
}
func (s *chatServer) shutdown() {
	s.mu.Lock()
	s.stopping = true
	clients := make([]*clientSession, 0, len(s.clients))
	for _, c := range s.clients {
		clients = append(clients, c)
	}
	s.mu.Unlock()
	for _, c := range clients {
		if err := c.conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseGoingAway, "Server shutting down"), time.Now().Add(time.Second)); err != nil {
			log.Printf("close frame: %v", err)
		}
	}
	done := make(chan struct{})
	go func() { s.sessions.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		for _, c := range clients {
			_ = c.conn.Close()
		}
		<-done
	}
}
func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	dbctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	pool, err := connectDatabase(dbctx)
	if err != nil {
		cancel()
		log.Fatal("Connect PostgreSQL: ", err)
	}
	defer pool.Close()
	store := postgresStore{pool: pool}
	err = store.initialize(dbctx)
	cancel()
	if err != nil {
		log.Fatal("Initialize tables: ", err)
	}
	app := &chatServer{store: store}
	mux := http.NewServeMux()
	mux.HandleFunc("/ws", app.wsHandler)
	server := &http.Server{Addr: "127.0.0.1:8080", Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	result := make(chan error, 1)
	go func() { result <- server.ListenAndServe() }()
	log.Println("Connected to PostgreSQL; users and messages tables ready. Listening on 127.0.0.1:8080")
	select {
	case <-ctx.Done():
	case err := <-result:
		if err != http.ErrServerClosed {
			log.Printf("HTTP server: %v", err)
		}
	}
	app.shutdown()
	shutdownctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdownctx); err != nil {
		log.Printf("HTTP shutdown: %v", err)
	}
}
