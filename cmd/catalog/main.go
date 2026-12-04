package main

import (
	"context"
	"log"
	"net"

	"google.golang.org/grpc"

	"mangahub/gen/catalogpb"
	"mangahub/internal/catalog"
	catalogdb "mangahub/internal/catalog/db"
	"mangahub/internal/config"
)

func main() {
	cfg := config.Load()

	repo, err := catalogdb.Open(cfg.CatalogDBPath)
	if err != nil {
		log.Fatalf("open catalog db: %v", err)
	}
	defer repo.Close()

	seeded, err := catalogdb.SeedIfEmpty(context.Background(), repo, cfg.SeedPath)
	if err != nil {
		log.Fatalf("seed catalog db: %v", err)
	}
	if seeded > 0 {
		log.Printf("seeded %d manga from %s", seeded, cfg.SeedPath)
	}

	lis, err := net.Listen("tcp", cfg.GRPCAddr)
	if err != nil {
		log.Fatalf("listen %s: %v", cfg.GRPCAddr, err)
	}

	grpcServer := grpc.NewServer()
	catalogpb.RegisterCatalogServiceServer(grpcServer, catalog.NewServer(repo))

	log.Printf("catalog gRPC server listening on %s", cfg.GRPCAddr)
	if err := grpcServer.Serve(lis); err != nil {
		log.Fatalf("serve gRPC: %v", err)
	}
}
