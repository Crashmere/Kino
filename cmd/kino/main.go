package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/Crashmere/Kino/internal/config"
	"github.com/Crashmere/Kino/internal/ingest"
	"github.com/Crashmere/Kino/internal/jobs"
	"github.com/Crashmere/Kino/internal/media"
	"github.com/Crashmere/Kino/internal/server"
	"github.com/Crashmere/Kino/internal/store"
	"github.com/Crashmere/Kino/web"
)

var version = "0.2.0"

func envOr(name, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(name)); v != "" {
		return v
	}
	return fallback
}

func main() {
	log.SetFlags(log.LstdFlags | log.LUTC)
	if err := run(); err != nil {
		log.Print(err)
		os.Exit(1)
	}
}

func run() error {
	if len(os.Args) < 2 {
		return fmt.Errorf("usage: kino serve [--addr 127.0.0.1:18091] [--data /opt/kino/data] [--prefix /kino/] | kino check --data /opt/kino/data")
	}
	cmd := os.Args[1]
	fsFlags := flag.NewFlagSet(cmd, flag.ContinueOnError)
	dataDir := fsFlags.String("data", envOr("KINO_DATA_DIR", "./data"), "Application data root containing the 5 managed directories")
	addr := fsFlags.String("addr", envOr("KINO_ADDR", "127.0.0.1:18091"), "HTTP listen address")
	prefixRaw := fsFlags.String("prefix", envOr("KINO_PREFIX", "/kino/"), "URL prefix")
	full := fsFlags.Bool("full", false, "Run full SQLite integrity check")
	if err := fsFlags.Parse(os.Args[2:]); err != nil {
		return err
	}

	prefix, err := config.NormalizePrefix(*prefixRaw)
	if err != nil {
		return err
	}
	cfg := config.Config{
		Addr:        *addr,
		DataDir:     *dataDir,
		Prefix:      prefix,
		Origins:     config.ParseCSVEnv("KINO_ORIGINS", nil),
		IngestToken: strings.TrimSpace(os.Getenv("KINO_INGEST_TOKEN")),
		CurioURL:    strings.TrimSpace(os.Getenv("KINO_CURIO_URL")),
		YuyanURL:    strings.TrimSpace(os.Getenv("KINO_YUYAN_URL")),
		BrowseRoots: config.ParseCSVEnv("KINO_BROWSE_ROOTS", []string{"/mnt", "/media", "/root"}),
		Version:     version,
	}

	if cmd == "check" {
		st, err := store.OpenReadOnly(cfg)
		if err != nil {
			return err
		}
		defer st.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		res, err := st.Check(ctx, *full)
		if err != nil {
			return err
		}
		res["version"] = version
		return json.NewEncoder(os.Stdout).Encode(res)
	}
	if cmd != "serve" {
		return fmt.Errorf("unknown command: %s", cmd)
	}

	st, err := store.Open(cfg)
	if err != nil {
		return err
	}
	defer st.Close()

	assets, err := fs.Sub(web.Files, "dist")
	if err != nil {
		return err
	}

	gpuSlots := st.GetIntSetting(context.Background(), "gpu_live_slots", 2)
	gpuMgr := media.NewGPUManager(gpuSlots)
	hlsMgr := media.NewHLSManager(cfg, st, gpuMgr)
	ingSvc := ingest.NewService(cfg, st)
	jobRunner := jobs.NewRunner(cfg, st, ingSvc, gpuMgr, hlsMgr)
	jobRunner.Start()

	handler := server.NewHandler(cfg, st, ingSvc, hlsMgr, gpuMgr, assets)
	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           handler,
		ReadHeaderTimeout: 15 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	errCh := make(chan error, 1)
	go func() {
		log.Printf("[kino] listening on http://%s%s (data=%s, version=%s)", cfg.Addr, cfg.Prefix, cfg.DataDir, cfg.Version)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		hlsMgr.Shutdown()
		jobRunner.Stop()
		return err
	case sig := <-sigCh:
		log.Printf("[kino] received %s, shutting down cleanly...", sig)
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		shutdownErr := srv.Shutdown(ctx)
		hlsMgr.Shutdown()
		jobRunner.Stop()
		return shutdownErr
	}
}
