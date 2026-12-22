package main

import (
	"log"
	"net/http"
	"os"
	"time"

	"musitify/internal/config"
	"musitify/internal/handler"
)

func main() {
	// All timestamps are millis since epoch, UTC.
	time.Local = time.UTC

	cfg := config.Load()

	mux := http.NewServeMux()
	handler.Register(mux)

	log.Printf("listening on %s", cfg.Addr)
	if err := http.ListenAndServe(cfg.Addr, mux); err != nil {
		log.Println(err)
		os.Exit(1)
	}
}
