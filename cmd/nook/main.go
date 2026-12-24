package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/crypto/bcrypt"

	"nook/internal/api"
	"nook/internal/scanner"
	"nook/internal/store"
)

var version = "0.1.0"

func env(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func envBool(key string, def bool) bool {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return def
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return def
	}
	return b
}

func envInt(key string, def int) int {
	n, err := strconv.Atoi(strings.TrimSpace(os.Getenv(key)))
	if err != nil {
		return def
	}
	return n
}

func randomPassword() string {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return "nook-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	}
	s := base64.RawURLEncoding.EncodeToString(b)
	return s[:14]
}

func main() {
	var (
		port      = flag.Int("port", envInt("PORT", 25600), "HTTP listen port")
		host      = flag.String("host", env("HOST", ""), "HTTP listen address")
		dataDir   = flag.String("data-dir", env("DATA_DIR", "./data"), "directory for database and thumbnails")
		libDir    = flag.String("library-dir", env("LIBRARY_DIR", ""), "optional comics directory; a library is created automatically if missing")
		libName   = flag.String("library-name", env("LIBRARY_NAME", "漫画库"), "name of the auto-created library")
		adminMail = flag.String("admin-email", env("ADMIN_EMAIL", "admin@example.com"), "initial admin email (first run only)")
		adminPass = flag.String("admin-password", env("ADMIN_PASSWORD", ""), "initial admin password (first run only; auto-generated when empty)")
		scanStart = flag.Bool("scan-on-startup", envBool("SCAN_ON_STARTUP", false), "scan libraries in the background at startup")
		scanEvery = flag.Int("scan-interval-minutes", envInt("SCAN_INTERVAL_MINUTES", 0), "periodic rescan interval in minutes (0 disables)")
		autoLib   = flag.Bool("auto-library", envBool("AUTO_LIBRARY", env("LIBRARY_DIR", "") != ""), "automatically create a library for LIBRARY_DIR when no library with that root exists")
		showVer   = flag.Bool("version", false, "print version and exit")
	)
	flag.Parse()
	if *showVer {
		fmt.Println("nook", version)
		return
	}
	if *port <= 0 || *port > 65535 {
		log.Fatalf("invalid port %d", *port)
	}

	dataAbs, err := filepath.Abs(*dataDir)
	if err != nil {
		log.Fatalf("invalid data dir: %v", err)
	}
	if err := os.MkdirAll(dataAbs, 0o755); err != nil {
		log.Fatalf("cannot create data dir %s: %v", dataAbs, err)
	}
	// Nook was previously shipped as "komga-lite"; keep an existing database when upgrading.
	dbPath := filepath.Join(dataAbs, "nook.db")
	legacyPath := filepath.Join(dataAbs, "komga.db")
	if _, err := os.Stat(dbPath); os.IsNotExist(err) {
		if _, lerr := os.Stat(legacyPath); lerr == nil {
			_ = os.Rename(legacyPath, dbPath)
			_ = os.Rename(legacyPath+"-wal", dbPath+"-wal")
			_ = os.Rename(legacyPath+"-shm", dbPath+"-shm")
		}
	}
	st, err := store.Open(dbPath)
	if err != nil {
		log.Fatalf("cannot open database: %v", err)
	}
	defer st.Close()

	sc := scanner.New(st)
	srv := api.New(st, sc, api.Config{
		DataDir:      dataAbs,
		ServerName:   env("SERVER_NAME", "Nook"),
		Version:      version,
		ScanInterval: time.Duration(*scanEvery) * time.Minute,
	})

	// Initial admin bootstrap.
	users, err := st.CountUsers()
	if err != nil {
		log.Fatalf("cannot inspect users: %v", err)
	}
	if users == 0 {
		email := strings.TrimSpace(*adminMail)
		if email == "" {
			email = "admin@example.com"
		}
		pass := *adminPass
		generated := false
		if pass == "" {
			pass = randomPassword()
			generated = true
		}
		if len(pass) < 6 {
			log.Fatalf("ADMIN_PASSWORD must be at least 6 characters")
		}
		hash, err := bcrypt.GenerateFromPassword([]byte(pass), bcrypt.DefaultCost)
		if err != nil {
			log.Fatalf("cannot hash admin password: %v", err)
		}
		if _, err := st.CreateUser(email, string(hash), []string{"ADMIN"}); err != nil {
			log.Fatalf("cannot create admin user: %v", err)
		}
		log.Printf("Created initial admin account: %s", email)
		if generated {
			pwFile := filepath.Join(dataAbs, "initial-admin-password.txt")
			_ = os.WriteFile(pwFile, []byte(pass+"\n"), 0o600)
			log.Printf("Generated admin password: %s", pass)
			log.Printf("(also saved to %s — change it after first login)", pwFile)
		}
	}

	// Auto library for Docker volume mount.
	if *autoLib && strings.TrimSpace(*libDir) != "" {
		lib, err := srv.AutoCreateLibrary(*libName, *libDir)
		if err != nil {
			log.Printf("WARNING: auto library skipped: %v", err)
		} else {
			log.Printf("Library ready: %s -> %s", lib.Name, lib.Root)
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	srv.RunBackgroundTasks(ctx)

	if *scanStart {
		go func() {
			libs, err := st.ListLibraries()
			if err != nil {
				return
			}
			for _, l := range libs {
				if ctx.Err() != nil {
					return
				}
				res, err := sc.ScanLibrary(ctx, l)
				if err != nil {
					log.Printf("startup scan %q failed: %v", l.Name, err)
				} else {
					log.Printf("startup scan %q done: %d series, %d books (%d new, %d removed) in %.1fs", l.Name, res.Series, res.Books, res.NewBooks, res.Removed, res.DurationSec)
				}
			}
		}()
	}

	addr := fmt.Sprintf("%s:%d", *host, *port)
	httpSrv := &http.Server{
		Addr:              addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 15 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(shutdownCtx)
	}()

	log.Printf("Nook %s listening on http://%s (data: %s)", version, addr, dataAbs)
	if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("server error: %v", err)
	}
	log.Printf("stopped")
}
