package handler

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"mangahub/internal/backend/catalogclient"
	"mangahub/internal/backend/middleware"
	"mangahub/internal/backend/service"
)

type LibraryHandler struct {
	library *service.LibraryService
}

func NewLibraryHandler(library *service.LibraryService) *LibraryHandler {
	return &LibraryHandler{library: library}
}

func (h *LibraryHandler) List(c *gin.Context) {
	userID := c.GetInt64(middleware.ContextUserIDKey)
	entries, err := h.library.List(c.Request.Context(), userID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load library"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": entries})
}

type addLibraryRequest struct {
	MangaID string `json:"manga_id" binding:"required"`
	Status  string `json:"status" binding:"required"`
}

func (h *LibraryHandler) Add(c *gin.Context) {
	var req addLibraryRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "manga_id and status are required"})
		return
	}

	userID := c.GetInt64(middleware.ContextUserIDKey)
	entry, err := h.library.Add(c.Request.Context(), userID, req.MangaID, req.Status)
	if err != nil {
		switch {
		case errors.Is(err, service.ErrInvalidInput), errors.Is(err, service.ErrInvalidStatus):
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		case errors.Is(err, service.ErrLibraryEntryExists):
			c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
		default:
			code, msg := catalogclient.MapError(err)
			c.JSON(code, gin.H{"error": msg})
		}
		return
	}

	c.JSON(http.StatusCreated, entry)
}

type updateProgressRequest struct {
	Chapter *int `json:"chapter" binding:"required"`
}

func (h *LibraryHandler) UpdateProgress(c *gin.Context) {
	var req updateProgressRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.Chapter == nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "chapter is required"})
		return
	}

	userID := c.GetInt64(middleware.ContextUserIDKey)
	mangaID := c.Param("mangaId")

	entry, err := h.library.UpdateProgress(c.Request.Context(), userID, mangaID, *req.Chapter)
	if err != nil {
		switch {
		case errors.Is(err, service.ErrInvalidChapter):
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		case errors.Is(err, service.ErrLibraryEntryMissing):
			c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
		default:
			code, msg := catalogclient.MapError(err)
			c.JSON(code, gin.H{"error": msg})
		}
		return
	}

	c.JSON(http.StatusOK, entry)
}
