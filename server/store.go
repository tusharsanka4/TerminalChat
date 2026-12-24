package main

import (
	"context"
	_ "embed"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed schema.sql
var schema string

type chatStore interface {
	register(context.Context, string) error
	save(context.Context, string, string, string) error
}
type postgresStore struct{ pool *pgxpool.Pool }

func (s postgresStore) initialize(ctx context.Context) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if err := initializeSchema(ctx, tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func initializeSchema(ctx context.Context, tx pgx.Tx) error {
	// Serialize startup migrations across server processes.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(80805433)`); err != nil {
		return err
	}
	var legacy bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM information_schema.columns WHERE table_schema=current_schema() AND table_name='messages' AND column_name='chat_id')`).Scan(&legacy); err != nil {
		return err
	}
	if legacy {
		var namespace string
		if err := tx.QueryRow(ctx, `SELECT current_schema()`).Scan(&namespace); err != nil {
			return err
		}
		archive := pgx.Identifier{namespace + "_pair_archive"}.Sanitize()
		// CREATE without IF NOT EXISTS deliberately refuses to overwrite an archive.
		for _, statement := range []string{
			`CREATE SCHEMA ` + archive,
			`ALTER TABLE messages SET SCHEMA ` + archive,
			`ALTER TABLE chats SET SCHEMA ` + archive,
		} {
			if _, err := tx.Exec(ctx, statement); err != nil {
				return fmt.Errorf("archive legacy chat tables: %w", err)
			}
		}
		if _, err := tx.Exec(ctx, schema); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO users(id, created_at)
			SELECT 'legacy-chat-' || c.id || '-user' || n, c.started_at
			FROM `+archive+`.chats c CROSS JOIN generate_series(1,2) n
			ON CONFLICT DO NOTHING`); err != nil {
			return fmt.Errorf("migrate legacy users: %w", err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO messages(sender_id, recipient_id, body, created_at)
			SELECT 'legacy-chat-' || chat_id || '-user' || sender_number,
			       'legacy-chat-' || chat_id || '-user' || (3-sender_number), body, created_at
			FROM `+archive+`.messages ORDER BY id`); err != nil {
			return fmt.Errorf("migrate legacy messages: %w", err)
		}
		return nil
	}
	_, err := tx.Exec(ctx, schema)
	return err
}
func (s postgresStore) register(ctx context.Context, id string) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO users(id) VALUES($1) ON CONFLICT DO NOTHING`, id)
	return err
}
func (s postgresStore) save(ctx context.Context, from, to, body string) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO messages(sender_id,recipient_id,body) VALUES($1,$2,$3)`, from, to, body)
	return err
}
