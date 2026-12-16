package db

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"

	_ "modernc.org/sqlite"
)

// Open opens the backend SQLite database and runs schema migrations.
func Open(path string) (*sql.DB, error) {
	if path != ":memory:" {
		if dir := filepath.Dir(path); dir != "" && dir != "." {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return nil, fmt.Errorf("create backend db dir: %w", err)
			}
		}
	}

	sqlDB, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open backend sqlite: %w", err)
	}
	sqlDB.SetMaxOpenConns(1)
	if err := sqlDB.Ping(); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("ping backend sqlite: %w", err)
	}
	if _, err := sqlDB.Exec(`PRAGMA foreign_keys = ON; PRAGMA busy_timeout = 5000;`); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("configure backend sqlite pragmas: %w", err)
	}
	if path != ":memory:" {
		if _, err := sqlDB.Exec(`PRAGMA journal_mode = WAL;`); err != nil {
			_ = sqlDB.Close()
			return nil, fmt.Errorf("enable WAL mode: %w", err)
		}
	}
	if err := migrate(sqlDB); err != nil {
		_ = sqlDB.Close()
		return nil, err
	}
	return sqlDB, nil
}

func migrate(sqlDB *sql.DB) error {
	const schema = `
CREATE TABLE IF NOT EXISTS users (
  id            INTEGER PRIMARY KEY AUTOINCREMENT,
  username      TEXT NOT NULL UNIQUE,
  password_hash TEXT NOT NULL,
  created_at    DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS user_library (
  user_id         INTEGER NOT NULL REFERENCES users(id),
  manga_id        TEXT    NOT NULL,
  status          TEXT    NOT NULL CHECK (status IN ('plan-to-read','reading','completed')),
  current_chapter INTEGER NOT NULL DEFAULT 0 CHECK (current_chapter >= 0),
  updated_at      DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  version         INTEGER NOT NULL DEFAULT 1,
  PRIMARY KEY (user_id, manga_id)
);`
	if _, err := sqlDB.Exec(schema); err != nil {
		return fmt.Errorf("migrate backend db: %w", err)
	}
	return nil
}
