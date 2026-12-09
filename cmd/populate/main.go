// Command populate fills transcription and pronunciation fields in the DB.
// It loads transcriptions from Obsidian lesson files, falls back to the
// Free Dictionary API, and generates Russian phonetic pronunciations from IPA.
//
// Usage:
//
//	populate -db <DSN> -words <path>         # update DB directly
//	populate -words <path> -sql             # print SQL to stdout
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Jockesss/cardlet/internal/deck"
)

func main() {
	dsn := flag.String("db", os.Getenv("CARDLET_DB"), "PostgreSQL DSN")
	words := flag.String("words", "", "path to Obsidian markdown file or folder")
	sqlMode := flag.Bool("sql", false, "output SQL to stdout instead of updating DB")
	flag.Parse()

	if *words == "" {
		fmt.Fprintln(os.Stderr, "usage: populate -words <path> [-db <DSN>] [-sql]")
		os.Exit(1)
	}

	// Step 1: build english -> transcription map from Obsidian files.
	trMap := map[string]string{}
	cards, err := deck.Load(*words)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Warning: could not load deck: %v\n", err)
	}
	for _, c := range cards {
		k := normalize(c.English)
		if c.Transcription != "" && trMap[k] == "" {
			trMap[k] = c.Transcription
		}
	}
	fmt.Fprintf(os.Stderr, "Loaded %d transcriptions from files\n", len(trMap))

	// Step 2: If sql mode, build from API for all unique words found.
	client := &http.Client{Timeout: 5 * time.Second}

	// Collect unique English words we need to look up.
	type entry struct {
		english       string
		transcription string
		pronunciation string
	}

	var entries []entry
	seen := map[string]bool{}

	for _, c := range cards {
		k := normalize(c.English)
		if seen[k] {
			continue
		}
		seen[k] = true

		tr := trMap[k]
		if tr == "" && !strings.Contains(c.English, " ") {
			tr = fetchIPA(client, c.English)
		}

		pron := ""
		if tr != "" {
			pron = ipaToRussian(tr)
		}
		entries = append(entries, entry{c.English, tr, pron})
	}

	if *sqlMode || *dsn == "" {
		// Output SQL UPDATE statements.
		fmt.Println("BEGIN;")
		for _, e := range entries {
			if e.transcription == "" && e.pronunciation == "" {
				continue
			}
			fmt.Printf("UPDATE cards SET transcription = %s, pronunciation = %s WHERE LOWER(english) = LOWER(%s);\n",
				sqlStr(e.transcription), sqlStr(e.pronunciation), sqlStr(e.english))
		}
		fmt.Println("COMMIT;")
		return
	}

	// Step 3: Update DB directly.
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, *dsn)
	if err != nil {
		fatalf("connect: %v", err)
	}
	defer pool.Close()

	updated := 0
	for _, e := range entries {
		if e.transcription == "" && e.pronunciation == "" {
			continue
		}
		tag, err := pool.Exec(ctx, `
			UPDATE cards SET transcription = $1, pronunciation = $2
			WHERE LOWER(english) = LOWER($3)
		`, e.transcription, e.pronunciation, e.english)
		if err != nil {
			fmt.Fprintf(os.Stderr, "  update error for %q: %v\n", e.english, err)
			continue
		}
		if tag.RowsAffected() > 0 {
			updated++
			fmt.Printf("  %-30s %s  →  %s\n", e.english, e.transcription, e.pronunciation)
		}
	}
	fmt.Printf("\nUpdated %d cards.\n", updated)
}

func sqlStr(s string) string {
	s = strings.ReplaceAll(s, "'", "''")
	return "'" + s + "'"
}

func normalize(s string) string {
	return strings.ToLower(strings.TrimSpace(s))
}

// fetchIPA calls the Free Dictionary API and returns the first phonetic text.
func fetchIPA(client *http.Client, word string) string {
	firstWord := strings.Fields(word)[0]
	firstWord = strings.ToLower(strings.TrimFunc(firstWord, func(r rune) bool {
		return !unicode.IsLetter(r)
	}))

	url := "https://api.dictionaryapi.dev/api/v2/entries/en/" + firstWord
	resp, err := client.Get(url)
	if err != nil || resp.StatusCode != 200 {
		return ""
	}
	defer resp.Body.Close()

	var result []struct {
		Phonetics []struct {
			Text string `json:"text"`
		} `json:"phonetics"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil || len(result) == 0 {
		return ""
	}
	for _, p := range result[0].Phonetics {
		if strings.TrimSpace(p.Text) != "" {
			return p.Text
		}
	}
	return ""
}

// ipaToRussian converts an IPA string like "/ˈwɒlɪt/" to Russian phonetics like "уолит".
func ipaToRussian(ipa string) string {
	ipa = strings.NewReplacer("/", "", "[", "", "]", "", "ˈ", "", "ˌ", "").Replace(ipa)

	var b strings.Builder
	runes := []rune(ipa)
	i := 0
	for i < len(runes) {
		if i+2 < len(runes) {
			if ru, ok := ipaMulti[string(runes[i:i+3])]; ok {
				b.WriteString(ru)
				i += 3
				continue
			}
		}
		if i+1 < len(runes) {
			if ru, ok := ipaMulti[string(runes[i:i+2])]; ok {
				b.WriteString(ru)
				i += 2
				continue
			}
		}
		if ru, ok := ipaSingle[runes[i]]; ok {
			b.WriteString(ru)
		}
		i++
	}
	return b.String()
}

var ipaMulti = map[string]string{
	"tʃ": "ч", "dʒ": "дж",
	"eɪ": "эй", "aɪ": "ай", "ɔɪ": "ой",
	"aʊ": "ао", "əʊ": "оу", "oʊ": "оу",
	"ɪə": "ия", "eə": "эа", "ʊə": "уа",
	"iː": "и", "ɑː": "а", "ɔː": "о", "uː": "у", "ɜː": "ё",
}

var ipaSingle = map[rune]string{
	'ɪ': "и", 'e': "э", 'æ': "а", 'ʌ': "а",
	'ɒ': "о", 'ʊ': "у", 'ə': "э", 'i': "и",
	'a': "а", 'o': "о", 'u': "у",
	'θ': "с", 'ð': "з", 'ʃ': "ш", 'ʒ': "ж",
	'ŋ': "н", 'ɹ': "р", 'r': "р",
	'p': "п", 'b': "б", 't': "т", 'd': "д",
	'k': "к", 'g': "г", 'ɡ': "г", 'f': "ф", 'v': "в",
	's': "с", 'z': "з", 'm': "м", 'n': "н",
	'l': "л", 'j': "й", 'w': "у", 'h': "х",
	'x': "х",
}

func fatalf(format string, a ...any) {
	fmt.Fprintf(os.Stderr, "populate: "+format+"\n", a...)
	os.Exit(1)
}
