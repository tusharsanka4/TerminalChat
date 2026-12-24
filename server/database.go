package main

import (
	"context"
	"errors"
	"os"

	"github.com/jackc/pgx/v5/pgxpool"
)

func connectDatabase(ctx context.Context) (*pgxpool.Pool, error) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		return nil, errors.New("set DATABASE_URL before starting the server; see README.md")
	}
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		// Do not include the connection string, which can contain the password.
		return nil, errors.New("invalid DATABASE_URL; check its format in README.md")
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	return pool, nil
}
