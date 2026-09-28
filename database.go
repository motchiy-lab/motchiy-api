package main

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	_ "modernc.org/sqlite"
)

func initDatabase() (*sql.DB, error) {
	db, err := sql.Open("sqlite", "./app.db")
	if err != nil {
		return nil, err
	}

	db.SetMaxOpenConns(1)
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, err
	}

	const createTablesSQL = `
	CREATE TABLE IF NOT EXISTS users (
		ip TEXT PRIMARY KEY,
		last_download TEXT,
		ban INTEGER
	);`
	if _, err := db.Exec(createTablesSQL); err != nil {
		db.Close()
		return nil, err
	}

	return db, nil
}

// reserveRequestSlot checks and records an API attempt in one transaction.
func reserveRequestSlot(db *sql.DB, downloadIntervalSeconds int64, ip string, rateLimitExempt bool) (bool, bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return false, false, err
	}
	defer tx.Rollback()

	var lastDownload sql.NullString
	var ban sql.NullInt64
	err = tx.QueryRowContext(ctx,
		"SELECT last_download, ban FROM users WHERE ip = ?",
		ip,
	).Scan(&lastDownload, &ban)
	if err != nil && err != sql.ErrNoRows {
		return false, false, err
	}
	if ban.Valid && ban.Int64 != 0 {
		return true, false, nil
	}

	now := time.Now()
	if !rateLimitExempt && lastDownload.Valid && downloadIntervalSeconds > 0 {
		lastDownloadTime, err := time.Parse(time.RFC3339Nano, lastDownload.String)
		if err != nil {
			return false, false, fmt.Errorf("parse last download time: %w", err)
		}
		if now.Sub(lastDownloadTime) < time.Duration(downloadIntervalSeconds)*time.Second {
			return false, true, nil
		}
	}

	_, err = tx.ExecContext(ctx, `
		INSERT INTO users (ip, last_download, ban)
		VALUES (?, ?, 0)
		ON CONFLICT(ip) DO UPDATE SET last_download = excluded.last_download
	`, ip, now.UTC().Format(time.RFC3339Nano))
	if err != nil {
		return false, false, err
	}
	if err := tx.Commit(); err != nil {
		return false, false, err
	}

	return false, false, nil
}
