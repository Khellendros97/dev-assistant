// Command dev-assistant runs the web application and the MCP server.
package main

import (
	"context"
	"errors"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"dev-assistant/internal/artifacts"
	"dev-assistant/internal/config"
	"dev-assistant/internal/httpapi"
	"dev-assistant/internal/mcpapi"
	"dev-assistant/internal/service"
	"dev-assistant/internal/store"
	"dev-assistant/web"
)

const version = "0.1.0"

func main() {
	log.SetFlags(log.LstdFlags)
	if err := run(); err != nil {
		log.Fatalf("启动失败：%v", err)
	}
}

func run() error {
	cfg := config.Load()
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		return err
	}
	st, err := store.Open(cfg.DBPath())
	if err != nil {
		return err
	}
	defer st.Close()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	svc := service.New(st, nil, cfg)
	boot, err := svc.Bootstrap(ctx)
	if err != nil {
		return err
	}
	arts, err := artifacts.NewStore(cfg.ArtifactsDir(), boot.Secret)
	if err != nil {
		return err
	}
	svc.SetArtifacts(arts)
	if boot.Password != "" || boot.Token != "" {
		log.Printf("首次启动：登录口令与 MCP 令牌已生成并写入 %s", cfg.CredentialsPath())
	}

	var webFS fs.FS = web.Dist()
	if dir := strings.TrimSpace(os.Getenv("DEV_ASSISTANT_WEB_DIR")); dir != "" {
		if abs, err := filepath.Abs(dir); err == nil {
			dir = abs
		}
		webFS = os.DirFS(dir)
		log.Printf("前端静态文件从磁盘目录 %s 读取", dir)
	}

	api := httpapi.New(svc, mcpapi.Tools(), webFS, version)
	mcp := mcpapi.Handler(svc, version)

	mux := http.NewServeMux()
	mux.Handle("/mcp", mcp)
	mux.Handle("/mcp/", mcp)
	mux.Handle("/", api)

	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           mux,
		ReadHeaderTimeout: 15 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	errCh := make(chan error, 1)
	go func() {
		log.Printf("开发助手已启动，监听 %s，数据目录 %s", cfg.Addr, cfg.DataDir)
		log.Printf("MCP 端点：%s", svc.DefaultEndpoint())
		err := srv.ListenAndServe()
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
			return
		}
		errCh <- nil
	}()
	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
	}
	log.Print("正在关闭服务…")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return err
	}
	return <-errCh
}
