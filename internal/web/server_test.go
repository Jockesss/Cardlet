package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const notes = `### Lesson 1

| English | Транскрипция | Русский | Статус |
|---|---|---|---|
| wallet | /ˈwɒlɪt/ | кошелёк (мужской) | ⚪ |
| keys | /kiːz/ | ключи | 🟢 |
`

func TestAPI(t *testing.T) {
	file := filepath.Join(t.TempDir(), "words.md")
	if err := os.WriteFile(file, []byte(notes), 0o644); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(New(file).Handler())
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
	post("/api/check", `{"id":0,"dir":"en-ru","answer":"Кошелек"}`, &res)
	if res.Verdict != "correct" || res.Answer != "кошелёк (мужской)" {
		t.Errorf("check: %+v", res)
	}
	post("/api/check", `{"id":0,"dir":"ru-en","answer":"walet"}`, &res)
	if res.Verdict != "typo" {
		t.Errorf("typo: %+v", res)
	}

	r, _ := http.Get(srv.URL + "/")
	if r.StatusCode != 200 {
		t.Errorf("index: %d", r.StatusCode)
	}
}
