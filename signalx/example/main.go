package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"time"

	"gitlab.fx696.com/trade/kit/signalx"
)

func main() {
	// 模拟一个 HTTP server
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintln(w, "hello")
	})
	server := &http.Server{Addr: ":8080", Handler: mux}

	// 创建 Shutdown 管理器
	s := signalx.New(
		signalx.WithTimeout(15*time.Second),
		signalx.WithLogger(log.Printf),
		// hooks 按 LIFO 执行: HTTP 先停, 再关 DB, 最后关 Redis
		signalx.WithHook("redis", func(ctx context.Context) error {
			log.Println("closing redis...")
			// redisCli.Close()
			return nil
		}),
		signalx.WithHook("database", func(ctx context.Context) error {
			log.Println("closing database...")
			// sqlDB.Close()
			return nil
		}),
		signalx.WithHook("http-server", func(ctx context.Context) error {
			return server.Shutdown(ctx)
		}),
	)

	// 启动 HTTP server (非阻塞)
	go func() {
		log.Printf("server listening on %s", server.Addr)
		if err := server.ListenAndServe(); err != http.ErrServerClosed {
			log.Fatal(err)
		}
	}()

	// 阻塞等待 SIGTERM / SIGINT，收到后执行 hooks
	if err := s.Wait(context.Background()); err != nil {
		log.Fatalf("shutdown error: %v", err)
	}
	log.Println("bye")
}
