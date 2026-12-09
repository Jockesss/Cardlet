// Package web serves the Cardlet browser UI and its JSON API.
package web

import (
	"embed"
	"encoding/json"
	"io/fs"
	"log"
	"math/rand/v2"
	"net/http"
	"strconv"
	"sync"

	"github.com/Jockesss/cardlet/internal/deck"
	"github.com/Jockesss/cardlet/internal/quiz"
	"github.com/Jockesss/cardlet/internal/stats"
)

//go:embed static
var staticFS embed.FS

// Server holds the deck of the current session. The notes file is re-read
// on every new session, so edits in Obsidian show up without a restart.
type Server struct {
	file  string
	stats *stats.Store

	mu    sync.RWMutex
	cards []deck.Card
	index *quiz.Index
}

func New(file string) *Server {
	st := stats.NewStore(file)
	if err := st.Load(); err != nil {
		log.Printf("stats: load error: %v", err)
	}
	return &Server{file: file, stats: st}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	static, _ := fs.Sub(staticFS, "static")
	mux.Handle("GET /", http.FileServerFS(static))
	mux.HandleFunc("GET /api/lessons", s.lessons)
	mux.HandleFunc("POST /api/session", s.session)
	mux.HandleFunc("POST /api/check", s.check)
	mux.HandleFunc("GET /api/stats", s.statsReport)
	return mux
}

type lessonInfo struct {
	Name    string `json:"name"`
	Total   int    `json:"total"`
	Learned int    `json:"learned"`
}

func (s *Server) lessons(w http.ResponseWriter, r *http.Request) {
	cards, err := deck.Load(s.file)
	if err != nil {
		httpError(w, http.StatusInternalServerError, "не удалось прочитать файл: "+err.Error())
		return
	}
	var out []lessonInfo
	pos := map[string]int{}
	for _, c := range cards {
		i, ok := pos[c.Lesson]
		if !ok {
			i = len(out)
			pos[c.Lesson] = i
			out = append(out, lessonInfo{Name: c.Lesson})
		}
		out[i].Total++
		if c.Learned() {
			out[i].Learned++
		}
	}
	writeJSON(w, map[string]any{"file": s.file, "total": len(cards), "lessons": out})
}

type sessionRequest struct {
	Mode   string `json:"mode"` // ru-en, en-ru, mix
	Count  int    `json:"count"`
	Lesson string `json:"lesson"`
	All    bool   `json:"all"`
}

type question struct {
	ID            int    `json:"id"`
	Dir           string `json:"dir"`
	Prompt        string `json:"prompt"`
	Transcription string `json:"transcription,omitempty"` // only for en-ru prompts
	Lesson        string `json:"lesson"`
	Section       string `json:"section"`
	Hint          string `json:"hint"`
	English       string `json:"english"` // for text-to-speech
}

func (s *Server) session(w http.ResponseWriter, r *http.Request) {
	var req sessionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpError(w, http.StatusBadRequest, "bad request")
		return
	}
	all, err := deck.Load(s.file)
	if err != nil {
		httpError(w, http.StatusInternalServerError, "не удалось прочитать файл: "+err.Error())
		return
	}

	s.mu.Lock()
	s.cards = all
	s.index = quiz.NewIndex(all)
	s.mu.Unlock()

	// Pick cards by index into the full deck so ids stay stable.
	var ids []int
	for i, c := range all {
		if len(deck.Filter([]deck.Card{c}, req.Lesson, req.All)) == 1 {
			ids = append(ids, i)
		}
	}
	rand.Shuffle(len(ids), func(i, j int) { ids[i], ids[j] = ids[j], ids[i] })
	if req.Count > 0 && req.Count < len(ids) {
		ids = ids[:req.Count]
	}

	qs := make([]question, 0, len(ids))
	for _, id := range ids {
		c := all[id]
		dir := req.Mode
		if dir != "ru-en" && dir != "en-ru" {
			dir = [2]string{"ru-en", "en-ru"}[rand.IntN(2)]
		}
		q := question{ID: id, Dir: dir, Lesson: c.Lesson, Section: c.Section, English: c.English}
		if dir == "ru-en" {
			q.Prompt, q.Hint = c.Russian, quiz.Hint(c.English)
		} else {
			q.Prompt, q.Transcription, q.Hint = c.English, c.Transcription, quiz.Hint(c.Russian)
		}
		qs = append(qs, q)
	}
	writeJSON(w, map[string]any{"questions": qs})
}

type checkRequest struct {
	ID     int    `json:"id"`
	Dir    string `json:"dir"`
	Answer string `json:"answer"`
}

func (s *Server) check(w http.ResponseWriter, r *http.Request) {
	var req checkRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpError(w, http.StatusBadRequest, "bad request")
		return
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if req.ID < 0 || req.ID >= len(s.cards) {
		httpError(w, http.StatusBadRequest, "unknown card "+strconv.Itoa(req.ID))
		return
	}
	c := s.cards[req.ID]
	dir := quiz.EnToRu
	answer := c.Russian
	if req.Dir == "ru-en" {
		dir, answer = quiz.RuToEn, c.English
	}

	verdict := "wrong"
	if req.Answer != "" {
		switch quiz.Check(req.Answer, s.index.Accepted(c, dir), dir == quiz.RuToEn) {
		case quiz.Correct:
			verdict = "correct"
		case quiz.Typo:
			verdict = "typo"
		}
	}

	correct := verdict == "correct" || verdict == "typo"
	if err := s.stats.Record(c.English, c.Russian, correct); err != nil {
		log.Printf("stats: record error: %v", err)
	}

	writeJSON(w, map[string]any{
		"verdict":       verdict,
		"answer":        answer,
		"english":       c.English,
		"russian":       c.Russian,
		"transcription": c.Transcription,
		"example":       c.Example,
	})
}

func (s *Server) statsReport(w http.ResponseWriter, _ *http.Request) {
	sum, improving, declining, hard, easy := s.stats.Report()
	writeJSON(w, map[string]any{
		"summary":   sum,
		"improving": improving,
		"declining": declining,
		"hard":      hard,
		"easy":      easy,
	})
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("write json: %v", err)
	}
}

func httpError(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]string{"error": msg})
}
