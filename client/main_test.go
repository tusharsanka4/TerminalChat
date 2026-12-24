package main

import (
	"context"
	"io"
	"net"
	"strings"
	"testing"
)

func TestUnavailableServer(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	if err := run(context.Background(), "ws://"+address+"/ws", "user1", strings.NewReader(""), io.Discard); err == nil {
		t.Fatal("expected connection failure")
	}
}
