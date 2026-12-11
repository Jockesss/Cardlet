// Command import_notes reads Obsidian lesson markdown files and stores them
// in the lessons.notes and lessons.exercises columns of the Cardlet database.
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

	notes, exercises, skipped := 0, 0, 0
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		name := e.Name()

		// Import theory notes
		mdPath := filepath.Join(*dir, name, name+".md")
		if data, err := os.ReadFile(mdPath); err == nil {
			content := strings.TrimSpace(string(data))
			if err := database.SaveLessonNote(ctx, name, content); err != nil {
				fmt.Printf("  error saving notes %s: %v\n", name, err)
				skipped++
			} else {
				fmt.Printf("  ✓ notes    %s\n", name)
				notes++
			}
		}

		// Import exercise files (named "{lesson} — упражнения.md")
		exPath := filepath.Join(*dir, name, name+" — упражнения.md")
		if data, err := os.ReadFile(exPath); err == nil {
			content := strings.TrimSpace(string(data))
			if err := database.SaveLessonExercise(ctx, name, content); err != nil {
				fmt.Printf("  error saving exercises %s: %v\n", name, err)
				skipped++
			} else {
				fmt.Printf("  ✓ exercises %s\n", name)
				exercises++
			}
		}
	}

	fmt.Printf("\nNotes: %d  Exercises: %d  Errors: %d\n", notes, exercises, skipped)
}
