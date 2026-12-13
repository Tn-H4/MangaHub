package backend

import (
	"github.com/gin-gonic/gin"

	"mangahub/internal/backend/catalogclient"
	"mangahub/internal/backend/handler"
	"mangahub/internal/backend/middleware"
	"mangahub/internal/backend/service"
	"mangahub/internal/backend/ws"
)

type RouterDeps struct {
	AuthService     *service.AuthService
	LibraryService  *service.LibraryService
	CatalogClient   *catalogclient.Client
	MangaCache      service.MangaCache
	ReleaseNotifier service.ReleaseNotifier
	WSHub           *ws.Hub
}

func NewRouter(deps RouterDeps) *gin.Engine {
	r := gin.Default()

	authHandler := handler.NewAuthHandler(deps.AuthService)
	mangaHandler := handler.NewMangaHandler(deps.CatalogClient, deps.MangaCache)
	libraryHandler := handler.NewLibraryHandler(deps.LibraryService)
	adminHandler := handler.NewAdminHandler(deps.CatalogClient, deps.MangaCache, deps.ReleaseNotifier)
	wsHandler := handler.NewWSHandler(deps.WSHub)

	api := r.Group("/api")
	{
		api.GET("/health", handler.Health)

		auth := api.Group("/auth")
		{
			auth.POST("/register", authHandler.Register)
			auth.POST("/login", authHandler.Login)
		}

		protected := api.Group("")
		protected.Use(middleware.Auth(deps.AuthService))
		{
			protected.GET("/manga", mangaHandler.Search)
			protected.GET("/manga/:id", mangaHandler.GetByID)

			protected.GET("/library", libraryHandler.List)
			protected.POST("/library", libraryHandler.Add)
			protected.PUT("/library/:mangaId/progress", libraryHandler.UpdateProgress)

			admin := protected.Group("/admin")
			admin.Use(middleware.RequireAdmin())
			{
				admin.POST("/manga/:id/release", adminHandler.Release)
				admin.POST("/createmanga", adminHandler.CreateManga)
			}
		}

	}

	r.GET("/ws", middleware.Auth(deps.AuthService), wsHandler.ServeWS)

	return r
}
