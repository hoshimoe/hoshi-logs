package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/hoshimoe/hoshi-logs/internal/api"
	"github.com/hoshimoe/hoshi-logs/internal/attribution"
	"github.com/hoshimoe/hoshi-logs/internal/geo"
	"github.com/hoshimoe/hoshi-logs/internal/parser"
	"github.com/hoshimoe/hoshi-logs/internal/sshconn"
	"github.com/hoshimoe/hoshi-logs/internal/storage"
	"github.com/hoshimoe/hoshi-logs/internal/syncer"
	"github.com/hoshimoe/hoshi-logs/internal/web"
)

var version = "dev"

func defaultDBPath() string {
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		return filepath.Join(".", "data", "hoshi-logs.db")
	}
	return filepath.Join(dir, "hoshi-logs", "hoshi-logs.db")
}

func main() {
	if len(os.Args) > 1 && !strings.HasPrefix(os.Args[1], "-") {
		switch os.Args[1] {
		case "serve":
			runServe(os.Args[2:])
		case "sync":
			runSync(os.Args[2:])
		case "ssh-hosts":
			runSSHHosts(os.Args[2:])
		case "import":
			runImport(os.Args[2:])
		case "test-pattern":
			runTestPattern(os.Args[2:])
		case "version":
			fmt.Printf("hoshi-logs %s (%s/%s)\n", version, runtime.GOOS, runtime.GOARCH)
		case "help", "-h", "--help":
			printUsage()
		default:
			fmt.Fprintf(os.Stderr, "unknown subcommand %q\n\n", os.Args[1])
			printUsage()
			os.Exit(2)
		}
		return
	}
	runServe(os.Args[1:])
}

func printUsage() {
	fmt.Println(`hoshi-logs — Local-first multi-server web access log & request attribution tool over SSH

Usage:
  hoshi-logs [serve] [flags]    Start the local web dashboard (default)
  hoshi-logs sync [flags]       Run a one-shot incremental SSH/local sync and exit
  hoshi-logs ssh-hosts [flags]  List hosts discovered from ~/.ssh/config
  hoshi-logs import [flags]     Import a local access log file (.log / .gz / .bz2 / .xz)
  hoshi-logs test-pattern       Test a log format engine or custom pattern on a sample line
  hoshi-logs version            Print version information`)
}

func runServe(args []string) {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	listen := fs.String("listen", "127.0.0.1:26830", "local HTTP listen address")
	dbPath := fs.String("db", defaultDBPath(), "path to SQLite database file")
	openBrowser := fs.Bool("open", true, "open dashboard in default browser on launch")
	noOpen := fs.Bool("no-open", false, "do not automatically open browser on launch")
	noPoll := fs.Bool("no-poll", false, "disable background periodic polling & auto-tail")
	_ = fs.Parse(args)

	store, err := storage.New(*dbPath)
	if err != nil {
		log.Fatalf("open database %s: %v", *dbPath, err)
	}
	defer store.Close()

	settings, err := store.GetSettings()
	if err != nil {
		log.Fatalf("load settings: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	mmdbDir := ""
	if *dbPath != ":memory:" {
		mmdbDir = filepath.Join(filepath.Dir(*dbPath), "mmdb")
	}

	geoResolver := geo.New(store, geo.Config{
		Mode:           settings.GeoMode,
		CityMMDBPath:   settings.CityMMDBPath,
		ASNMMDBPath:    settings.ASNMMDBPath,
		AutoUpdateMMDB: settings.AutoUpdateMMDB,
		OnlineEndpoint: settings.GeoEndpoint,
		DataDir:        mmdbDir,
	})
	defer geoResolver.Close()

	syncMgr := syncer.New(ctx, store, geoResolver)
	geoResolver.SetOnMMDBUpdated(func() {
		syncMgr.EmitMMDBUpdated()
	})
	go geoResolver.Run(ctx)
	if !*noPoll {
		go syncMgr.RunScheduler(ctx)
	}

	mux := http.NewServeMux()
	apiSrv := api.New(store, syncMgr, geoResolver, version)
	apiSrv.Register(mux)

	webHandler, err := web.Handler()
	if err != nil {
		log.Fatalf("load embedded UI: %v", err)
	}
	mux.Handle("/", webHandler)

	ln, err := net.Listen("tcp", *listen)
	if err != nil {
		log.Fatalf("listen %s: %v", *listen, err)
	}
	url := "http://" + ln.Addr().String()

	httpSrv := &http.Server{
		Handler:           api.Middleware(mux),
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		sigCh := make(chan os.Signal, 1)
		signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
		<-sigCh
		log.Println("shutting down...")
		cancel()
		syncMgr.StopAllTails()
		shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer shutdownCancel()
		_ = httpSrv.Shutdown(shutdownCtx)
	}()

	log.Printf("hoshi-logs %s listening at %s (db: %s)", version, url, *dbPath)
	if *openBrowser && !*noOpen {
		go launchBrowser(url)
	}
	if err := httpSrv.Serve(ln); err != nil && err != http.ErrServerClosed {
		log.Fatalf("server error: %v", err)
	}
}

func runSync(args []string) {
	fs := flag.NewFlagSet("sync", flag.ExitOnError)
	dbPath := fs.String("db", defaultDBPath(), "path to SQLite database file")
	serverRef := fs.String("server", "", "sync only a specific server ID or name")
	reset := fs.Bool("reset", false, "reset saved file cursors before syncing")
	_ = fs.Parse(args)

	store, err := storage.New(*dbPath)
	if err != nil {
		log.Fatalf("open database: %v", err)
	}
	defer store.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	syncMgr := syncer.New(ctx, store, nil)

	var runs []storage.SyncRun
	if *serverRef != "" {
		servers, err := store.ListServers()
		if err != nil {
			log.Fatalf("list servers: %v", err)
		}
		targetID := ""
		for _, srv := range servers {
			if srv.ID == *serverRef || strings.EqualFold(srv.Name, *serverRef) || strings.EqualFold(srv.SSHAlias, *serverRef) {
				targetID = srv.ID
				break
			}
		}
		if targetID == "" {
			log.Fatalf("server %q not found", *serverRef)
		}
		if *reset {
			_ = store.ResetCursors(targetID)
		}
		runs = []storage.SyncRun{syncMgr.SyncServer(ctx, targetID, "cli")}
	} else {
		runs = syncMgr.SyncAll(ctx, "cli")
	}

	failed := false
	for _, r := range runs {
		if r.Status != "ok" {
			failed = true
			fmt.Printf("[ERR] %s: %s\n", r.ServerName, r.Error)
		} else {
			fmt.Printf("[OK ] %s: %d files, %d bytes, +%d rows (%d parsed, %d skipped)\n",
				r.ServerName, r.FilesScanned, r.BytesRead, r.RowsInserted, r.LinesParsed, r.LinesSkipped)
		}
	}
	if failed {
		os.Exit(1)
	}
}

func runSSHHosts(args []string) {
	fs := flag.NewFlagSet("ssh-hosts", flag.ExitOnError)
	cfgPath := fs.String("ssh-config", "", "path to ssh config (default ~/.ssh/config)")
	asJSON := fs.Bool("json", false, "output as JSON")
	_ = fs.Parse(args)

	hosts, err := sshconn.ListSSHHosts(*cfgPath)
	if err != nil {
		log.Fatalf("parse ssh config: %v", err)
	}
	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(hosts)
		return
	}
	if len(hosts) == 0 {
		fmt.Println("No hosts found in SSH config.")
		return
	}
	for _, h := range hosts {
		jump := ""
		if h.ProxyJump != "" {
			jump = " via " + h.ProxyJump
		}
		userPrefix := ""
		if h.User != "" {
			userPrefix = h.User + "@"
		}
		fmt.Printf("%-20s %s%s%s\n", h.Alias, userPrefix, net.JoinHostPort(h.HostName, fmt.Sprintf("%d", h.Port)), jump)
	}
}

func runImport(args []string) {
	fs := flag.NewFlagSet("import", flag.ExitOnError)
	dbPath := fs.String("db", defaultDBPath(), "path to SQLite database file")
	filePath := fs.String("file", "", "local log file or directory to import")
	serverName := fs.String("server", "local", "server label to attach imported records to")
	engine := fs.String("format", "auto", "parser engine (auto|nginx|apache|caddy|json|custom)")
	preset := fs.String("preset", "", "parser preset")
	pattern := fs.String("pattern", "", "custom log pattern")
	_ = fs.Parse(args)

	if strings.TrimSpace(*filePath) == "" {
		log.Fatal("--file is required")
	}
	absPath, err := filepath.Abs(*filePath)
	if err != nil {
		log.Fatalf("resolve path: %v", err)
	}

	store, err := storage.New(*dbPath)
	if err != nil {
		log.Fatalf("open database: %v", err)
	}
	defer store.Close()

	// Find or create local server entry
	servers, err := store.ListServers()
	if err != nil {
		log.Fatalf("list servers: %v", err)
	}
	var target storage.Server
	found := false
	for _, s := range servers {
		if s.Transport == storage.TransportLocal && strings.EqualFold(s.Name, *serverName) {
			target = s
			found = true
			break
		}
	}
	if !found {
		target, err = store.CreateServer(storage.Server{
			Name:      *serverName,
			Transport: storage.TransportLocal,
			Enabled:   true,
		})
		if err != nil {
			log.Fatalf("create local server: %v", err)
		}
	}

	// Ensure source exists for absPath
	var hasSource bool
	for _, src := range target.Sources {
		if src.Path == absPath {
			hasSource = true
			break
		}
	}
	if !hasSource {
		_, err = store.CreateSource(storage.LogSource{
			ServerID:       target.ID,
			Name:           filepath.Base(absPath),
			Path:           absPath,
			Format:         parser.FormatConfig{Engine: *engine, Preset: *preset, Pattern: *pattern},
			ReadCompressed: true,
			Enabled:        true,
		})
		if err != nil {
			log.Fatalf("create source: %v", err)
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	syncMgr := syncer.New(ctx, store, nil)
	run := syncMgr.SyncServer(ctx, target.ID, "cli")
	if run.Status != "ok" {
		log.Fatalf("import failed: %s", run.Error)
	}
	fmt.Printf("Imported +%d rows (%d parsed, %d skipped, %d bytes) into server %q\n",
		run.RowsInserted, run.LinesParsed, run.LinesSkipped, run.BytesRead, target.Name)
}

func runTestPattern(args []string) {
	fs := flag.NewFlagSet("test-pattern", flag.ExitOnError)
	engine := fs.String("engine", "auto", "parser engine (auto|nginx|apache|caddy|json|custom)")
	preset := fs.String("preset", "", "parser preset")
	pattern := fs.String("pattern", "", "custom Nginx $var or Apache %format pattern")
	line := fs.String("line", "", "sample access log line")
	_ = fs.Parse(args)

	if strings.TrimSpace(*line) == "" {
		log.Fatal("--line is required")
	}
	p, err := parser.New(parser.FormatConfig{Engine: *engine, Preset: *preset, Pattern: *pattern})
	if err != nil {
		log.Fatalf("invalid format: %v", err)
	}
	entry, err := p.Parse(*line)
	if err != nil {
		log.Fatalf("parse failed (%s): %v", p.Name(), err)
	}
	out := map[string]any{
		"parser":      p.Name(),
		"entry":       entry,
		"attribution": attribution.Classify(entry.UserAgent),
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(out)
}

func launchBrowser(u string) {
	time.Sleep(250 * time.Millisecond)
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", u)
	case "darwin":
		cmd = exec.Command("open", u)
	default:
		cmd = exec.Command("xdg-open", u)
	}
	_ = cmd.Start()
}
