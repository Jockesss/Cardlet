// Package db provides PostgreSQL-backed storage for cards and statistics.
package db

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Jockesss/cardlet/internal/deck"
)

const historyLen = 10

// DB wraps a connection pool.
type DB struct {
	pool *pgxpool.Pool
}

// Card is a flashcard row from the database.
type Card struct {
	ID            int
	LessonID      int
	Lesson        string
	English       string
	Russian       string
	Transcription string
	Pronunciation string
	Example       string
	Learned       bool
}

// ToDeckCard converts a DB card to the deck.Card type used by quiz logic.
func ToDeckCard(c Card) deck.Card {
	return deck.Card{
		English:       c.English,
		Russian:       c.Russian,
		Transcription: c.Transcription,
		Example:       c.Example,
		Lesson:        c.Lesson,
	}
}

// CardStat holds per-card practice statistics.
type CardStat struct {
	CardID        int        `json:"cardId"`
	English       string     `json:"english"`
	Russian       string     `json:"russian"`
	Transcription string     `json:"transcription"`
	Lesson        string     `json:"lesson"`
	Correct       int        `json:"correct"`
	Wrong         int        `json:"wrong"`
	Streak        int        `json:"streak"`
	History       []bool     `json:"history"`
	LastSeen      *time.Time `json:"lastSeen"`
}

func (c *CardStat) Total() int { return c.Correct + c.Wrong }

func (c *CardStat) Accuracy() float64 {
	if t := c.Total(); t > 0 {
		return float64(c.Correct) / float64(t)
	}
	return 0
}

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
	var n int
	for _, ok := range h {
		if ok {
			n++
		}
	}
	return float64(n) / float64(len(h))
}

// Summary holds aggregate session stats.
type Summary struct {
	TotalPracticed int     `json:"totalPracticed"`
	TotalCorrect   int     `json:"totalCorrect"`
	TotalWrong     int     `json:"totalWrong"`
	Accuracy       float64 `json:"accuracy"`
}

// LessonInfo is returned by Lessons.
type LessonInfo struct {
	ID       int    `json:"id"`
	Name     string `json:"name"`
	Total    int    `json:"total"`
	Learned  int    `json:"learned"`
	HasNotes      bool   `json:"hasNotes"`
	HasExercises  bool   `json:"hasExercises"`
}

// TopicInfo is returned by Topics.
type TopicInfo struct {
	Name    string `json:"name"`
	Total   int    `json:"total"`
	Learned int    `json:"learned"`
}

// New creates a connection pool and verifies connectivity.
func New(ctx context.Context, connStr string) (*DB, error) {
	pool, err := pgxpool.New(ctx, connStr)
	if err != nil {
		return nil, err
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	return &DB{pool: pool}, nil
}

func (d *DB) Close() { d.pool.Close() }

// Migrate creates tables if they do not already exist.
func (d *DB) Migrate(ctx context.Context) error {
	_, err := d.pool.Exec(ctx, `
		CREATE TABLE IF NOT EXISTS lessons (
			id   SERIAL PRIMARY KEY,
			name TEXT NOT NULL UNIQUE
		);
		CREATE TABLE IF NOT EXISTS cards (
			id            SERIAL PRIMARY KEY,
			lesson_id     INTEGER REFERENCES lessons(id),
			english       TEXT NOT NULL,
			russian       TEXT NOT NULL,
			transcription TEXT NOT NULL DEFAULT '',
			pronunciation TEXT NOT NULL DEFAULT '',
			example       TEXT NOT NULL DEFAULT '',
			topic         TEXT NOT NULL DEFAULT '',
			learned       BOOLEAN NOT NULL DEFAULT FALSE,
			created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			UNIQUE(lesson_id, english)
		);
		ALTER TABLE cards ADD COLUMN IF NOT EXISTS topic TEXT NOT NULL DEFAULT '';
		CREATE TABLE IF NOT EXISTS card_stats (
			card_id   INTEGER PRIMARY KEY REFERENCES cards(id) ON DELETE CASCADE,
			correct   INTEGER NOT NULL DEFAULT 0,
			wrong     INTEGER NOT NULL DEFAULT 0,
			streak    INTEGER NOT NULL DEFAULT 0,
			history   JSONB NOT NULL DEFAULT '[]',
			last_seen TIMESTAMPTZ
		);
		CREATE TABLE IF NOT EXISTS pinned_cards (
			card_id INTEGER PRIMARY KEY REFERENCES cards(id) ON DELETE CASCADE
		);
		ALTER TABLE lessons ADD COLUMN IF NOT EXISTS notes      TEXT NOT NULL DEFAULT '';
		ALTER TABLE lessons ADD COLUMN IF NOT EXISTS exercises  TEXT NOT NULL DEFAULT '';
		CREATE INDEX IF NOT EXISTS cards_lesson_id_idx ON cards(lesson_id);
	`)
	return err
}

// LessonNote returns the markdown notes for the given lesson ID.
func (d *DB) LessonNote(ctx context.Context, id int) (string, error) {
	var notes string
	err := d.pool.QueryRow(ctx, `SELECT notes FROM lessons WHERE id = $1`, id).Scan(&notes)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return notes, err
}

// SaveLessonNote upserts markdown notes for a lesson, creating the lesson row if needed.
func (d *DB) SaveLessonNote(ctx context.Context, name, notes string) error {
	_, err := d.pool.Exec(ctx, `
		INSERT INTO lessons (name, notes) VALUES ($2, $1)
		ON CONFLICT (name) DO UPDATE SET notes = $1`, notes, name)
	return err
}

// LessonExercise returns the markdown exercises for the given lesson ID.
func (d *DB) LessonExercise(ctx context.Context, id int) (string, error) {
	var ex string
	err := d.pool.QueryRow(ctx, `SELECT exercises FROM lessons WHERE id = $1`, id).Scan(&ex)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return ex, err
}

// SaveLessonExercise upserts markdown exercises for a lesson, creating the lesson row if needed.
func (d *DB) SaveLessonExercise(ctx context.Context, name, exercises string) error {
	_, err := d.pool.Exec(ctx, `
		INSERT INTO lessons (name, exercises) VALUES ($2, $1)
		ON CONFLICT (name) DO UPDATE SET exercises = $1`, exercises, name)
	return err
}

// PinCard adds a card to the pinned list (idempotent).
func (d *DB) PinCard(ctx context.Context, cardID int) error {
	_, err := d.pool.Exec(ctx,
		`INSERT INTO pinned_cards (card_id) VALUES ($1) ON CONFLICT DO NOTHING`, cardID)
	return err
}

// UnpinCard removes a card from the pinned list.
func (d *DB) UnpinCard(ctx context.Context, cardID int) error {
	_, err := d.pool.Exec(ctx, `DELETE FROM pinned_cards WHERE card_id = $1`, cardID)
	return err
}

// PinnedCards returns all pinned cards.
func (d *DB) PinnedCards(ctx context.Context) ([]Card, error) {
	rows, err := d.pool.Query(ctx, `
		SELECT c.id, c.lesson_id, COALESCE(l.name,''), c.english, c.russian,
		       c.transcription, c.pronunciation, c.example, c.learned
		FROM pinned_cards pc
		JOIN cards c ON c.id = pc.card_id
		LEFT JOIN lessons l ON l.id = c.lesson_id
		ORDER BY pc.card_id
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var cards []Card
	for rows.Next() {
		var c Card
		if err := rows.Scan(&c.ID, &c.LessonID, &c.Lesson, &c.English, &c.Russian,
			&c.Transcription, &c.Pronunciation, &c.Example, &c.Learned); err != nil {
			return nil, err
		}
		cards = append(cards, c)
	}
	return cards, rows.Err()
}

// PinnedCount returns number of pinned cards and their IDs.
func (d *DB) PinnedCount(ctx context.Context) (int, []int, error) {
	rows, err := d.pool.Query(ctx, `SELECT card_id FROM pinned_cards ORDER BY card_id`)
	if err != nil {
		return 0, nil, err
	}
	defer rows.Close()
	var ids []int
	for rows.Next() {
		var id int
		if err := rows.Scan(&id); err != nil {
			return 0, nil, err
		}
		ids = append(ids, id)
	}
	return len(ids), ids, rows.Err()
}

// Lessons returns per-lesson card counts and the grand total.
func (d *DB) Lessons(ctx context.Context) ([]LessonInfo, int, error) {
	rows, err := d.pool.Query(ctx, `
		SELECT l.id,
		       l.name,
		       COUNT(c.id),
		       COUNT(c.id) FILTER (WHERE c.learned),
		       l.notes != '',
		       l.exercises != ''
		FROM lessons l
		LEFT JOIN cards c ON c.lesson_id = l.id
		GROUP BY l.id
		ORDER BY
		  CASE WHEN l.name ~ '^[0-9]+'
		       THEN (REGEXP_REPLACE(l.name, '^([0-9]+).*', '\1'))::integer
		       ELSE 0
		  END,
		  l.name
	`)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	var lessons []LessonInfo
	total := 0
	for rows.Next() {
		var li LessonInfo
		if err := rows.Scan(&li.ID, &li.Name, &li.Total, &li.Learned, &li.HasNotes, &li.HasExercises); err != nil {
			return nil, 0, err
		}
		lessons = append(lessons, li)
		total += li.Total
	}
	return lessons, total, rows.Err()
}

// Topics returns per-topic card counts for cards with a non-empty topic.
func (d *DB) Topics(ctx context.Context) ([]TopicInfo, error) {
	rows, err := d.pool.Query(ctx, `
		SELECT topic, COUNT(*), COUNT(*) FILTER (WHERE learned)
		FROM cards
		WHERE topic != ''
		GROUP BY topic
		ORDER BY MIN(id)
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var topics []TopicInfo
	for rows.Next() {
		var t TopicInfo
		if err := rows.Scan(&t.Name, &t.Total, &t.Learned); err != nil {
			return nil, err
		}
		topics = append(topics, t)
	}
	return topics, rows.Err()
}

// Cards returns cards filtered by lesson or topic and learned status.
func (d *DB) Cards(ctx context.Context, lesson, topic string, all bool) ([]Card, error) {
	q := `
		SELECT c.id, c.lesson_id, COALESCE(l.name,''), c.english, c.russian,
		       c.transcription, c.pronunciation, c.example, c.learned
		FROM cards c
		LEFT JOIN lessons l ON l.id = c.lesson_id
		WHERE ($1::text = '' OR LOWER(l.name) LIKE '%' || LOWER($1) || '%')
		  AND ($2::text = '' OR c.topic = $2)
		  AND ($3 OR c.learned = FALSE)
		ORDER BY c.id
	`
	rows, err := d.pool.Query(ctx, q, lesson, topic, all)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var cards []Card
	for rows.Next() {
		var c Card
		if err := rows.Scan(&c.ID, &c.LessonID, &c.Lesson, &c.English, &c.Russian,
			&c.Transcription, &c.Pronunciation, &c.Example, &c.Learned); err != nil {
			return nil, err
		}
		cards = append(cards, c)
	}
	return cards, rows.Err()
}

// CardByID fetches a single card.
func (d *DB) CardByID(ctx context.Context, id int) (Card, error) {
	var c Card
	err := d.pool.QueryRow(ctx, `
		SELECT c.id, c.lesson_id, COALESCE(l.name,''), c.english, c.russian,
		       c.transcription, c.pronunciation, c.example, c.learned
		FROM cards c
		LEFT JOIN lessons l ON l.id = c.lesson_id
		WHERE c.id = $1
	`, id).Scan(&c.ID, &c.LessonID, &c.Lesson, &c.English, &c.Russian,
		&c.Transcription, &c.Pronunciation, &c.Example, &c.Learned)
	if errors.Is(err, pgx.ErrNoRows) {
		return c, errors.New("card not found")
	}
	return c, err
}

// stripLeadingEmoji removes leading emoji characters and spaces from s.
func stripLeadingEmoji(s string) string {
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			break
		}
		if unicode.IsSpace(r) || r == '.' {
			s = s[len(string(r)):]
			continue
		}
		// Skip emoji ranges and other non-letter symbols
		if r > 0x2000 {
			s = s[len(string(r)):]
			continue
		}
		break
	}
	return strings.TrimSpace(s)
}

// AssignTopics sets the topic column for all cards using keyword rules.
// It is idempotent and can be run after every import.
func (d *DB) AssignTopics(ctx context.Context) error {
	_, err := d.pool.Exec(ctx, `
		UPDATE cards SET topic = CASE
			WHEN lesson_id = (SELECT id FROM lessons WHERE name = 'Числа (Numbers)') THEN 'Числа'
			WHEN lesson_id = (SELECT id FROM lessons WHERE name = '11. Telling the time') THEN 'Время'
			WHEN lesson_id IN (SELECT id FROM lessons WHERE name IN ('15. Negatives with to be','16. More negatives')) THEN 'Грамматика'
			WHEN lesson_id IN (SELECT id FROM lessons WHERE name IN ('13. Describing your day','14. Describing your week')) THEN 'Распорядок'
			WHEN lesson_id IN (SELECT id FROM lessons WHERE name IN ('9. Jobs','10. Talking about your job'))
			     AND (english ILIKE '%doctor%' OR english ILIKE '%nurse%' OR english ILIKE '%teacher%'
			          OR english ILIKE '%lawyer%' OR english ILIKE '%engineer%' OR english ILIKE '%manager%'
			          OR english ILIKE '%developer%' OR english ILIKE '%designer%' OR english ILIKE '%accountant%'
			          OR english ILIKE '%journalist%' OR english ILIKE '%chef%' OR english ILIKE '%driver%'
			          OR english ILIKE '%builder%' OR english ILIKE '%programmer%' OR english ILIKE '%tester%'
			          OR english ILIKE '%receptionist%' OR english ILIKE '%hairdresser%' OR english ILIKE '%plumber%'
			          OR english ILIKE '%carpenter%' OR english ILIKE '%waiter%' OR english ILIKE '%police%'
			          OR english ILIKE '%assistant%' OR english ILIKE '%cook%' OR english ILIKE '%sales%'
			          OR english ILIKE '%dentist%' OR english ILIKE '%vet%' OR english ILIKE '%mechanic%'
			          OR english ILIKE '%electrician%' OR english ILIKE '%firefighter%' OR english ILIKE '%judge%'
			          OR english ILIKE '%pilot%' OR english ILIKE '%scientist%' OR english ILIKE '%actor%'
			          OR english ILIKE '%artist%' OR english ILIKE '%cleaner%' OR english ILIKE '%farmer%'
			          OR english ILIKE '%gardener%' OR english ILIKE '%businessman%' OR english ILIKE '%businesswoman%'
			          OR english ILIKE '%construction%' OR english ILIKE '%waitress%')
			THEN 'Профессии'
			WHEN lesson_id = (SELECT id FROM lessons WHERE name = '10. Talking about your job') THEN 'Работа'
			WHEN lesson_id = (SELECT id FROM lessons WHERE name = '20. Places in town') THEN 'Город'
			WHEN (english ILIKE '%jacket%' OR english ILIKE '%coat%' OR english ILIKE '%hoodie%'
			      OR english ILIKE '%shirt%' OR english ILIKE '%jeans%' OR english ILIKE '%trousers%'
			      OR english ILIKE '%pants%' OR english ILIKE '%shoes%' OR english ILIKE '%boots%'
			      OR english ILIKE '%socks%' OR english ILIKE '%hat%' OR english ILIKE '%gloves%'
			      OR english ILIKE '%scarf%' OR english ILIKE '%belt%' OR english ILIKE '%ring%'
			      OR english ILIKE '%earring%' OR english ILIKE '%necklace%' OR english ILIKE '%trainers%'
			      OR english ILIKE '%sneakers%')
			THEN 'Одежда'
			WHEN lesson_id IN (SELECT id FROM lessons WHERE name IN ('5. Things you have','8. Talking about your things'))
			THEN 'Личные вещи'
			ELSE ''
		END
	`)
	return err
}

// Record saves one practice attempt for a card.
func (d *DB) Record(ctx context.Context, cardID int, correct bool) error {
	inc := func(b bool) int {
		if b {
			return 1
		}
		return 0
	}
	_, err := d.pool.Exec(ctx, `
		INSERT INTO card_stats (card_id, correct, wrong, streak, history, last_seen)
		VALUES ($1, $2, $3, $2, jsonb_build_array($4), NOW())
		ON CONFLICT (card_id) DO UPDATE SET
			correct   = card_stats.correct + $2,
			wrong     = card_stats.wrong   + $3,
			streak    = CASE WHEN $4::bool THEN card_stats.streak + 1 ELSE 0 END,
			history   = (
				SELECT jsonb_agg(v ORDER BY ord)
				FROM (
					SELECT value AS v, ordinality AS ord
					FROM jsonb_array_elements(card_stats.history) WITH ORDINALITY
					WHERE ordinality > GREATEST(0, jsonb_array_length(card_stats.history) - 9)
					UNION ALL
					SELECT to_jsonb($4::bool), 10000
				) t
			),
			last_seen = NOW()
	`, cardID, inc(correct), inc(!correct), correct)
	return err
}

// Report returns summary stats and four ranked lists.
func (d *DB) Report(ctx context.Context) (Summary, []*CardStat, []*CardStat, []*CardStat, []*CardStat, error) {
	rows, err := d.pool.Query(ctx, `
		SELECT cs.card_id, c.english, c.russian, c.transcription, COALESCE(l.name,''),
		       cs.correct, cs.wrong, cs.streak, cs.history, cs.last_seen
		FROM card_stats cs
		JOIN cards c ON c.id = cs.card_id
		LEFT JOIN lessons l ON l.id = c.lesson_id
		WHERE cs.correct + cs.wrong > 0
	`)
	if err != nil {
		return Summary{}, nil, nil, nil, nil, err
	}
	defer rows.Close()

	var allStats []*CardStat
	var sum Summary

	for rows.Next() {
		var s CardStat
		var hRaw []byte
		if err := rows.Scan(&s.CardID, &s.English, &s.Russian, &s.Transcription, &s.Lesson,
			&s.Correct, &s.Wrong, &s.Streak, &hRaw, &s.LastSeen); err != nil {
			return sum, nil, nil, nil, nil, err
		}
		_ = json.Unmarshal(hRaw, &s.History)
		allStats = append(allStats, &s)
		sum.TotalPracticed++
		sum.TotalCorrect += s.Correct
		sum.TotalWrong += s.Wrong
	}
	if err := rows.Err(); err != nil {
		return sum, nil, nil, nil, nil, err
	}

	if t := sum.TotalCorrect + sum.TotalWrong; t > 0 {
		sum.Accuracy = float64(sum.TotalCorrect) / float64(t)
	}

	var improving, declining, hard, easy []*CardStat
	for _, s := range allStats {
		switch s.Trend() {
		case "up":
			improving = append(improving, s)
		case "down":
			declining = append(declining, s)
		}
		if s.Total() >= 3 {
			hard = append(hard, s)
			easy = append(easy, s)
		}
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
	return sum, cap10(improving), cap10(declining), cap10(hard), cap10(easy), nil
}

// BulkImport inserts cards from a deck slice, skipping duplicates.
func (d *DB) BulkImport(ctx context.Context, cards []deck.Card) (int, error) {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)

	lessonCache := map[string]int{}
	imported := 0

	for _, c := range cards {
		lesson := stripLeadingEmoji(c.Lesson)
		if lesson == "" {
			lesson = "Без урока"
		}

		lessonID, ok := lessonCache[lesson]
		if !ok {
			var id int
			err := tx.QueryRow(ctx, `
				INSERT INTO lessons (name) VALUES ($1)
				ON CONFLICT (name) DO UPDATE SET name = EXCLUDED.name
				RETURNING id
			`, lesson).Scan(&id)
			if err != nil {
				return 0, err
			}
			lessonCache[lesson] = id
			lessonID = id
		}

		tag, err := tx.Exec(ctx, `
			INSERT INTO cards (lesson_id, english, russian, transcription, example)
			VALUES ($1, $2, $3, $4, $5)
			ON CONFLICT (lesson_id, english) DO NOTHING
		`, lessonID, c.English, c.Russian, c.Transcription, c.Example)
		if err != nil {
			return 0, err
		}
		imported += int(tag.RowsAffected())
	}

	return imported, tx.Commit(ctx)
}
