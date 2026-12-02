// Command api menjalankan layanan artikel (HTTP/JSON).
//
// Konfigurasi lewat environment:
//
//	ARTICLE_DSN   wajib, DSN Postgres
//	ARTICLE_ADDR  alamat dengar (bawaan ":8080")
//	ARTICLE_CACHE_TTL  TTL cache GET /articles sebagai durasi Go (bawaan "5s"; "0" mematikan cache).
//	              Kapasitas cache (512 entri, 64 MiB terhitung, 1 MiB per entri) sengaja konstanta, bukan konfigurasi.
//
// "api -healthcheck" memeriksa GET /healthz pada ARTICLE_ADDR lalu keluar (untuk HEALTHCHECK container
// berbasis scratch yang tidak punya curl).
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"article-be/internal/article"
	"article-be/internal/article/postgres"
	"article-be/internal/cache"
	"article-be/internal/transport/httpapi"
)

func main() {
	healthcheck := flag.Bool("healthcheck", false, "periksa /healthz lalu keluar")
	flag.Parse()

	addr := os.Getenv("ARTICLE_ADDR")
	if addr == "" {
		addr = ":8080"
	}
	if *healthcheck {
		os.Exit(runHealthcheck(addr))
	}

	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(log, addr); err != nil {
		log.Error("layanan berhenti karena galat", slog.String("error", err.Error()))
		os.Exit(1)
	}
}

func run(log *slog.Logger, addr string) error {
	dsn := os.Getenv("ARTICLE_DSN")
	if dsn == "" {
		return errors.New("ARTICLE_DSN belum diset")
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	pool, err := postgres.NewPool(ctx, dsn)
	if err != nil {
		return err
	}
	defer pool.Close()

	pingCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	err = pool.Ping(pingCtx)
	cancel()
	if err != nil {
		return fmt.Errorf("database tidak terjangkau: %w", err)
	}

	listCache, err := newListCache(log)
	if err != nil {
		return err
	}

	srv := &http.Server{
		Addr: addr,
		Handler: httpapi.New(httpapi.Config{
			Service:   article.NewService(postgres.NewStore(pool)),
			ListCache: listCache,
			Ready:     pool.Ping,
			Logger:    log,
		}),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return ctx },
	}

	errc := make(chan error, 1)
	go func() {
		log.Info("layanan mulai", slog.String("addr", addr))
		errc <- srv.ListenAndServe()
	}()

	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
		log.Info("menerima sinyal berhenti; menunggu permintaan berjalan selesai")
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shutdown: %w", err)
	}
	log.Info("layanan berhenti")
	return nil
}

// newListCache membuat cache daftar artikel dengan batas bawaan proyek. Mengembalikan nil (tanpa cache) bila
// ARTICLE_CACHE_TTL bernilai 0.
func newListCache(log *slog.Logger) (*cache.Cache, error) {
	cfg := cache.DefaultConfig()
	if raw := os.Getenv("ARTICLE_CACHE_TTL"); raw != "" {
		ttl, err := time.ParseDuration(raw)
		if err != nil || ttl < 0 {
			return nil, fmt.Errorf("ARTICLE_CACHE_TTL %q bukan durasi yang valid", raw)
		}
		if ttl == 0 {
			log.Info("cache daftar artikel dimatikan (ARTICLE_CACHE_TTL=0)")
			return nil, nil
		}
		cfg.TTL = ttl
	}
	c, err := cache.New(cfg)
	if err != nil {
		return nil, err
	}
	log.Info("cache daftar artikel aktif",
		slog.Duration("ttl", cfg.TTL), slog.Int("max_entries", cfg.MaxEntries),
		slog.Int64("max_bytes", cfg.MaxBytes), slog.Int("max_entry_bytes", cfg.MaxEntryBytes))
	return c, nil
}

func runHealthcheck(addr string) int {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		fmt.Fprintln(os.Stderr, "ARTICLE_ADDR tidak valid:", err)
		return 2
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get("http://" + net.JoinHostPort(host, port) + "/healthz")
	if err != nil {
		fmt.Fprintln(os.Stderr, "healthcheck gagal:", err)
		return 1
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		fmt.Fprintln(os.Stderr, "healthcheck: status", resp.StatusCode)
		return 1
	}
	return 0
}
