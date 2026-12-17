package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"jumai/internal/api"
	"jumai/internal/engine"
	"jumai/internal/sse"
	"jumai/internal/store"
	"jumai/internal/worker"
)

func main() {
	addr := flag.String("addr", envOrDefault("JUMAI_ADDR", ":8080"), "HTTP listen address")
	dataDir := flag.String("data", envOrDefault("JUMAI_DATA_DIR", "./data"), "SQLite database directory")
	webDist := flag.String("web", envOrDefault("JUMAI_WEB_DIST", "./web/dist"), "Compiled React SPA dist directory")
	postersDir := flag.String("posters", envOrDefault("JUMAI_POSTERS_DIR", "./web/public/posters"), "Poster static images directory")
	migrateOnly := flag.Bool("migrate", false, "Run database migrations and exit")
	flag.Parse()

	st, err := store.Open(*dataDir)
	if err != nil {
		log.Fatalf("初始化存储引擎失败: %v", err)
	}
	defer func() { _ = st.Close() }()

	hub := sse.NewHub()
	svc, err := engine.NewService(st, hub)
	if err != nil {
		log.Fatalf("加载剧脉核心服务失败: %v", err)
	}
	if *migrateOnly {
		boot := svc.GetBootstrapPayload()
		fmt.Printf("数据库迁移完成：当前已配置 %d 个真实索引源 (%s)\n", len(boot.Workspace.Indexers), st.Path())
		return
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	sched := worker.NewScheduler(svc)
	sched.Start(ctx)

	absDist, _ := filepath.Abs(*webDist)
	absPosters, _ := filepath.Abs(*postersDir)
	handler := api.NewServer(svc, hub, absDist, absPosters)

	srv := &http.Server{
		Addr:              *addr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		sigCh := make(chan os.Signal, 1)
		signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
		<-sigCh
		log.Println("正在优雅关闭剧脉服务...")
		cancel()
		shutCtx, shutCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer shutCancel()
		_ = srv.Shutdown(shutCtx)
	}()

	fmt.Printf("============================================================\n")
	fmt.Printf("  剧脉 (Jumai) 剧集自动化管理平台 · Go + React 全栈版\n")
	fmt.Printf("  监听地址 : http://localhost%s\n", normalizeDisplayAddr(*addr))
	fmt.Printf("  存储引擎 : %s (%s)\n", st.EngineName(), st.Path())
	fmt.Printf("============================================================\n")

	serveErr := srv.ListenAndServe()
	cancel()
	sched.Wait()
	drainCtx, drainCancel := context.WithTimeout(context.Background(), 5*time.Second)
	svc.Shutdown(drainCtx)
	drainCancel()
	if serveErr != nil && serveErr != http.ErrServerClosed {
		_ = st.Close()
		log.Fatalf("HTTP 服务异常退出: %v", serveErr)
	}
}

func envOrDefault(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func normalizeDisplayAddr(addr string) string {
	if len(addr) > 0 && addr[0] == ':' {
		return addr
	}
	return ":" + addr
}
