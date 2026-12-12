package main

import (
	"flag"
	"log"
	"os"

	"mangahub/internal/tui"
)

func main() {
	httpURL := flag.String("http", getEnv("MANGAHUB_HTTP", "http://localhost:8080"), "Backend HTTP base URL")
	tcpAddr := flag.String("tcp", getEnv("MANGAHUB_TCP", "localhost:9090"), "Backend TCP progress hub address")
	udpAddr := flag.String("udp", getEnv("MANGAHUB_UDP", "localhost:9091"), "Backend UDP broadcaster address")
	flag.Parse()

	app := tui.NewApp(*httpURL, *tcpAddr, *udpAddr)
	if err := app.Run(); err != nil {
		log.Fatalf("tui error: %v", err)
	}
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
