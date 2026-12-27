package main

import (
	"fmt"
	"net/http"
	"os"
	"time"

	"ai-agent/server"
)

func main() {
	handler, err := server.Handler()
	if err != nil {
		fail(err)
	}
	address := os.Getenv("AI_AGENT_HTTP_ADDR")
	if address == "" {
		address = ":8080"
	}
	service := &http.Server{
		Addr:              address,
		Handler:           handler,
		ReadHeaderTimeout: 3 * time.Second,
		ReadTimeout:       5 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	if err := service.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		fail(err)
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}
