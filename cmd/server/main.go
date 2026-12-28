package main

import (
	"context"
	"fmt"
	"log"

	"github.com/zoff-music/vibes-backend/config"
	"github.com/zoff-music/vibes-backend/server"
)

// @title			Vibes API
// @version		1.0
// @description	Backend API for Vibes rooms, queues, playback, providers, casting, and admin tools.
// @BasePath		/
func main() {
	err := run()
	if err != nil {
		log.Fatalf("Server stopped: %v", err)
	}
}

func run() error {
	log.Println("Starting ...")

	ctx := context.Background()
	serverConfig, err := config.LoadConfig()
	if err != nil {
		return fmt.Errorf("error loading config: %w", err)
	}

	if serverConfig.Debug {
		log.Println("Debug logging enabled")
	}

	var s server.Server

	err = s.Create(ctx, serverConfig)
	if err != nil {
		return fmt.Errorf("error creating server: %w", err)
	}

	errc := make(chan error)
	go s.Serve(ctx, errc)

	err = <-errc
	if err != nil {
		return fmt.Errorf("error serving: %w", err)
	}

	return nil
}
