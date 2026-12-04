package handler

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"mangahub/internal/backend/catalogclient"
	"mangahub/internal/backend/service"
)

type AdminHandler struct {
	catalog  *catalogclient.Client
	cache    service.MangaCache
	notifier service.ReleaseNotifier
}

func NewAdminHandler(catalog *catalogclient.Client, cache service.MangaCache, notifier service.ReleaseNotifier) *AdminHandler {
	if cache == nil {
		cache = service.NoopMangaCache{}
	}
	if notifier == nil {
		notifier = service.NoopReleaseNotifier{}
	}
	return &AdminHandler{
		catalog:  catalog,
		cache:    cache,
		notifier: notifier,
	}
}

type releaseRequest struct {
	TotalChapters *int32 `json:"total_chapters" binding:"required"`
}

func (h *AdminHandler) Release(c *gin.Context) {
	var req releaseRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.TotalChapters == nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "total_chapters is required"})
		return
	}

	id := c.Param("id")
	updated, err := h.catalog.UpdateChapters(c.Request.Context(), id, *req.TotalChapters)
	if err != nil {
		code, msg := catalogclient.MapError(err)
		c.JSON(code, gin.H{"error": msg})
		return
	}

	h.cache.Invalidate(id)
	h.notifier.NotifyNewChapter(id, int(updated.TotalChapters))

	c.JSON(http.StatusOK, updated)
}
