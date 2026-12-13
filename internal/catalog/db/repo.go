package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"mangahub/gen/catalogpb"
	"os"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite"
)

var (
	ErrNotFound     = errors.New("manga not found")
	ErrLowerChapter = errors.New("total_chapters cannot be lower than current value")
	ErrDuplicate    = errors.New("manga already exists")
)

type MangaRecord struct {
	ID            string   `json:"id"`
	Title         string   `json:"title"`
	Author        string   `json:"author"`
	Genres        []string `json:"genres"`
	Status        string   `json:"status"`
	TotalChapters int32    `json:"total_chapters"`
	Description   string   `json:"description"`
}

type Repo struct {
	db *sql.DB
}

func Open(path string) (*Repo, error) {
	if path != ":memory:" {
		if dir := filepath.Dir(path); dir != "" && dir != "." {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return nil, fmt.Errorf("create catalog db dir: %w", err)
			}
		}
	}

	sqlDB, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open catalog sqlite: %w", err)
	}
	if err := sqlDB.Ping(); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("ping catalog sqlite: %w", err)
	}

	if err := migrate(sqlDB); err != nil {
		_ = sqlDB.Close()
		return nil, err
	}
	return &Repo{db: sqlDB}, nil
}

func (r *Repo) Close() error {
	return r.db.Close()
}

func migrate(sqlDB *sql.DB) error {
	const schema = `
CREATE TABLE IF NOT EXISTS manga (
  id TEXT PRIMARY KEY,
  title TEXT NOT NULL,
  author TEXT,
  genres TEXT,
  status TEXT,
  total_chapters INTEGER NOT NULL DEFAULT 0,
  description TEXT
);`
	_, err := sqlDB.Exec(schema)
	return err
}

func (r *Repo) Count(ctx context.Context) (int, error) {
	var n int
	err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM manga`).Scan(&n)
	return n, err
}

func (r *Repo) InsertMany(ctx context.Context, items []MangaRecord) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	stmt, err := tx.PrepareContext(ctx, `
		INSERT INTO manga (id, title, author, genres, status, total_chapters, description)
		VALUES (?, ?, ?, ?, ?, ?, ?)
	`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for _, m := range items {
		genresJSON, err := json.Marshal(m.Genres)
		if err != nil {
			return err
		}
		if _, err := stmt.ExecContext(ctx,
			m.ID, m.Title, m.Author, string(genresJSON), m.Status, m.TotalChapters, m.Description,
		); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (r *Repo) Search(ctx context.Context, query string, limit int32) ([]MangaRecord, error) {
	if limit <= 0 {
		limit = 50
	}

	var (
		rows *sql.Rows
		err  error
	)
	q := strings.TrimSpace(query)
	if q == "" {
		rows, err = r.db.QueryContext(ctx, `
			SELECT id, title, author, genres, status, total_chapters, description
			FROM manga
			ORDER BY title ASC
			LIMIT ?
		`, limit)
	} else {
		like := "%" + strings.ToLower(q) + "%"
		rows, err = r.db.QueryContext(ctx, `
			SELECT id, title, author, genres, status, total_chapters, description
			FROM manga
			WHERE LOWER(title) LIKE ? OR LOWER(author) LIKE ? OR LOWER(genres) LIKE ?
			ORDER BY title ASC
			LIMIT ?
		`, like, like, like, limit)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var results []MangaRecord
	for rows.Next() {
		m, err := scanManga(rows)
		if err != nil {
			return nil, err
		}
		results = append(results, m)
	}
	return results, rows.Err()
}

func (r *Repo) GetByID(ctx context.Context, id string) (*MangaRecord, error) {
	row := r.db.QueryRowContext(ctx, `
		SELECT id, title, author, genres, status, total_chapters, description
		FROM manga
		WHERE id = ?
	`, id)
	m, err := scanManga(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &m, nil
}

func (r *Repo) UpdateChapters(ctx context.Context, id string, totalChapters int32) (*MangaRecord, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	var current int32
	err = tx.QueryRowContext(ctx, `SELECT total_chapters FROM manga WHERE id = ?`, id).Scan(&current)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if totalChapters < current {
		return nil, ErrLowerChapter
	}

	if _, err := tx.ExecContext(ctx, `UPDATE manga SET total_chapters = ? WHERE id = ?`, totalChapters, id); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}

	return r.GetByID(ctx, id)
}

type scanner interface {
	Scan(dest ...any) error
}

func scanManga(s scanner) (MangaRecord, error) {
	var (
		m         MangaRecord
		author    sql.NullString
		genresRaw sql.NullString
		status    sql.NullString
		desc      sql.NullString
	)
	if err := s.Scan(&m.ID, &m.Title, &author, &genresRaw, &status, &m.TotalChapters, &desc); err != nil {
		return MangaRecord{}, err
	}
	m.Author = author.String
	m.Status = status.String
	m.Description = desc.String
	m.Genres = parseGenres(genresRaw.String)
	return m, nil
}

func parseGenres(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	var out []string
	if strings.HasPrefix(raw, "[") {
		if err := json.Unmarshal([]byte(raw), &out); err == nil {
			return out
		}
	}
	for _, part := range strings.Split(raw, ",") {
		if g := strings.TrimSpace(part); g != "" {
			out = append(out, g)
		}
	}
	return out
}
func (r *Repo) Create(m *catalogpb.Manga) error {
	genres := strings.Join(m.Genres, ",")
	_, err := r.db.Exec(
		`INSERT INTO manga (id, title, author, genres, status, total_chapters, description)
         VALUES (?, ?, ?, ?, ?, ?, ?)`,
		m.Id, m.Title, m.Author, genres, m.Status, m.TotalChapters, m.Description)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE constraint failed") {
			return ErrDuplicate
		}
		return err
	}
	return nil
}
