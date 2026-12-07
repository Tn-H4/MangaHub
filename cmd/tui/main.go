package main

import (
	"log"
	"os"

	"mangahub/internal/tui"
	"mangahub/internal/tui/api"
	"mangahub/internal/tui/session"
)

func main() {
	baseURL := os.Getenv("BACKEND_URL")
	if baseURL == "" {
		baseURL = "http://localhost:8080"
	}

	sess := session.New(baseURL)
	client := api.New(sess)
	app := tui.NewApp(sess, client)

	if err := app.Run(); err != nil {
		log.Fatalf("run tui: %v", err)
	}
}
