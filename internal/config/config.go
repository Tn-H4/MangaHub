package config

import (
	"bufio"
	"os"
	"strings"
)

// Config holds runtime settings loaded from environment variables (and optional .env file).
type Config struct {
	HTTPAddr          string
	TCPAddr           string
	UDPAddr           string
	GRPCAddr          string
	CatalogGRPCTarget string
	BackendDBPath     string
	CatalogDBPath     string
	SeedPath          string
	JWTSecret         string
}

// Load reads an optional .env file in the working directory and populates Config
// from environment variables with defaults matching .env.example.
func Load() Config {
	loadDotEnv(".env")

	return Config{
		HTTPAddr:          getEnv("HTTP_ADDR", ":8080"),
		TCPAddr:           getEnv("TCP_ADDR", ":9090"),
		UDPAddr:           getEnv("UDP_ADDR", ":9091"),
		GRPCAddr:          getEnv("GRPC_ADDR", ":9092"),
		CatalogGRPCTarget: getEnv("CATALOG_GRPC_TARGET", "localhost:9092"),
		BackendDBPath:     getEnv("BACKEND_DB_PATH", "./data/backend.db"),
		CatalogDBPath:     getEnv("CATALOG_DB_PATH", "./data/catalog.db"),
		SeedPath:          getEnv("SEED_PATH", "./data/manga_seed.json"),
		JWTSecret:         getEnv("JWT_SECRET", "change-me"),
	}
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// loadDotEnv loads KEY=VALUE lines from path without overwriting existing env vars.
func loadDotEnv(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.Trim(strings.TrimSpace(v), `"'`)
		if k != "" && os.Getenv(k) == "" {
			_ = os.Setenv(k, v)
		}
	}
}
