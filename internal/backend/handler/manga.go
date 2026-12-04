package handler

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"mangahub/internal/backend/catalogclient"
	"mangahub/internal/backend/service"
)

type MangaHandler struct {
	catalog *catalogclient.Client
	cache   service.MangaCache
}

func NewMangaHandler(catalog *catalogclient.Client, cache service.MangaCache) *MangaHandler {
	if cache == nil {
		cache = service.NoopMangaCache{}
	}
	return &MangaHandler{catalog: catalog, cache: cache}
}

func (h *MangaHandler) Search(c *gin.Context) {
	query := c.Query("q")
	limit := int32(50)
	if rawLimit := c.Query("limit"); rawLimit != "" {
		if n, err := strconv.Atoi(rawLimit); err == nil && n > 0 {
			limit = int32(n)
		}
	}

	items, err := h.catalog.SearchManga(c.Request.Context(), query, limit)
	if err != nil {
		code, msg := catalogclient.MapError(err)
		c.JSON(code, gin.H{"error": msg})
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

func (h *MangaHandler) GetByID(c *gin.Context) {
	id := c.Param("id")
	if cached, ok := h.cache.Get(id); ok {
		c.JSON(http.StatusOK, cached)
		return
	}

	manga, err := h.catalog.GetManga(c.Request.Context(), id)
	if err != nil {
		code, msg := catalogclient.MapError(err)
		c.JSON(code, gin.H{"error": msg})
		return
	}

	h.cache.Set(id, manga)
	c.JSON(http.StatusOK, manga)
}
