package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/VictoriaMetrics/metrics"
	"github.com/joho/godotenv"
	"lowtide/internal/server"
	"lowtide/internal/storage"
	"lowtide/internal/web"
)

const usage = `Usage:
  lowtide [-addr host:port] [-db lowtide.db] [-env .env]
      Run the game server. PUBLIC_URL, DISCORD_CLIENT_ID and DISCORD_CLIENT_SECRET
      come from the environment or the -env file.
  lowtide players [-db lowtide.db]
      List saved players and their linked Discord user IDs.
  lowtide link -player ID -discord DISCORD_USER_ID [-db lowtide.db]
      Development migration: attach an unlinked pre-Discord player to a Discord account.
      Stop the server first.
  lowtide export -player ID [-db lowtide.db]
      Print a player's save as JSON.
  lowtide import -player ID [-db lowtide.db] < save.json
      Replace a player's save with JSON in the export format. The player must be offline.
`

func main() {
	if len(os.Args) > 1 && !strings.HasPrefix(os.Args[1], "-") {
		if err := admin(os.Args[1], os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "lowtide:", err)
			os.Exit(1)
		}
		return
	}
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stderr, nil)))
	metrics.ExposeMetadata(true)
	serve()
}

func fatal(msg string, args ...any) {
	slog.Error(msg, args...)
	os.Exit(1)
}

func admin(command string, args []string) error {
	flags := flag.NewFlagSet(command, flag.ExitOnError)
	dbPath := flags.String("db", "lowtide.db", "SQLite database path")
	player := flags.Int64("player", 0, "player ID shown by `lowtide players`")
	discord := flags.String("discord", "", "numeric Discord user ID")
	flags.Usage = func() { fmt.Fprint(os.Stderr, usage) }
	switch command {
	case "players", "link", "export", "import":
	default:
		flags.Usage()
		return fmt.Errorf("unknown command %q", command)
	}
	flags.Parse(args)
	if _, err := os.Stat(*dbPath); err != nil {
		return err
	}
	db, err := storage.Open(*dbPath)
	if err != nil {
		return err
	}
	defer db.Close()
	if (command == "export" || command == "import") && *player <= 0 {
		return fmt.Errorf("%s needs -player", command)
	}
	switch command {
	case "export":
		p, err := db.Load(*player)
		if err != nil {
			return err
		}
		out := json.NewEncoder(os.Stdout)
		out.SetIndent("", "  ")
		return out.Encode(p)
	case "import":
		raw, err := io.ReadAll(os.Stdin)
		if err != nil {
			return err
		}
		return db.Import(*player, raw)
	}
	if command == "link" {
		if *player <= 0 || *discord == "" {
			return errors.New("link needs -player and -discord")
		}
		if err := db.Link(*player, *discord); err != nil {
			return err
		}
		fmt.Printf("Player %d now belongs to Discord user %s.\n", *player, *discord)
		return nil
	}
	players, err := db.Players()
	if err != nil {
		return err
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "ID\tNAME\tPARTY\tSTORED\tCASH\tBADGES\tDISCORD ID\tDISCORD NAME")
	for _, p := range players {
		discordID := p.DiscordID
		if discordID == "" {
			discordID = "(unlinked)"
		}
		fmt.Fprintf(w, "%d\t%s\t%d\t%d\t$%d\t%d\t%s\t%s\n", p.ID, p.Name, p.Party, p.Stored, p.Money, p.Badges, discordID, p.DiscordName)
	}
	return w.Flush()
}

func serve() {
	addr := flag.String("addr", "127.0.0.1:8080", "HTTP listen address (host:port)")
	dbPath := flag.String("db", "lowtide.db", "SQLite database path")
	envPath := flag.String("env", ".env", "optional file of environment variables; real environment variables take precedence")
	flag.Usage = func() { fmt.Fprint(os.Stderr, usage) }
	flag.Parse()
	if err := godotenv.Load(*envPath); err != nil && !errors.Is(err, fs.ErrNotExist) {
		fatal("read environment file", "path", *envPath, "err", err)
	}
	config, err := server.ConfigFromEnv(os.Getenv)
	if err != nil {
		fatal("Lowtide is not configured. Copy .env.example to .env and fill it in; see ARCHITECTURE.md.", "err", err)
	}
	static, err := web.Handler()
	if err != nil {
		fatal("load web files", "err", err)
	}
	if config.Landing, err = web.LandingURLs(); err != nil {
		fatal("load sign-in page artwork", "err", err)
	}
	if config.ClientBuild, err = web.ClientBuild(); err != nil {
		fatal("load game client", "err", err)
	}
	db, err := storage.Open(*dbPath)
	if err != nil {
		fatal("open database", "path", *dbPath, "err", err)
	}
	defer db.Close()
	s := server.New(db, static, config)
	listener, err := net.Listen("tcp", *addr)
	if err != nil {
		fatal("listen", "addr", *addr, "err", err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	httpServer := &http.Server{Handler: s.Handler(), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second, WriteTimeout: 20 * time.Second, MaxHeaderBytes: 16 << 10}
	done := make(chan struct{})
	go func() { s.Run(ctx); close(done) }()
	slog.Info("Lowtide is listening", "addr", listener.Addr().String(), "public_url", config.PublicURL, "discord_redirect_uri", config.RedirectURL())
	if strings.HasPrefix(config.PublicURL, "http://") {
		slog.Warn("PUBLIC_URL uses plain HTTP: sessions and gameplay are not encrypted. Use it only on a trusted network.")
	}
	failure := make(chan error, 1)
	go func() { failure <- httpServer.Serve(listener) }()
	select {
	case <-ctx.Done():
	case err := <-failure:
		slog.Error("HTTP server", "err", err)
		stop()
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := httpServer.Shutdown(shutdown); err != nil {
		slog.Warn("shutdown", "err", err)
	}
	<-done
}
