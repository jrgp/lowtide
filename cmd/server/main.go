package main

import (
	"context"
	"flag"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"lowtide/internal/server"
	"lowtide/internal/storage"
	"lowtide/internal/web"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:8080", "HTTP listen address (host:port)")
	dbPath := flag.String("db", "lowtide.db", "SQLite database path")
	origin := flag.String("origin", "", "exact external origin, e.g. https://game.example.org")
	flag.Parse()
	if err := server.ValidOrigin(*origin); err != nil {
		log.Fatal(err)
	}
	static, err := web.Handler()
	if err != nil {
		log.Fatal(err)
	}
	db, err := storage.Open(*dbPath)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	s := server.New(db, static, *origin)
	listener, err := net.Listen("tcp", *addr)
	if err != nil {
		log.Fatal(err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	httpServer := &http.Server{Handler: s.Handler(), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second, WriteTimeout: 12 * time.Second, MaxHeaderBytes: 16 << 10}
	done := make(chan struct{})
	go func() { s.Run(ctx); close(done) }()
	url := *origin
	if url == "" {
		url = "http://" + listener.Addr().String()
	}
	log.Printf("Lowtide is ready at %s", url)
	failure := make(chan error, 1)
	go func() { failure <- httpServer.Serve(listener) }()
	select {
	case <-ctx.Done():
	case err := <-failure:
		log.Printf("HTTP server: %v", err)
		stop()
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := httpServer.Shutdown(shutdown); err != nil {
		log.Printf("shutdown: %v", err)
	}
	<-done
}
