// Command import_notes reads Obsidian lesson markdown files and stores them
// in the lessons.notes column of the Cardlet database.
//
// Usage:
//
//	import_notes -db <DSN> -dir <lessons_folder>
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Jockesss/cardlet/internal/db"
)

func main() {
	dsn := flag.String("db", os.Getenv("CARDLET_DB"), "PostgreSQL DSN")
	dir := flag.String("dir", "", "folder containing lesson subfolders")
	flag.Parse()

	if *dir == "" || *dsn == "" {
		fmt.Fprintln(os.Stderr, "usage: import_notes -db <DSN> -dir <lessons_folder>")
		os.Exit(1)
	}

	ctx := context.Background()
	database, err := db.New(ctx, *dsn)
	if err != nil {
		fmt.Fprintf(os.Stderr, "connect: %v\n", err)
		os.Exit(1)
	}

	entries, err := os.ReadDir(*dir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "read dir: %v\n", err)
		os.Exit(1)
	}

	imported, skipped := 0, 0
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		name := e.Name()
		mdPath := filepath.Join(*dir, name, name+".md")
		data, err := os.ReadFile(mdPath)
		if err != nil {
			fmt.Printf("  skip %s (no .md file)\n", name)
			skipped++
			continue
		}
		content := strings.TrimSpace(string(data))
		if err := database.SaveLessonNote(ctx, name, content); err != nil {
			fmt.Printf("  error saving %s: %v\n", name, err)
			skipped++
			continue
		}
		fmt.Printf("  ✓ %s\n", name)
		imported++
	}

	fmt.Printf("\nImported: %d  Skipped: %d\n", imported, skipped)
}
