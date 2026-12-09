package quiz

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/Jockesss/cardlet/internal/deck"
)

// numWords maps lowercase number words (Russian and English) to their values.
var numWords = map[string]int{
	// English 0–19
	"zero": 0, "one": 1, "two": 2, "three": 3, "four": 4,
	"five": 5, "six": 6, "seven": 7, "eight": 8, "nine": 9,
	"ten": 10, "eleven": 11, "twelve": 12, "thirteen": 13,
	"fourteen": 14, "fifteen": 15, "sixteen": 16, "seventeen": 17,
	"eighteen": 18, "nineteen": 19,
	// English tens and large
	"twenty": 20, "thirty": 30, "forty": 40, "fifty": 50,
	"sixty": 60, "seventy": 70, "eighty": 80, "ninety": 90,
	"hundred": 100, "thousand": 1000,
	// Russian 0–19
	"ноль": 0, "нуль": 0,
	"один": 1, "одна": 1, "одно": 1,
	"два": 2, "две": 2,
	"три": 3, "четыре": 4, "пять": 5, "шесть": 6, "семь": 7,
	"восемь": 8, "девять": 9, "десять": 10,
	"одиннадцать": 11, "двенадцать": 12, "тринадцать": 13,
	"четырнадцать": 14, "пятнадцать": 15, "шестнадцать": 16,
	"семнадцать": 17, "восемнадцать": 18, "девятнадцать": 19,
	// Russian tens
	"двадцать": 20, "тридцать": 30, "сорок": 40, "пятьдесят": 50,
	"шестьдесят": 60, "семьдесят": 70, "восемьдесят": 80, "девяносто": 90,
	// Russian hundreds (single words)
	"сто": 100, "двести": 200, "триста": 300, "четыреста": 400,
	"пятьсот": 500, "шестьсот": 600, "семьсот": 700,
	"восемьсот": 800, "девятьсот": 900,
	// Russian large
	"тысяча": 1000,
}

// wordsToDigit converts a normalized number phrase to its digit string.
// Handles single words ("five"→"5"), tens+units ("twenty five"→"25"),
// and unit×hundred/thousand ("two hundred"→"200").
// Returns s unchanged if it is not a recognized number phrase.
func wordsToDigit(s string) string {
	if _, err := strconv.Atoi(s); err == nil {
		return s // already digits
	}
	words := strings.Fields(s)
	switch len(words) {
	case 1:
		if v, ok := numWords[words[0]]; ok {
			return strconv.Itoa(v)
		}
	case 2:
		v1, ok1 := numWords[words[0]]
		v2, ok2 := numWords[words[1]]
		if !ok1 || !ok2 {
			break
		}
		switch {
		case v1 >= 20 && v1 <= 90 && v1%10 == 0 && v2 >= 1 && v2 <= 9:
			return strconv.Itoa(v1 + v2) // "twenty five" = 25
		case v2 == 100 && v1 >= 1 && v1 <= 9:
			return strconv.Itoa(v1 * 100) // "two hundred" = 200
		case v2 == 1000 && v1 >= 1 && v1 <= 9:
			return strconv.Itoa(v1 * 1000) // "two thousand" = 2000
		}
	}
	return s
}

// Verdict is the result of checking an answer.
type Verdict int

const (
	Wrong Verdict = iota
	Typo          // accepted, but spelled slightly wrong
	Correct
)

var (
	parensRe = regexp.MustCompile(`\([^)]*\)|\[[^\]]*\]`)
	// Possessives in phrases like "brush your teeth" — any of them is fine.
	possessiveRe = regexp.MustCompile(`\b(my|your|his|her|its|our|their|one's|someone's)\b`)
)

// Check compares the user's answer against all acceptable answers.
// english reports whether the expected answers are in English.
func Check(input string, accepted []string, english bool) Verdict {
	in := normalize(input, english)
	if in == "" {
		return Wrong
	}
	best := Wrong
	for _, a := range accepted {
		for _, v := range Variants(a, english) {
			if in == v {
				return Correct
			}
			if withinTypo(in, v) {
				best = Typo
			}
		}
	}
	return best
}

// Variants returns the normalized forms of an answer that should be accepted:
// the whole string, and each alternative separated by "/", "," or ";".
//
//	"phone / mobile phone"  -> "phone / mobile phone", "phone", "mobile phone"
//	"кошелёк (мужской)"     -> "кошелек"
func Variants(answer string, english bool) []string {
	seen := map[string]bool{}
	var out []string
	add := func(s string) {
		s = normalize(s, english)
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	add(answer)
	base := parensRe.ReplaceAllString(answer, " ")
	for _, part := range strings.FieldsFunc(base, func(r rune) bool { return r == '/' || r == ',' || r == ';' }) {
		add(part)
	}
	return out
}

func normalize(s string, english bool) string {
	s = strings.ToLower(s)
	s = strings.ReplaceAll(s, "ё", "е")
	s = strings.NewReplacer("’", "'", "‘", "'", "`", "'").Replace(s)
	s = parensRe.ReplaceAllString(s, " ")
	s = strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '\'' || r == '/' {
			return r
		}
		return ' '
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	if english {
		s = strings.TrimPrefix(s, "to ")
		s = possessiveRe.ReplaceAllString(s, "your")
	}
	s = wordsToDigit(s)
	return s
}

func withinTypo(a, b string) bool {
	ra, rb := []rune(a), []rune(b)
	n := len(rb)
	var allowed int
	switch {
	case n < 4:
		allowed = 0
	case n < 8:
		allowed = 1
	default:
		allowed = 2
	}
	if allowed == 0 {
		return false
	}
	d := len(ra) - len(rb)
	if d > allowed || -d > allowed {
		return false
	}
	return levenshtein(ra, rb) <= allowed
}

func levenshtein(a, b []rune) int {
	prev := make([]int, len(b)+1)
	cur := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev, cur = cur, prev
	}
	return prev[len(b)]
}

// Hint masks an answer, keeping the first letter of every word:
// "take a shower" -> "t___ a s_____".
func Hint(answer string) string {
	answer = strings.TrimSpace(parensRe.ReplaceAllString(answer, ""))
	if i := strings.IndexAny(answer, "/,;"); i > 0 {
		answer = strings.TrimSpace(answer[:i])
	}
	var b strings.Builder
	first := true
	for _, r := range answer {
		switch {
		case !unicode.IsLetter(r):
			b.WriteRune(r)
			first = true
		case first:
			b.WriteRune(r)
			first = false
		default:
			b.WriteRune('_')
		}
	}
	return b.String()
}

// Index maps each prompt to every accepted answer for it. It handles
// duplicates like "день", which means both "day" and "afternoon".
type Index struct {
	byRu map[string][]string
	byEn map[string][]string
}

func NewIndex(cards []deck.Card) *Index {
	ix := &Index{byRu: map[string][]string{}, byEn: map[string][]string{}}
	for _, c := range cards {
		kr, ke := normalize(c.Russian, false), normalize(c.English, true)
		ix.byRu[kr] = append(ix.byRu[kr], c.English)
		ix.byEn[ke] = append(ix.byEn[ke], c.Russian)
	}
	return ix
}

// Accepted returns all answers accepted for the card in the given direction.
func (ix *Index) Accepted(c deck.Card, dir Direction) []string {
	if dir == RuToEn {
		return ix.byRu[normalize(c.Russian, false)]
	}
	return ix.byEn[normalize(c.English, true)]
}
