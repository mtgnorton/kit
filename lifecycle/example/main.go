package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"time"

	"gitlab.fx696.com/trade/kit/lifecycle"
	"gitlab.fx696.com/trade/kit/loglevel"
)

type stdLogger struct{}

func (stdLogger) Log(ctx context.Context, level loglevel.Level, msg string) {
	log.Printf("[%s] %s", level, msg)
}

type runnable struct {
	name string
	run  func(ctx context.Context) error
}

func (r runnable) Name() string {
	return r.name
}

func (r runnable) Run(ctx context.Context) error {
	return r.run(ctx)
}

type httpServerRunnable struct {
	server *http.Server
}

func (r httpServerRunnable) Name() string {
	return "http-server"
}

func (r httpServerRunnable) Run(ctx context.Context) error {
	err := r.server.ListenAndServe()
	if err == http.ErrServerClosed {
		return nil
	}
	return err
}

func (r httpServerRunnable) Cleanup(ctx context.Context) error {
	return r.server.Shutdown(ctx)
}

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintln(w, "hello")
	})

	server := &http.Server{
		Addr:    ":8080",
		Handler: mux,
	}

	m := lifecycle.NewManager(
		lifecycle.WithShutdownTimeout(15*time.Second),
		lifecycle.WithLogger(stdLogger{}),
	)

	m.Register(httpServerRunnable{server: server})

	m.Register(runnable{
		name: "ticker-worker",
		run: func(ctx context.Context) error {
			ticker := time.NewTicker(2 * time.Second)
			defer ticker.Stop()

			for {
				select {
				case <-ctx.Done():
					return nil
				case <-ticker.C:
					log.Println("background worker tick")
				}
			}
		},
	})

	if err := m.Start(context.Background()); err != nil {
		log.Fatalf("lifecycle exit with error: %v", err)
	}
	log.Println("bye")
}
