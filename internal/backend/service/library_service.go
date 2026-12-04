package service

import (
	"context"
	"errors"
	"fmt"

	"mangahub/internal/backend/model"
	"mangahub/internal/backend/repository"
)

var (
	ErrInvalidStatus       = errors.New("status must be one of: plan-to-read, reading, completed")
	ErrInvalidChapter      = errors.New("chapter out of valid range")
	ErrLibraryEntryExists  = errors.New("manga already in library")
	ErrLibraryEntryMissing = errors.New("library entry not found")
)

// CatalogReader is the subset of catalogclient.Client needed by LibraryService.
type CatalogReader interface {
	GetManga(ctx context.Context, id string) (*model.Manga, error)
}

type LibraryService struct {
	repo     *repository.LibraryRepo
	catalog  CatalogReader
	notifier ProgressNotifier
}

func NewLibraryService(repo *repository.LibraryRepo, catalog CatalogReader, notifier ProgressNotifier) *LibraryService {
	if notifier == nil {
		notifier = NoopProgressNotifier{}
	}
	return &LibraryService{
		repo:     repo,
		catalog:  catalog,
		notifier: notifier,
	}
}

func (s *LibraryService) List(ctx context.Context, userID int64) ([]model.LibraryEntry, error) {
	return s.repo.ListByUser(ctx, userID)
}

func (s *LibraryService) Add(ctx context.Context, userID int64, mangaID, status string) (*model.LibraryEntry, error) {
	if mangaID == "" {
		return nil, ErrInvalidInput
	}
	if !isValidStatus(status) {
		return nil, ErrInvalidStatus
	}

	// Verify manga exists via catalog gRPC service.
	if _, err := s.catalog.GetManga(ctx, mangaID); err != nil {
		return nil, err
	}

	entry, err := s.repo.Add(ctx, userID, mangaID, status)
	if errors.Is(err, repository.ErrDuplicateEntry) {
		return nil, ErrLibraryEntryExists
	}
	if err != nil {
		return nil, err
	}
	return entry, nil
}

func (s *LibraryService) UpdateProgress(ctx context.Context, userID int64, mangaID string, chapter int) (*model.LibraryEntry, error) {
	if mangaID == "" || chapter < 0 {
		return nil, fmt.Errorf("%w: chapter must be >= 0", ErrInvalidChapter)
	}

	manga, err := s.catalog.GetManga(ctx, mangaID)
	if err != nil {
		return nil, err
	}
	if chapter > int(manga.TotalChapters) {
		return nil, fmt.Errorf("%w: chapter %d exceeds total chapters %d", ErrInvalidChapter, chapter, manga.TotalChapters)
	}

	entry, err := s.repo.UpdateProgress(ctx, userID, mangaID, chapter)
	if errors.Is(err, repository.ErrNotFound) {
		return nil, ErrLibraryEntryMissing
	}
	if err != nil {
		return nil, err
	}

	s.notifier.NotifyProgress(userID, mangaID, entry.CurrentChapter, entry.Version)
	return entry, nil
}

func isValidStatus(s string) bool {
	switch s {
	case "plan-to-read", "reading", "completed":
		return true
	default:
		return false
	}
}
