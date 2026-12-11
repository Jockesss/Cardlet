package web

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Jockesss/cardlet/internal/db"
)

// fakeStore is an in-memory Store for tests.
type fakeStore struct {
	cards []db.Card
	stats map[int]*db.CardStat
}

func newFakeStore(cards []db.Card) *fakeStore {
	return &fakeStore{cards: cards, stats: map[int]*db.CardStat{}}
}

func (f *fakeStore) Lessons(_ context.Context) ([]db.LessonInfo, int, error) {
	m := map[string]*db.LessonInfo{}
	var order []string
	for _, c := range f.cards {
		li, ok := m[c.Lesson]
		if !ok {
			li = &db.LessonInfo{Name: c.Lesson}
			m[c.Lesson] = li
			order = append(order, c.Lesson)
		}
		li.Total++
		if c.Learned {
			li.Learned++
		}
	}
	out := make([]db.LessonInfo, len(order))
	total := 0
	for i, name := range order {
		out[i] = *m[name]
		total += out[i].Total
	}
	return out, total, nil
}

func (f *fakeStore) Topics(_ context.Context) ([]db.TopicInfo, error) {
	return nil, nil
}

func (f *fakeStore) Cards(_ context.Context, lesson, topic string, all bool) ([]db.Card, error) {
	var out []db.Card
	for _, c := range f.cards {
		if !all && c.Learned {
			continue
		}
		if lesson != "" && !strings.Contains(strings.ToLower(c.Lesson), strings.ToLower(lesson)) {
			continue
		}
		out = append(out, c)
	}
	return out, nil
}

func (f *fakeStore) CardByID(_ context.Context, id int) (db.Card, error) {
	for _, c := range f.cards {
		if c.ID == id {
			return c, nil
		}
	}
	return db.Card{}, errors.New("not found")
}

func (f *fakeStore) Record(_ context.Context, cardID int, correct bool) error {
	s, ok := f.stats[cardID]
	if !ok {
		s = &db.CardStat{CardID: cardID}
		f.stats[cardID] = s
	}
	if correct {
		s.Correct++
		s.Streak++
	} else {
		s.Wrong++
		s.Streak = 0
	}
	s.History = append(s.History, correct)
	return nil
}

func (f *fakeStore) Report(_ context.Context) (db.Summary, []*db.CardStat, []*db.CardStat, []*db.CardStat, []*db.CardStat, error) {
	return db.Summary{}, nil, nil, nil, nil, nil
}
func (f *fakeStore) PinCard(_ context.Context, _ int) error              { return nil }
func (f *fakeStore) UnpinCard(_ context.Context, _ int) error            { return nil }
func (f *fakeStore) PinnedCards(_ context.Context) ([]db.Card, error)    { return nil, nil }
func (f *fakeStore) PinnedCount(_ context.Context) (int, []int, error)   { return 0, []int{}, nil }
func (f *fakeStore) LessonNote(_ context.Context, _ int) (string, error)     { return "", nil }
func (f *fakeStore) LessonExercise(_ context.Context, _ int) (string, error) { return "", nil }

func TestAPI(t *testing.T) {
	store := newFakeStore([]db.Card{
		{ID: 1, Lesson: "Lesson 1", English: "wallet", Russian: "кошелёк (мужской)", Transcription: "/ˈwɒlɪt/", Learned: false},
		{ID: 2, Lesson: "Lesson 1", English: "keys", Russian: "ключи", Learned: true},
	})
	srv := httptest.NewServer(New(store).Handler())
	defer srv.Close()

	post := func(path, body string, out any) {
		t.Helper()
		res, err := http.Post(srv.URL+path, "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode != 200 {
			t.Fatalf("%s: status %d", path, res.StatusCode)
		}
		json.NewDecoder(res.Body).Decode(out)
	}

	var sess struct{ Questions []question }
	post("/api/session", `{"mode":"en-ru","count":0}`, &sess)
	if len(sess.Questions) != 1 || sess.Questions[0].Prompt != "wallet" {
		t.Fatalf("learned card should be skipped: %+v", sess.Questions)
	}
	q := sess.Questions[0]
	if q.Transcription != "/ˈwɒlɪt/" || q.Hint != "к______" {
		t.Errorf("unexpected question: %+v", q)
	}

	var res struct{ Verdict, Answer string }
	post("/api/check", `{"id":1,"dir":"en-ru","answer":"Кошелек"}`, &res)
	if res.Verdict != "correct" || res.Answer != "кошелёк (мужской)" {
		t.Errorf("check: %+v", res)
	}
	post("/api/check", `{"id":1,"dir":"ru-en","answer":"walet"}`, &res)
	if res.Verdict != "typo" {
		t.Errorf("typo: %+v", res)
	}

	r, _ := http.Get(srv.URL + "/")
	if r.StatusCode != 200 {
		t.Errorf("index: %d", r.StatusCode)
	}
}
