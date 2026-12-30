package main

import (
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"privatechat/internal/api"
	"privatechat/internal/auth"
	"privatechat/internal/config"
	"privatechat/internal/store"
)

//go:embed all:dist
var embeddedDist embed.FS

func main() {
	cfgPath := flag.String("config", "config.yaml", "path to config yaml")
	listenFlag := flag.String("listen", "", "override listen address (e.g. 127.0.0.1:8090)")
	dataDirFlag := flag.String("data", "", "override data directory")
	publishRelease := flag.String("publish-release", "", "publish an installer (.exe/.msi) into local release DB and exit")
	releaseVersion := flag.String("release-version", "", "semver version for -publish-release (e.g. 3.0.1)")
	releaseTitle := flag.String("release-title", "", "release title for -publish-release")
	releaseNotesFile := flag.String("release-notes-file", "", "UTF-8 text file containing release notes")
	releasePlatform := flag.String("release-platform", "windows-x64", "platform for -publish-release")
	releaseMandatory := flag.Bool("release-mandatory", false, "mark release mandatory")
	flag.Parse()

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		log.Fatalf("load config failed: %v", err)
	}
	if *listenFlag != "" {
		cfg.ListenAddr = *listenFlag
	}
	if *dataDirFlag != "" {
		cfg.DataDir = *dataDirFlag
	}

	st, err := store.Open(cfg.DBPath(), cfg.FilesDir())
	if err != nil {
		log.Fatalf("open sqlite store failed: %v", err)
	}
	defer func() { _ = st.Close() }()

	if strings.TrimSpace(*publishRelease) != "" {
		if err := runPublishReleaseCLI(st, cfg.KeepReleases, *publishRelease, *releaseVersion, *releaseTitle, *releaseNotesFile, *releasePlatform, *releaseMandatory); err != nil {
			log.Fatalf("publish release failed: %v", err)
		}
		return
	}

	// Initial expired cleanup on startup (messages/files/sessions + residual release installers)
	if res, err := st.CleanupExpired(); err == nil && (res.DeletedMessages > 0 || res.DeletedFiles > 0 || res.DeletedSessions > 0) {
		log.Printf("[cleanup] startup removed msgs=%d files=%d sessions=%d freed=%dB",
			res.DeletedMessages, res.DeletedFiles, res.DeletedSessions, res.FreedBytes)
	}
	if rres, err := st.CleanupReleases(cfg.KeepReleases); err == nil && (rres.DeletedReleases > 0 || rres.DeletedOrphans > 0 || rres.DeletedTemps > 0) {
		log.Printf("[cleanup-releases] startup removed releases=%d orphans=%d temps=%d freed=%dB",
			rres.DeletedReleases, rres.DeletedOrphans, rres.DeletedTemps, rres.FreedBytes)
	}

	var staticFS fs.FS
	if sub, err := fs.Sub(embeddedDist, "dist"); err == nil {
		if _, err := fs.Stat(sub, "index.html"); err == nil {
			staticFS = sub
		}
	}

	srv := api.NewServer(cfg, st, staticFS)

	// Background TTL sweeper (messages 24h, chat_media 24h, group_files 7d, residual releases)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	srv.StartGroupModuleLoops(ctx)
	go func() {
		ticker := time.NewTicker(time.Duration(cfg.CleanupIntervalSecs) * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				res, err := st.CleanupExpired()
				if err != nil {
					log.Printf("[cleanup] error: %v", err)
				} else if res.DeletedMessages > 0 || res.DeletedFiles > 0 || res.DeletedSessions > 0 {
					log.Printf("[cleanup] removed msgs=%d files=%d sessions=%d freed=%dB",
						res.DeletedMessages, res.DeletedFiles, res.DeletedSessions, res.FreedBytes)
				}
				if rres, err := st.CleanupReleases(srv.KeepReleases()); err == nil && (rres.DeletedReleases > 0 || rres.DeletedOrphans > 0 || rres.DeletedTemps > 0) {
					log.Printf("[cleanup-releases] removed releases=%d orphans=%d temps=%d freed=%dB",
						rres.DeletedReleases, rres.DeletedOrphans, rres.DeletedTemps, rres.FreedBytes)
				}
			}
		}
	}()
	httpSrv := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}

	go func() {
		log.Printf("PrivateChat Server V%s listening on http://%s (voice_mode=%s, web_client=%v)", config.AppVersion, cfg.ListenAddr, cfg.VoiceMode, cfg.EnableWebClient)
		log.Printf("Retention policy: messages=%dh | chat_media=%dh | group_files=%dd | cleanup=%ds",
			cfg.MsgTTLHours, cfg.MediaTTLHours, cfg.GroupFileTTLDays, cfg.CleanupIntervalSecs)
		log.Printf("Data directory: %s (DB: %s)", cfg.DataDir, cfg.DBPath())
		if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("server failed: %v", err)
		}
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	<-sigCh
	cancel()
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer shutdownCancel()
	_ = httpSrv.Shutdown(shutdownCtx)
	srv.Close()
	log.Println("PrivateChat stopped gracefully.")
}

func runPublishReleaseCLI(st *store.Store, keepReleases int, srcPath, rawVer, title, notesFile, platform string, mandatory bool) error {
	ver, ok := store.NormalizeSemver(rawVer)
	if !ok {
		return fmt.Errorf("invalid -release-version %q (expected X.Y.Z)", rawVer)
	}
	if platform == "" {
		platform = "windows-x64"
	}
	if strings.TrimSpace(title) == "" {
		title = "PrivateChat V" + ver
	}
	var notes string
	if strings.TrimSpace(notesFile) != "" {
		b, err := os.ReadFile(notesFile)
		if err != nil {
			return fmt.Errorf("read notes file: %w", err)
		}
		notes = strings.TrimSpace(strings.TrimPrefix(string(b), "\uFEFF"))
	}
	in, err := os.Open(srcPath)
	if err != nil {
		return fmt.Errorf("open installer: %w", err)
	}
	defer func() { _ = in.Close() }()

	origName := filepath.Base(srcPath)
	ext := strings.ToLower(filepath.Ext(origName))
	if ext != ".exe" && ext != ".msi" && ext != ".apk" {
		return fmt.Errorf("installer must be .exe, .msi or .apk, got %q", ext)
	}
	relDir := st.ReleasesDir()
	if err := os.MkdirAll(relDir, 0o755); err != nil {
		return fmt.Errorf("mkdir releases dir: %w", err)
	}
	storageName := fmt.Sprintf("v%s_%s%s", ver, auth.RandomID("rel_"), ext)
	tmpPath := filepath.Join(relDir, storageName+".tmp")
	finalPath := filepath.Join(relDir, storageName)

	out, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return fmt.Errorf("create temp installer: %w", err)
	}
	h := sha256.New()
	written, copyErr := io.Copy(io.MultiWriter(out, h), in)
	closeErr := out.Close()
	if copyErr != nil || closeErr != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("copy installer: %v / %v", copyErr, closeErr)
	}
	if err := os.Rename(tmpPath, finalPath); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("rename installer: %w", err)
	}

	sumHex := hex.EncodeToString(h.Sum(nil))
	ownerID := st.EnsureServerOwnerID()
	rel, err := st.CreateAppRelease(ver, strings.TrimSpace(title), notes, platform, origName, storageName, written, sumHex, mandatory, ownerID)
	if err != nil {
		_ = os.Remove(finalPath)
		return fmt.Errorf("create app release record: %w", err)
	}
	cleaned, _ := st.CleanupReleases(keepReleases)
	summary, _ := json.Marshal(map[string]any{
		"ok":      true,
		"release": rel,
		"cleaned": cleaned,
	})
	fmt.Println(string(summary))
	return nil
}
