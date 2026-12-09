package quiz

import "testing"

func TestCheck(t *testing.T) {
	tests := []struct {
		input    string
		accepted []string
		english  bool
		want     Verdict
	}{
		{"phone", []string{"phone / mobile phone"}, true, Correct},
		{"Mobile Phone", []string{"phone / mobile phone"}, true, Correct},
		{"кошелек", []string{"кошелёк (мужской)"}, false, Correct},
		{"закат", []string{"сумерки, закат"}, false, Correct},
		{"brush my teeth", []string{"brush your teeth"}, true, Correct},
		{"to wake up", []string{"wake up"}, true, Correct},
		{"flat", []string{"flat (BrE) / apartment (AmE)"}, true, Correct},
		{"umbrela", []string{"umbrella"}, true, Typo},
		{"afternoon", []string{"day", "afternoon"}, true, Correct},
		{"bad", []string{"bag"}, true, Wrong}, // too short for typo tolerance
		{"кот", []string{"собака"}, false, Wrong},
		{"", []string{"bag"}, true, Wrong},
		// number word ↔ digit equivalence
		{"5", []string{"five"}, true, Correct},
		{"five", []string{"5"}, true, Correct},
		{"25", []string{"twenty-five"}, true, Correct},
		{"twenty five", []string{"25"}, true, Correct},
		{"5", []string{"пять"}, false, Correct},
		{"пять", []string{"5"}, false, Correct},
		{"25", []string{"двадцать пять"}, false, Correct},
		{"200", []string{"двести"}, false, Correct},
		{"двести", []string{"200"}, false, Correct},
		// dash tolerance: missing dash should still be Correct
		{"что то", []string{"что-то"}, false, Correct},
		{"кто нибудь", []string{"кто-нибудь"}, false, Correct},
		{"well known", []string{"well-known"}, true, Correct},
		// uppercase tolerance: Cyrillic upper case
		{"КОШЕЛЁК", []string{"кошелёк"}, false, Correct},
		{"Что То", []string{"что-то"}, false, Correct},
	}
	for _, tt := range tests {
		if got := Check(tt.input, tt.accepted, tt.english); got != tt.want {
			t.Errorf("Check(%q, %q) = %v, want %v", tt.input, tt.accepted, got, tt.want)
		}
	}
}

func TestHint(t *testing.T) {
	if got := Hint("take a shower / have a shower"); got != "t___ a s_____" {
		t.Errorf("Hint = %q", got)
	}
	if got := Hint("кошелёк (мужской)"); got != "к______" {
		t.Errorf("Hint = %q", got)
	}
}
