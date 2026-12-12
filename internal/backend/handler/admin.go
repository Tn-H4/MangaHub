package handler

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"mangahub/gen/catalogpb"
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
type createMangaBody struct {
	ID            string   `json:"id" binding:"required"`
	Title         string   `json:"title" binding:"required"`
	Author        string   `json:"author"`
	Genres        []string `json:"genres" binding:"required,min=1"`
	Status        string   `json:"status"`
	TotalChapters int32    `json:"total_chapters" binding:"gte=0"`
	Description   string   `json:"description"`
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
func (h *AdminHandler) CreateManga(c *gin.Context) {
	var body createMangaBody
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(400, gin.H{"error": "invalid input: " + err.Error()})
		return
	}
	m, err := h.catalog.CreateManga(c.Request.Context(), &catalogpb.CreateRequest{
		Id: body.ID, Title: body.Title, Author: body.Author, Genres: body.Genres,
		Status: body.Status, TotalChapters: body.TotalChapters, Description: body.Description,
	})
	if err != nil {
		switch status.Code(err) {
		case codes.InvalidArgument:
			c.JSON(400, gin.H{"error": status.Convert(err).Message()})
		case codes.AlreadyExists:
			c.JSON(409, gin.H{"error": "manga already exists"})
		case codes.DeadlineExceeded, codes.Unavailable:
			c.JSON(503, gin.H{"error": "catalog service unavailable"})
		default:
			c.JSON(500, gin.H{"error": "internal error"})
		}
		return
	}
	c.JSON(201, m)
}

type ReleaseNotifier interface {
	NotifyNewChapter(mangaID string, chapter int)
}

func (h *AdminHandler) ReleaseChapter(c *gin.Context) {
	id := c.Param("id")
	var body struct {
		Chapter int32 `json:"chapter" binding:"required,gt=0"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(400, gin.H{"error": "invalid input"})
		return
	}

	m, err := h.catalog.UpdateChapters(c.Request.Context(), id, body.Chapter) // gRPC
	if err != nil {
		switch status.Code(err) {
		case codes.NotFound:
			c.JSON(404, gin.H{"error": "manga not found"})
		case codes.InvalidArgument:
			c.JSON(400, gin.H{"error": status.Convert(err).Message()})
		case codes.DeadlineExceeded, codes.Unavailable:
			c.JSON(503, gin.H{"error": "catalog service unavailable"})
		default:
			c.JSON(500, gin.H{"error": "internal error"})
		}
		return
	}

	h.notifier.NotifyNewChapter(id, int(m.TotalChapters)) // only after success
	c.JSON(200, m)
}
