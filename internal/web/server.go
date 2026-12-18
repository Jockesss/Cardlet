// Package web serves the Cardlet browser UI and its JSON API.
package web

import (
	"context"
	"embed"
	"encoding/json"
	"io/fs"
	"log"
	"math/rand/v2"
	"net/http"
	"strconv"
	"strings"
	"sync"

	"github.com/Jockesss/cardlet/internal/db"
	"github.com/Jockesss/cardlet/internal/deck"
	"github.com/Jockesss/cardlet/internal/quiz"
)

//go:embed static
var staticFS embed.FS

// Store is the data backend used by the server.
type Store interface {
	Lessons(ctx context.Context) ([]db.LessonInfo, int, error)
	Topics(ctx context.Context) ([]db.TopicInfo, error)
	Cards(ctx context.Context, lesson, topic string, all bool) ([]db.Card, error)
	CardByID(ctx context.Context, id int) (db.Card, error)
	Record(ctx context.Context, cardID int, correct bool) error
	Report(ctx context.Context) (db.Summary, []*db.CardStat, []*db.CardStat, []*db.CardStat, []*db.CardStat, error)
	PinCard(ctx context.Context, cardID int) error
	UnpinCard(ctx context.Context, cardID int) error
	PinnedCards(ctx context.Context) ([]db.Card, error)
	PinnedCount(ctx context.Context) (int, []int, error)
	LessonNote(ctx context.Context, id int) (string, error)
	LessonExercise(ctx context.Context, id int) (string, error)
}

// Server holds the active session state.
type Server struct {
	store Store

	mu    sync.RWMutex
	cards map[int]db.Card // card_id -> Card for the current session
	index *quiz.Index
}

func New(store Store) *Server {
	return &Server{store: store}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	static, _ := fs.Sub(staticFS, "static")
	mux.Handle("GET /", withCache(http.FileServerFS(static)))
	mux.HandleFunc("GET /api/lessons", s.lessons)
	mux.HandleFunc("GET /api/topics", s.topics)
	mux.HandleFunc("GET /api/pinned", s.pinnedList)
	mux.HandleFunc("POST /api/pin", s.pinToggle)
	mux.HandleFunc("GET /api/notes", s.lessonNotes)
	mux.HandleFunc("GET /api/exercises", s.lessonExercises)
	mux.HandleFunc("POST /api/session", s.session)
	mux.HandleFunc("POST /api/check", s.check)
	mux.HandleFunc("GET /api/stats", s.statsReport)
	return mux
}

func (s *Server) lessons(w http.ResponseWriter, r *http.Request) {
	lessons, total, err := s.store.Lessons(r.Context())
	if err != nil {
		httpError(w, http.StatusInternalServerError, "db error: "+err.Error())
		return
	}
	writeJSON(w, map[string]any{"total": total, "lessons": lessons})
}

func (s *Server) topics(w http.ResponseWriter, r *http.Request) {
	topics, err := s.store.Topics(r.Context())
	if err != nil {
		httpError(w, http.StatusInternalServerError, "db error: "+err.Error())
		return
	}
	writeJSON(w, map[string]any{"topics": topics})
}

type sessionRequest struct {
	Mode   string `json:"mode"` // ru-en, en-ru, mix
	Count  int    `json:"count"`
	Lesson string `json:"lesson"`
	Topic  string `json:"topic"`
	All    bool   `json:"all"`
	Pinned bool   `json:"pinned"`
}

type question struct {
	ID            int    `json:"id"`
	Dir           string `json:"dir"`
	Prompt        string `json:"prompt"`
	Transcription string `json:"transcription,omitempty"`
	Lesson        string `json:"lesson"`
	Hint          string `json:"hint"`
	English       string `json:"english"`
	Russian       string `json:"russian"`
	Example       string `json:"example,omitempty"`
}

func (s *Server) session(w http.ResponseWriter, r *http.Request) {
	var req sessionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpError(w, http.StatusBadRequest, "bad request")
		return
	}

	var cards []db.Card
	var err error
	if req.Pinned {
		cards, err = s.store.PinnedCards(r.Context())
	} else {
		cards, err = s.store.Cards(r.Context(), req.Lesson, req.Topic, req.All)
	}
	if err != nil {
		httpError(w, http.StatusInternalServerError, "db error: "+err.Error())
		return
	}

	ids := make([]int, len(cards))
	for i := range cards {
		ids[i] = i
	}
	rand.Shuffle(len(ids), func(i, j int) { ids[i], ids[j] = ids[j], ids[i] })
	if req.Count > 0 && req.Count < len(ids) {
		ids = ids[:req.Count]
	}

	// Build session cache and quiz index from all fetched cards.
	sessionCards := make(map[int]db.Card, len(cards))
	deckCards := make([]deck.Card, len(cards))
	for i, c := range cards {
		sessionCards[c.ID] = c
		deckCards[i] = db.ToDeckCard(c)
	}

	idx := quiz.NewIndex(deckCards)

	s.mu.Lock()
	s.cards = sessionCards
	s.index = idx
	s.mu.Unlock()

	qs := make([]question, 0, len(ids))
	for _, i := range ids {
		c := cards[i]
		dir := req.Mode
		if dir != "ru-en" && dir != "en-ru" {
			dir = [2]string{"ru-en", "en-ru"}[rand.IntN(2)]
		}
		q := question{
			ID: c.ID, Dir: dir, Lesson: c.Lesson,
			English: c.English, Russian: c.Russian, Example: c.Example,
		}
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
	c, ok := s.cards[req.ID]
	idx := s.index
	s.mu.RUnlock()

	if !ok {
		var err error
		c, err = s.store.CardByID(r.Context(), req.ID)
		if err != nil {
			httpError(w, http.StatusBadRequest, "unknown card "+strconv.Itoa(req.ID))
			return
		}
		// Card is not in the current session index (e.g. user switched sessions
		// mid-quiz). Build a minimal single-card index so Accepted() works.
		idx = quiz.NewIndex([]deck.Card{db.ToDeckCard(c)})
	}
	if idx == nil {
		idx = quiz.NewIndex(nil)
	}

	dir := quiz.EnToRu
	answer := c.Russian
	if req.Dir == "ru-en" {
		dir, answer = quiz.RuToEn, c.English
	}

	verdict := "wrong"
	if req.Answer != "" {
		dc := db.ToDeckCard(c)
		switch quiz.Check(req.Answer, idx.Accepted(dc, dir), dir == quiz.RuToEn) {
		case quiz.Correct:
			verdict = "correct"
		case quiz.Typo:
			verdict = "typo"
		}
	}

	correct := verdict == "correct" || verdict == "typo"
	if err := s.store.Record(r.Context(), c.ID, correct); err != nil {
		log.Printf("stats: record error: %v", err)
	}

	writeJSON(w, map[string]any{
		"verdict":       verdict,
		"answer":        answer,
		"english":       c.English,
		"russian":       c.Russian,
		"transcription": c.Transcription,
		"pronunciation": c.Pronunciation,
		"example":       c.Example,
	})
}

func (s *Server) pinnedList(w http.ResponseWriter, r *http.Request) {
	count, ids, err := s.store.PinnedCount(r.Context())
	if err != nil {
		httpError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if ids == nil {
		ids = []int{}
	}
	writeJSON(w, map[string]any{"count": count, "ids": ids})
}

func (s *Server) pinToggle(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID  int  `json:"id"`
		Pin bool `json:"pin"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpError(w, http.StatusBadRequest, "bad request")
		return
	}
	var err error
	if req.Pin {
		err = s.store.PinCard(r.Context(), req.ID)
	} else {
		err = s.store.UnpinCard(r.Context(), req.ID)
	}
	if err != nil {
		httpError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, map[string]bool{"pinned": req.Pin})
}

func (s *Server) statsReport(w http.ResponseWriter, r *http.Request) {
	sum, improving, declining, hard, easy, err := s.store.Report(r.Context())
	if err != nil {
		httpError(w, http.StatusInternalServerError, "db error: "+err.Error())
		return
	}
	writeJSON(w, map[string]any{
		"summary":   sum,
		"improving": improving,
		"declining": declining,
		"hard":      hard,
		"easy":      easy,
	})
}

func (s *Server) lessonNotes(w http.ResponseWriter, r *http.Request) {
	idStr := r.URL.Query().Get("id")
	id, err := strconv.Atoi(idStr)
	if err != nil || id <= 0 {
		httpError(w, http.StatusBadRequest, "invalid id")
		return
	}
	notes, err := s.store.LessonNote(r.Context(), id)
	if err != nil {
		httpError(w, http.StatusInternalServerError, "db error: "+err.Error())
		return
	}
	writeJSON(w, map[string]string{"notes": notes})
}

func (s *Server) lessonExercises(w http.ResponseWriter, r *http.Request) {
	idStr := r.URL.Query().Get("id")
	id, err := strconv.Atoi(idStr)
	if err != nil || id <= 0 {
		httpError(w, http.StatusBadRequest, "invalid id")
		return
	}
	ex, err := s.store.LessonExercise(r.Context(), id)
	if err != nil {
		httpError(w, http.StatusInternalServerError, "db error: "+err.Error())
		return
	}
	writeJSON(w, map[string]string{"exercises": ex})
}

// withCache adds 1-hour Cache-Control for JS/CSS assets; HTML gets no-cache.
func withCache(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, ".js"), strings.HasSuffix(r.URL.Path, ".css"):
			w.Header().Set("Cache-Control", "public, max-age=3600")
		default:
			w.Header().Set("Cache-Control", "no-cache")
		}
		h.ServeHTTP(w, r)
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
