package main

import (
	"context"
	"errors"
	"fmt"
	"github.com/gorilla/websocket"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

type savedMessage struct{ from, to, body string }
type memoryStore struct {
	mu       sync.Mutex
	messages []savedMessage
	fail     bool
}

func (s *memoryStore) register(context.Context, string) error { return nil }
func (s *memoryStore) save(_ context.Context, from, to, body string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail {
		return errors.New("unavailable")
	}
	s.messages = append(s.messages, savedMessage{from, to, body})
	return nil
}
func connectClient(t *testing.T, url string) *websocket.Conn {
	t.Helper()
	c, _, err := websocket.DefaultDialer.Dial(url, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}
func expectMessage(t *testing.T, c *websocket.Conn, want string) {
	t.Helper()
	if err := c.SetReadDeadline(time.Now().Add(3 * time.Second)); err != nil {
		t.Fatal(err)
	}
	_, data, err := c.ReadMessage()
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != want {
		t.Fatalf("got %q want %q", data, want)
	}
}
func send(t *testing.T, c *websocket.Conn, body string) {
	t.Helper()
	if err := c.WriteMessage(websocket.TextMessage, []byte(body)); err != nil {
		t.Fatal(err)
	}
}
func setup(t *testing.T) (*chatServer, *memoryStore, string) {
	t.Helper()
	store := &memoryStore{}
	app := &chatServer{store: store}
	server := httptest.NewServer(http.HandlerFunc(app.wsHandler))
	t.Cleanup(func() { app.shutdown(); server.Close() })
	return app, store, "ws" + strings.TrimPrefix(server.URL, "http") + "/ws"
}
func TestRoutingAndStorage(t *testing.T) {
	_, store, url := setup(t)
	clients := make([]*websocket.Conn, 4)
	for i := range clients {
		id := fmt.Sprintf("user%d", i+1)
		clients[i] = connectClient(t, url+"?id="+id)
		expectMessage(t, clients[i], "Server: Connected as "+id+". Send To:user1, message")
	}
	for i := 0; i < 5; i++ {
		send(t, clients[0], "To:user3, hello")
		expectMessage(t, clients[2], "From: user1, Message - hello")
		expectMessage(t, clients[0], "Server: Message saved and sent to user3.")
	}
	send(t, clients[3], "To:user2, back")
	expectMessage(t, clients[1], "From: user4, Message - back")
	expectMessage(t, clients[3], "Server: Message saved and sent to user2.")
	send(t, clients[0], "hello")
	expectMessage(t, clients[0], "Server: use To:user1, message")
	send(t, clients[0], "To:missing, hello")
	expectMessage(t, clients[0], "Server: Recipient is offline or unknown. Message was not saved or sent.")
	store.mu.Lock()
	if len(store.messages) != 6 || store.messages[0] != (savedMessage{"user1", "user3", "hello"}) {
		t.Error("incorrect persisted messages")
	}
	store.fail = true
	store.mu.Unlock()
	send(t, clients[0], "To:user2, fail")
	expectMessage(t, clients[0], "Server: Storage failed; message was not forwarded.")
}
func TestHandshakeAndDuplicateID(t *testing.T) {
	_, _, url := setup(t)
	c := connectClient(t, url+"?id=user1")
	expectMessage(t, c, "Server: Connected as user1. Send To:user1, message")
	for _, tc := range []struct {
		query  string
		status int
	}{{"", 400}, {"?id=user1", 409}, {"?id=bad%20id", 400}} {
		conn, response, err := websocket.DefaultDialer.Dial(url+tc.query, nil)
		if conn != nil {
			_ = conn.Close()
		}
		if err == nil || response == nil {
			t.Fatal("expected failed handshake")
		}
		_ = response.Body.Close()
		if response.StatusCode != tc.status {
			t.Fatalf("got %d", response.StatusCode)
		}
	}
}
func TestCloseReconnectAndShutdown(t *testing.T) {
	app, _, url := setup(t)
	first := connectClient(t, url+"?id=user1")
	expectMessage(t, first, "Server: Connected as user1. Send To:user1, message")
	send(t, first, "To:user1, self")
	expectMessage(t, first, "From: user1, Message - self")
	expectMessage(t, first, "Server: Message saved and sent to user1.")
	if err := first.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(1000, "bye"), time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	_, _, err := first.ReadMessage()
	if !websocket.IsCloseError(err, 1000) {
		t.Fatalf("close: %v", err)
	}
	// Shutdown waits for all handlers, including registry cleanup.
	app.shutdown()
	app.mu.Lock()
	if len(app.clients) != 0 {
		t.Error("sessions remain")
	}
	app.mu.Unlock()
	_, response, err := websocket.DefaultDialer.Dial(url+"?id=user2", nil)
	if err == nil || response == nil {
		t.Fatal("expected shutdown rejection")
	}
	_ = response.Body.Close()
	if response.StatusCode != 503 {
		t.Fatal(response.StatusCode)
	}
}
