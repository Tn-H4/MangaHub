package repository

import (
	"context"
	"database/sql"
	"errors"

	"mangahub/internal/backend/model"
)

var ErrDuplicateEntry = errors.New("manga already in library")

type LibraryRepo struct {
	db *sql.DB
}

func NewLibraryRepo(db *sql.DB) *LibraryRepo {
	return &LibraryRepo{db: db}
}

func (r *LibraryRepo) ListByUser(ctx context.Context, userID int64) ([]model.LibraryEntry, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT user_id, manga_id, status, current_chapter, updated_at, version
		FROM user_library
		WHERE user_id = ?
		ORDER BY updated_at DESC
	`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	entries := make([]model.LibraryEntry, 0)
	for rows.Next() {
		var e model.LibraryEntry
		if err := rows.Scan(&e.UserID, &e.MangaID, &e.Status, &e.CurrentChapter, &e.UpdatedAt, &e.Version); err != nil {
			return nil, err
		}
		entries = append(entries, e)
	}
	return entries, rows.Err()
}

func (r *LibraryRepo) Get(ctx context.Context, userID int64, mangaID string) (*model.LibraryEntry, error) {
	var e model.LibraryEntry
	err := r.db.QueryRowContext(ctx, `
		SELECT user_id, manga_id, status, current_chapter, updated_at, version
		FROM user_library
		WHERE user_id = ? AND manga_id = ?
	`, userID, mangaID).Scan(&e.UserID, &e.MangaID, &e.Status, &e.CurrentChapter, &e.UpdatedAt, &e.Version)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &e, nil
}

func (r *LibraryRepo) Add(ctx context.Context, userID int64, mangaID, status string) (*model.LibraryEntry, error) {
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO user_library (user_id, manga_id, status)
		VALUES (?, ?, ?)
	`, userID, mangaID, status)
	if err != nil {
		if isUniqueConstraintErr(err) {
			return nil, ErrDuplicateEntry
		}
		return nil, err
	}
	return r.Get(ctx, userID, mangaID)
}

func (r *LibraryRepo) UpdateProgress(ctx context.Context, userID int64, mangaID string, chapter int) (*model.LibraryEntry, error) {
	var e model.LibraryEntry
	err := r.db.QueryRowContext(ctx, `
		UPDATE user_library
		SET current_chapter = ?, version = version + 1, updated_at = CURRENT_TIMESTAMP
		WHERE user_id = ? AND manga_id = ?
		RETURNING user_id, manga_id, status, current_chapter, updated_at, version
	`, chapter, userID, mangaID).Scan(&e.UserID, &e.MangaID, &e.Status, &e.CurrentChapter, &e.UpdatedAt, &e.Version)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &e, nil
}
