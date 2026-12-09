// Command cardlet is a Quizlet-like flash card trainer that reads words
// from Obsidian markdown notes and asks you to type the translation.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"

	"github.com/Jockesss/cardlet/internal/db"
	"github.com/Jockesss/cardlet/internal/deck"
	"github.com/Jockesss/cardlet/internal/quiz"
	"github.com/Jockesss/cardlet/internal/web"
)

func main() {
	var (
		file       = flag.String("file", defaultFile(), "markdown file or folder with words (env CARDLET_FILE)")
		dsn        = flag.String("db", os.Getenv("CARDLET_DB"), "PostgreSQL DSN (env CARDLET_DB)")
		importFile = flag.String("import", "", "import cards from markdown file into DB, then exit")
		mode       = flag.String("mode", "ru-en", "direction: ru-en, en-ru or mix")
		count      = flag.Int("n", 20, "number of cards per session (0 = all)")
		lesson     = flag.String("lesson", "", "only cards whose lesson or section contains this text")
		all        = flag.Bool("all", false, "include cards marked as learned (🟢)")
		noRetry    = flag.Bool("no-retry", false, "don't re-ask wrong cards at the end")
		list       = flag.Bool("list", false, "list lessons and card counts, then exit")
		webMode    = flag.Bool("web", false, "start the web UI instead of the terminal game")
		addr       = flag.String("addr", "localhost:8080", "address for the web UI")
		noOpen     = flag.Bool("no-open", false, "don't open the browser automatically (with -web)")
	)
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: cardlet [flags]\n\nFlags:\n")
		flag.PrintDefaults()
		fmt.Fprintf(os.Stderr, "\nExamples:\n  cardlet -web -db $CARDLET_DB\n  cardlet -import words.md -db $CARDLET_DB\n  cardlet -mode mix -n 30\n")
	}
	flag.Parse()

	ctx := context.Background()

	// DB-backed import mode.
	if *importFile != "" {
		if *dsn == "" {
			fail("import requires -db or CARDLET_DB")
		}
		database, err := db.New(ctx, *dsn)
		if err != nil {
			fail("connect db: %v", err)
		}
		defer database.Close()
		if err := database.Migrate(ctx); err != nil {
			fail("migrate: %v", err)
		}
		cards, err := deck.Load(*importFile)
		if err != nil {
			fail("load: %v", err)
		}
		n, err := database.BulkImport(ctx, cards)
		if err != nil {
			fail("import: %v", err)
		}
		fmt.Printf("imported %d new cards (skipped %d duplicates)\n", n, len(cards)-n)
		if err := database.AssignTopics(ctx); err != nil {
			fail("assign topics: %v", err)
		}
		return
	}

	// Web mode requires a database.
	if *webMode {
		if *dsn == "" {
			fail("web mode requires -db or CARDLET_DB env var")
		}
		serveDB(ctx, *dsn, *addr, !*noOpen)
		return
	}

	// Terminal mode (always file-based).
	var dir quiz.Direction
	switch strings.ToLower(*mode) {
	case "ru-en", "ru":
		dir = quiz.RuToEn
	case "en-ru", "en":
		dir = quiz.EnToRu
	case "mix", "mixed":
		dir = quiz.Mixed
	default:
		fail("unknown -mode %q (use ru-en, en-ru or mix)", *mode)
	}

	cards, err := deck.Load(*file)
	if err != nil {
		fail("can't read words: %v", err)
	}

	if *list {
		printLessons(cards)
		return
	}

	cards = deck.Filter(cards, *lesson, *all)
	if len(cards) == 0 {
		fail("no cards found in %s (filter: lesson=%q, all=%v)", *file, *lesson, *all)
	}

	g := quiz.New(os.Stdin, os.Stdout, cards, quiz.Options{
		Direction: dir,
		Count:     *count,
		Retry:     !*noRetry,
	})
	g.Run(cards)
}

func defaultFile() string {
	if f := os.Getenv("CARDLET_FILE"); f != "" {
		return f
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Desktop", "my_library", "English", "Words to learn.md")
}

func serveDB(ctx context.Context, dsn, addr string, openBrowser bool) {
	database, err := db.New(ctx, dsn)
	if err != nil {
		fail("connect db: %v", err)
	}
	if err := database.Migrate(ctx); err != nil {
		fail("migrate: %v", err)
	}

	ln, err := net.Listen("tcp", addr)
	if errors.Is(err, syscall.EADDRINUSE) {
		host, _, _ := net.SplitHostPort(addr)
		ln, err = net.Listen("tcp", net.JoinHostPort(host, "0"))
	}
	if err != nil {
		fail("can't listen on %s: %v", addr, err)
	}

	host, _, _ := net.SplitHostPort(addr)
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	if host == "" || host == "0.0.0.0" {
		host = "localhost"
	}
	url := "http://" + net.JoinHostPort(host, port)
	fmt.Printf("\n  🃏 Cardlet запущен: %s\n", url)
	fmt.Printf("     Остановить: Ctrl+C\n\n")
	if openBrowser {
		openURL(url)
	}
	if err := http.Serve(ln, web.New(database).Handler()); err != nil {
		fail("server: %v", err)
	}
}

func printLessons(cards []deck.Card) {
	type stat struct{ total, learned int }
	stats := map[string]*stat{}
	var order []string
	for _, c := range cards {
		name := c.Lesson
		if name == "" {
			name = "(без урока)"
		}
		s, ok := stats[name]
		if !ok {
			s = &stat{}
			stats[name] = s
			order = append(order, name)
		}
		s.total++
		if c.Learned() {
			s.learned++
		}
	}
	for _, name := range order {
		s := stats[name]
		fmt.Printf("  %-40s %3d слов  (🟢 %d)\n", name, s.total, s.learned)
	}
	fmt.Printf("\n  Всего: %d\n", len(cards))
}

func fail(format string, a ...any) {
	fmt.Fprintf(os.Stderr, "cardlet: "+format+"\n", a...)
	os.Exit(1)
}

func openURL(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	_ = cmd.Start()
}
