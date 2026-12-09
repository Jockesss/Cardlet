// Package deck loads flash cards from Obsidian markdown notes.
//
// Supported formats:
//
//   - Markdown tables whose header contains an "English" column and a
//     "Русский" (or "Russian") column. Optional columns: "Транскрипция",
//     "Пример", "Статус".
//   - List lines like "- word — перевод" or "word - перевод".
//
// The nearest "### heading" above a card becomes its lesson, and the nearest
// "**bold line**" becomes its section.
package deck

import (
	"bufio"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Card is a single word/phrase with its translation.
type Card struct {
	English       string
	Russian       string
	Transcription string
	Example       string
	Status        string
	Lesson        string
	Section       string
	Source        string // file the card came from
}

// Learned reports whether the card is marked as learned (🟢).
func (c Card) Learned() bool { return strings.Contains(c.Status, "🟢") }

var (
	wikiLinkRe = regexp.MustCompile(`\[\[([^\]|]*\|)?([^\]]*)\]\]`)
	listLineRe = regexp.MustCompile(`^\s*(?:[-*+]|\d+\.)?\s*(.+?)\s+(?:—|–|-|=)\s+(.+)$`)
	latinRe    = regexp.MustCompile(`[A-Za-z]`)
	cyrRe      = regexp.MustCompile(`[А-Яа-яЁё]`)
)

// Load reads cards from a markdown file, or from every .md file in a
// directory (recursively, skipping hidden folders like .trash and .obsidian).
func Load(path string) ([]Card, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return loadFile(path)
	}

	var cards []Card
	err = filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if p != path && strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.EqualFold(filepath.Ext(p), ".md") || strings.HasSuffix(p, ".excalidraw.md") {
			return nil
		}
		c, err := loadFile(p)
		if err != nil {
			return err
		}
		cards = append(cards, c...)
		return nil
	})
	return cards, err
}

func loadFile(path string) ([]Card, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	cards, err := Parse(f)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	for i := range cards {
		cards[i].Source = path
	}
	return cards, nil
}

type columns struct {
	en, ru, tr, ex, st int
}

// Parse extracts cards from markdown text.
func Parse(r io.Reader) ([]Card, error) {
	var (
		cards    []Card
		lesson   string
		section  string
		cols     *columns // non-nil while inside a word table
		inFront  bool     // inside YAML front matter
		inCode   bool
		lineNo   int
		skipNext bool // skip the |---|---| separator row
	)

	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1024*1024), 1024*1024)
	for sc.Scan() {
		lineNo++
		line := strings.TrimSpace(sc.Text())

		// Front matter.
		if lineNo == 1 && line == "---" {
			inFront = true
			continue
		}
		if inFront {
			if line == "---" {
				inFront = false
			}
			continue
		}
		// Code blocks.
		if strings.HasPrefix(line, "```") {
			inCode = !inCode
			continue
		}
		if inCode {
			continue
		}

		// Tables.
		if strings.HasPrefix(line, "|") {
			cells := splitRow(line)
			if cols == nil {
				if c, ok := detectHeader(cells); ok {
					cols = &c
					skipNext = true
				}
				continue
			}
			if skipNext {
				skipNext = false
				if isSeparator(cells) {
					continue
				}
			}
			card := Card{
				English:       cell(cells, cols.en),
				Russian:       cell(cells, cols.ru),
				Transcription: cell(cells, cols.tr),
				Example:       cell(cells, cols.ex),
				Status:        cell(cells, cols.st),
				Lesson:        lesson,
				Section:       section,
			}
			if card.English != "" && card.Russian != "" {
				cards = append(cards, card)
			}
			continue
		}
		cols = nil

		switch {
		case line == "":
			continue
		case strings.HasPrefix(line, "#"):
			level := len(line) - len(strings.TrimLeft(line, "#"))
			title := clean(strings.TrimSpace(line[level:]))
			if level <= 3 {
				lesson = title
				section = ""
			} else {
				section = title
			}
		case strings.HasPrefix(line, "**") && strings.HasSuffix(line, "**") && len(line) > 4:
			section = clean(line)
		case strings.HasPrefix(line, ">"):
			// callouts / quotes: not cards
		default:
			if c, ok := parseListLine(line); ok {
				c.Lesson, c.Section = lesson, section
				cards = append(cards, c)
			}
		}
	}
	return cards, sc.Err()
}

// parseListLine handles "- word — перевод" where one side is Latin and the
// other is Cyrillic. Either order is accepted.
func parseListLine(line string) (Card, bool) {
	m := listLineRe.FindStringSubmatch(line)
	if m == nil {
		return Card{}, false
	}
	a, b := clean(m[1]), clean(m[2])
	isEn := func(s string) bool { return latinRe.MatchString(s) && !cyrRe.MatchString(s) }
	isRu := func(s string) bool { return cyrRe.MatchString(s) }
	switch {
	case isEn(a) && isRu(b):
		return Card{English: a, Russian: b}, true
	case isRu(a) && isEn(b):
		return Card{English: b, Russian: a}, true
	}
	return Card{}, false
}

func splitRow(line string) []string {
	line = strings.TrimSpace(line)
	line = strings.TrimPrefix(line, "|")
	line = strings.TrimSuffix(line, "|")
	// Protect escaped pipes and pipes inside [[link|alias]].
	line = strings.ReplaceAll(line, `\|`, "\x00")
	line = wikiLinkRe.ReplaceAllStringFunc(line, func(s string) string {
		return strings.ReplaceAll(s, "|", "\x00")
	})
	parts := strings.Split(line, "|")
	for i, p := range parts {
		parts[i] = strings.TrimSpace(strings.ReplaceAll(p, "\x00", "|"))
	}
	return parts
}

func detectHeader(cells []string) (columns, bool) {
	c := columns{en: -1, ru: -1, tr: -1, ex: -1, st: -1}
	for i, h := range cells {
		switch strings.ToLower(clean(h)) {
		case "english", "английский", "en", "word", "слово":
			c.en = i
		case "русский", "russian", "перевод", "translation", "ru":
			c.ru = i
		case "транскрипция", "transcription":
			c.tr = i
		case "пример", "example":
			c.ex = i
		case "статус", "status":
			c.st = i
		}
	}
	return c, c.en >= 0 && c.ru >= 0
}

func isSeparator(cells []string) bool {
	for _, c := range cells {
		if strings.Trim(c, ":- ") != "" {
			return false
		}
	}
	return true
}

func cell(cells []string, i int) string {
	if i < 0 || i >= len(cells) {
		return ""
	}
	return clean(cells[i])
}

// clean strips markdown decoration: wiki links, bold/italic markers.
func clean(s string) string {
	s = wikiLinkRe.ReplaceAllString(s, "$2")
	s = strings.ReplaceAll(s, "**", "")
	s = strings.ReplaceAll(s, "__", "")
	s = strings.ReplaceAll(s, "~~", "")
	s = strings.ReplaceAll(s, "`", "")
	return strings.TrimSpace(s)
}

// Filter keeps cards whose lesson or section contains lesson
// (case-insensitive; empty matches all). Learned (🟢) cards are dropped
// unless includeLearned is set.
func Filter(cards []Card, lesson string, includeLearned bool) []Card {
	lesson = strings.ToLower(strings.TrimSpace(lesson))
	var out []Card
	for _, c := range cards {
		if !includeLearned && c.Learned() {
			continue
		}
		if lesson != "" &&
			!strings.Contains(strings.ToLower(c.Lesson), lesson) &&
			!strings.Contains(strings.ToLower(c.Section), lesson) {
			continue
		}
		out = append(out, c)
	}
	return out
}
