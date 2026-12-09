// Package stats tracks per-card performance and persists it to a JSON file.
package stats

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const historyLen = 10

// CardStat holds performance data for one flashcard keyed by its English text.
type CardStat struct {
	English  string    `json:"english"`
	Russian  string    `json:"russian"`
	Correct  int       `json:"correct"`
	Wrong    int       `json:"wrong"`
	Streak   int       `json:"streak"`
	LastSeen time.Time `json:"lastSeen"`
	History  []bool    `json:"history"` // last historyLen attempts
}

func (c *CardStat) Total() int { return c.Correct + c.Wrong }

func (c *CardStat) Accuracy() float64 {
	if t := c.Total(); t > 0 {
		return float64(c.Correct) / float64(t)
	}
	return 0
}

// Trend returns "up", "down", or "" when there is not enough data.
// It compares the last 3 attempts against the earlier ones.
func (c *CardStat) Trend() string {
	n := len(c.History)
	if n < 5 {
		return ""
	}
	recent := avg(c.History[n-3:])
	older := avg(c.History[:n-3])
	switch {
	case recent >= older+0.3:
		return "up"
	case recent <= older-0.3:
		return "down"
	}
	return ""
}

func avg(h []bool) float64 {
	n := 0
	for _, ok := range h {
		if ok {
			n++
		}
	}
	return float64(n) / float64(len(h))
}

// Store persists card stats to a JSON file on disk.
type Store struct {
	path string
	mu   sync.Mutex
	data map[string]*CardStat
}

func NewStore(deckPath string) *Store {
	return &Store{path: filePath(deckPath), data: map[string]*CardStat{}}
}

func filePath(deckPath string) string {
	info, err := os.Stat(deckPath)
	if err == nil && info.IsDir() {
		return filepath.Join(deckPath, "cardlet-stats.json")
	}
	ext := filepath.Ext(deckPath)
	return strings.TrimSuffix(deckPath, ext) + ".cardlet-stats.json"
}

func (s *Store) Load() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, err := os.ReadFile(s.path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	return json.Unmarshal(b, &s.data)
}

func (s *Store) save() error {
	b, err := json.MarshalIndent(s.data, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(s.path, b, 0o644)
}

// Record adds one attempt for the given card.
func (s *Store) Record(english, russian string, correct bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := strings.ToLower(strings.TrimSpace(english))
	c, ok := s.data[k]
	if !ok {
		c = &CardStat{English: english, Russian: russian}
		s.data[k] = c
	}
	if correct {
		c.Correct++
		c.Streak++
	} else {
		c.Wrong++
		c.Streak = 0
	}
	c.LastSeen = time.Now().UTC()
	c.History = append(c.History, correct)
	if len(c.History) > historyLen {
		c.History = c.History[len(c.History)-historyLen:]
	}
	return s.save()
}

// Summary holds aggregate numbers for the whole deck.
type Summary struct {
	TotalPracticed int     `json:"totalPracticed"`
	TotalCorrect   int     `json:"totalCorrect"`
	TotalWrong     int     `json:"totalWrong"`
	Accuracy       float64 `json:"accuracy"`
}

// Report returns a summary and four ranked lists: improving, declining,
// hardest words, and easiest words (each capped at 10 entries).
func (s *Store) Report() (sum Summary, improving, declining, hard, easy []*CardStat) {
	s.mu.Lock()
	defer s.mu.Unlock()

	for _, c := range s.data {
		if c.Total() == 0 {
			continue
		}
		sum.TotalPracticed++
		sum.TotalCorrect += c.Correct
		sum.TotalWrong += c.Wrong
		switch c.Trend() {
		case "up":
			improving = append(improving, c)
		case "down":
			declining = append(declining, c)
		}
		if c.Total() >= 3 {
			hard = append(hard, c)
			easy = append(easy, c)
		}
	}
	if t := sum.TotalCorrect + sum.TotalWrong; t > 0 {
		sum.Accuracy = float64(sum.TotalCorrect) / float64(t)
	}

	sort.Slice(hard, func(i, j int) bool { return hard[i].Accuracy() < hard[j].Accuracy() })
	sort.Slice(easy, func(i, j int) bool { return easy[i].Accuracy() > easy[j].Accuracy() })
	sort.Slice(improving, func(i, j int) bool { return improving[i].Accuracy() > improving[j].Accuracy() })
	sort.Slice(declining, func(i, j int) bool { return declining[i].Accuracy() < declining[j].Accuracy() })

	cap10 := func(sl []*CardStat) []*CardStat {
		if len(sl) > 10 {
			return sl[:10]
		}
		return sl
	}
	return sum, cap10(improving), cap10(declining), cap10(hard), cap10(easy)
}
