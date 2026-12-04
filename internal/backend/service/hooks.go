package service

import "mangahub/internal/backend/model"

// ProgressNotifier is called by library service after the DB write succeeds.
// Hook point for a future TCP hub.
type ProgressNotifier interface {
	NotifyProgress(userID int64, mangaID string, chapter int, version int)
}

// ReleaseNotifier is called by admin release handler after gRPC UpdateChapters succeeds.
// Hook point for a future UDP broadcaster.
type ReleaseNotifier interface {
	NotifyNewChapter(mangaID string, chapter int)
}

// MangaCache is used by the manga detail handler (and invalidated on admin release).
// Hook point for a future Redis cache.
type MangaCache interface {
	Get(id string) (*model.Manga, bool)
	Set(id string, m *model.Manga)
	Invalidate(id string)
}

// NoopProgressNotifier is the default backbone implementation.
type NoopProgressNotifier struct{}

func (NoopProgressNotifier) NotifyProgress(userID int64, mangaID string, chapter int, version int) {}

// NoopReleaseNotifier is the default backbone implementation.
type NoopReleaseNotifier struct{}

func (NoopReleaseNotifier) NotifyNewChapter(mangaID string, chapter int) {}

// NoopMangaCache is the default backbone implementation.
type NoopMangaCache struct{}

func (NoopMangaCache) Get(id string) (*model.Manga, bool) { return nil, false }
func (NoopMangaCache) Set(id string, m *model.Manga)      {}
func (NoopMangaCache) Invalidate(id string)               {}
