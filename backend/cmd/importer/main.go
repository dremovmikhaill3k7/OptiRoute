package main

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/sethvargo/go-envconfig/v2"
	"github.com/uptrace/bun/driver/pgdriver"

	"optiroute/internal/config"
	"optiroute/internal/osmimport"
	"optiroute/internal/store"
)

func main() {
	ctx := context.Background()
	var cfg config.ImporterConfig
	if err := envconfig.Process(ctx, &cfg); err != nil {
		fatal("invalid configuration", err)
	}
	if err := ensureExtract(ctx, cfg.OSMURL, cfg.OSMPath); err != nil {
		fatal("failed to prepare OSM extract", err)
	}

	db := sql.OpenDB(pgdriver.NewConnector(
		pgdriver.WithDSN(cfg.DatabaseURL),
		pgdriver.WithReadTimeout(cfg.DatabaseReadTimeout),
	))
	defer db.Close()
	if err := waitForDatabase(ctx, db, 90*time.Second); err != nil {
		fatal("database is unavailable", err)
	}
	if err := store.New(db).ApplyMigrations(ctx, cfg.MigrationsPath); err != nil {
		fatal("failed to apply migrations", err)
	}

	job := osmimport.New(db, osmimport.Config{
		Path: cfg.OSMPath, DecoderWorkers: cfg.DecoderWorkers, NodeBatchSize: cfg.NodeBatchSize,
		WayBatchSize: cfg.WayBatchSize, Force: cfg.Force,
	})
	if err := job.Run(ctx); err != nil {
		fatal("OSM import failed", err)
	}
}

func ensureExtract(ctx context.Context, url, path string) error {
	if info, err := os.Stat(path); err == nil && info.Size() > 0 {
		slog.Info("using existing OSM extract", "path", path, "size_mb", info.Size()/1024/1024)
		return nil
	}
	if url == "" {
		return fmt.Errorf("file %s does not exist and OSM_URL is empty", path)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	temporary := path + ".part"
	file, err := os.Create(temporary)
	if err != nil {
		return err
	}
	success := false
	defer func() {
		file.Close()
		if !success {
			_ = os.Remove(temporary)
		}
	}()

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode >= 300 {
		return fmt.Errorf("download returned %s", response.Status)
	}
	slog.Info("downloading OSM extract", "url", url, "size_mb", response.ContentLength/1024/1024)
	written, err := io.Copy(file, response.Body)
	if err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	if written == 0 {
		return fmt.Errorf("downloaded file is empty")
	}
	if err := os.Rename(temporary, path); err != nil {
		return err
	}
	success = true
	slog.Info("OSM extract downloaded", "path", path, "size_mb", written/1024/1024)
	return nil
}

func waitForDatabase(ctx context.Context, db *sql.DB, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		if err := db.PingContext(ctx); err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

func fatal(message string, err error) {
	slog.Error(message, "error", err)
	os.Exit(1)
}
