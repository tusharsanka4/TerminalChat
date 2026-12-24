package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"github.com/gorilla/websocket"
	"io"
	"log"
	"net/url"
	"os"
	"os/signal"
	"time"
	"websocket-project/internal/chat"
)

func run(ctx context.Context, address, id string, input io.Reader, output io.Writer) error {
	if !chat.ValidID(id) {
		return fmt.Errorf("provide -id user1 (1-64 letters, digits, dot, underscore, @ or hyphen)")
	}
	u, err := url.Parse(address)
	if err != nil {
		return err
	}
	q := u.Query()
	q.Set("id", id)
	u.RawQuery = q.Encode()
	dialer := websocket.Dialer{HandshakeTimeout: 5 * time.Second}
	conn, response, err := dialer.DialContext(ctx, u.String(), nil)
	if err != nil {
		if response != nil {
			_ = response.Body.Close()
			return fmt.Errorf("connect: HTTP %s: %w", response.Status, err)
		}
		return fmt.Errorf("connect: %w", err)
	}
	defer conn.Close()
	conn.SetReadLimit(chat.MaxMessage + 1024)
	done := make(chan error, 1)
	go func() {
		for {
			_, data, err := conn.ReadMessage()
			if err != nil {
				done <- err
				return
			}
			if _, err := fmt.Fprintln(output, string(data)); err != nil {
				done <- err
				return
			}
		}
	}()
	lines := make(chan string)
	inputDone := make(chan error, 1)
	scanctx, cancel := context.WithCancel(ctx)
	defer cancel()
	// One scanner per process. A blocked stdin read ends when the process exits.
	go func() {
		scanner := bufio.NewScanner(input)
		scanner.Buffer(make([]byte, 4096), chat.MaxMessage+1)
		for scanner.Scan() {
			select {
			case lines <- scanner.Text():
			case <-scanctx.Done():
				return
			}
		}
		inputDone <- scanner.Err()
	}()
	closeConnection := func() error {
		if err := conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, "Goodbye"), time.Now().Add(time.Second)); err != nil {
			return err
		}
		select {
		case <-done:
		case <-time.After(2 * time.Second):
		}
		return nil
	}
	for {
		select {
		case <-ctx.Done():
			return closeConnection()
		case err := <-inputDone:
			if err != nil {
				_ = closeConnection()
				return fmt.Errorf("terminal input: %w", err)
			}
			return closeConnection()
		case err := <-done:
			if websocket.IsCloseError(err, websocket.CloseNormalClosure, websocket.CloseGoingAway) {
				return nil
			}
			return fmt.Errorf("receive: %w", err)
		case line := <-lines:
			if _, _, err := chat.ParseMessage(line); err != nil {
				if _, err := fmt.Fprintln(output, "Server: "+err.Error()); err != nil {
					return err
				}
				continue
			}
			if err := conn.SetWriteDeadline(time.Now().Add(5 * time.Second)); err != nil {
				return err
			}
			if err := conn.WriteMessage(websocket.TextMessage, []byte(line)); err != nil {
				return fmt.Errorf("send: %w", err)
			}
		}
	}
}
func main() {
	id := flag.String("id", "", "your reusable user ID")
	address := flag.String("server", "ws://localhost:8080/ws", "WebSocket URL")
	flag.Parse()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := run(ctx, *address, *id, os.Stdin, os.Stdout); err != nil {
		log.Fatal(err)
	}
}
