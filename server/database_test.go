package main

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

func TestDatabaseConnection(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set TEST_DATABASE_URL to check a running PostgreSQL database")
	}
	t.Setenv("DATABASE_URL", url)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	pool, err := connectDatabase(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	var result int
	if err := pool.QueryRow(ctx, "SELECT 1").Scan(&result); err != nil || result != 1 {
		t.Fatalf("database query failed: result=%d, error=%v", result, err)
	}
}

func TestLegacyMigration(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set TEST_DATABASE_URL to verify legacy migration")
	}
	t.Setenv("DATABASE_URL", url)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	pool, err := connectDatabase(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	namespace := "migration_test_" + time.Now().Format("20060102150405000000000")
	quoted := pgx.Identifier{namespace}.Sanitize()
	if _, err := tx.Exec(ctx, `CREATE SCHEMA `+quoted+`; SET LOCAL search_path TO `+quoted); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `
		CREATE TABLE chats(id BIGINT PRIMARY KEY, started_at TIMESTAMPTZ NOT NULL, ended_at TIMESTAMPTZ);
		CREATE TABLE messages(id BIGINT PRIMARY KEY, chat_id BIGINT REFERENCES chats(id), sender_number SMALLINT, body TEXT, created_at TIMESTAMPTZ);
		INSERT INTO chats VALUES(7, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP);
		INSERT INTO messages VALUES(1, 7, 1, 'old hello', CURRENT_TIMESTAMP);
	`); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := initializeSchema(ctx, tx); err != nil {
			t.Fatal(err)
		}
	}
	var from, to, body string
	if err := tx.QueryRow(ctx, `SELECT sender_id,recipient_id,body FROM messages`).Scan(&from, &to, &body); err != nil {
		t.Fatal(err)
	}
	if from != "legacy-chat-7-user1" || to != "legacy-chat-7-user2" || body != "old hello" {
		t.Fatalf("unexpected migration: %q %q %q", from, to, body)
	}
	var count int
	archive := pgx.Identifier{namespace + "_pair_archive"}.Sanitize()
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM `+archive+`.messages`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("archive count=%d error=%v", count, err)
	}
	// Rollback removes the isolated fixture and its archive, leaving real data untouched.
}

func TestPostgresStorage(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set TEST_DATABASE_URL to verify schema and persistence")
	}
	t.Setenv("DATABASE_URL", url)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	pool, err := connectDatabase(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	store := postgresStore{pool: pool}
	if err := store.initialize(ctx); err != nil {
		t.Fatal(err)
	}
	id := "test-" + time.Now().Format("20060102150405.000000000")
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := pool.Exec(cleanup, "DELETE FROM messages WHERE sender_id=$1", id); err != nil {
			t.Error(err)
		}
		if _, err := pool.Exec(cleanup, "DELETE FROM users WHERE id=$1", id); err != nil {
			t.Error(err)
		}
	}()
	if err := store.register(ctx, id); err != nil {
		t.Fatal(err)
	}
	if err := store.register(ctx, id); err != nil {
		t.Fatal(err)
	}
	if err := store.save(ctx, id, id, "persisted test"); err != nil {
		t.Fatal(err)
	}
	var body string
	if err := pool.QueryRow(ctx, "SELECT body FROM messages WHERE sender_id=$1", id).Scan(&body); err != nil || body != "persisted test" {
		t.Fatalf("body=%q err=%v", body, err)
	}
}
