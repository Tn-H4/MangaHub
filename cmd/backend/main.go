package main

import (
	"log"

	"mangahub/internal/backend"
	"mangahub/internal/backend/catalogclient"
	backenddb "mangahub/internal/backend/db"
	"mangahub/internal/backend/repository"
	"mangahub/internal/backend/service"
	"mangahub/internal/backend/udp"
	"mangahub/internal/backend/ws"
	"mangahub/internal/config"
)

func main() {
	cfg := config.Load()

	sqlDB, err := backenddb.Open(cfg.BackendDBPath)
	if err != nil {
		log.Fatalf("open backend db: %v", err)
	}
	defer sqlDB.Close()

	catClient, err := catalogclient.Dial(cfg.CatalogGRPCTarget)
	if err != nil {
		log.Fatalf("dial catalog gRPC %s: %v", cfg.CatalogGRPCTarget, err)
	}
	defer catClient.Close()

	userRepo := repository.NewUserRepo(sqlDB)
	libraryRepo := repository.NewLibraryRepo(sqlDB)

	authSvc := service.NewAuthService(userRepo, cfg.JWTSecret)
	librarySvc := service.NewLibraryService(libraryRepo, catClient, service.NoopProgressNotifier{})

	hub := ws.NewHub()
	go hub.Run()

	udpHub, err := udp.New(cfg.UDPAddr, authSvc.VerifyToken) // ":9091"
	if err != nil {
		log.Fatal(err)
	}
	defer udpHub.Close()
	go udpHub.Run()

	router := backend.NewRouter(backend.RouterDeps{
		AuthService:     authSvc,
		LibraryService:  librarySvc,
		CatalogClient:   catClient,
		MangaCache:      service.NoopMangaCache{},
		ReleaseNotifier: udpHub,
		WSHub:           hub,
	})

	log.Printf("backend HTTP server listening on %s", cfg.HTTPAddr)
	if err := router.Run(cfg.HTTPAddr); err != nil {
		log.Fatalf("run HTTP server: %v", err)
	}
}
