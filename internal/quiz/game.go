package quiz

import (
	"bufio"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"strings"

	"github.com/Jockesss/cardlet/internal/deck"
)

// Direction of a question.
type Direction int

const (
	RuToEn Direction = iota // show Russian, type English
	EnToRu                  // show English, type Russian
	Mixed                   // random per question
)

// Options configure a game session.
type Options struct {
	Direction Direction
	Count     int  // 0 = all cards
	Retry     bool // re-ask wrong cards at the end until answered correctly
}

type question struct {
	card deck.Card
	dir  Direction
}

type Game struct {
	in   *bufio.Reader
	out  io.Writer
	opts Options

	index *Index
}

func New(in io.Reader, out io.Writer, cards []deck.Card, opts Options) *Game {
	g := &Game{
		in:    bufio.NewReader(in),
		out:   out,
		opts:  opts,
		index: NewIndex(cards),
	}
	return g
}

// Run plays a session over the given cards.
func (g *Game) Run(cards []deck.Card) {
	cards = append([]deck.Card(nil), cards...)
	rand.Shuffle(len(cards), func(i, j int) { cards[i], cards[j] = cards[j], cards[i] })
	if g.opts.Count > 0 && g.opts.Count < len(cards) {
		cards = cards[:g.opts.Count]
	}

	queue := make([]question, len(cards))
	for i, c := range cards {
		d := g.opts.Direction
		if d == Mixed {
			d = Direction(rand.IntN(2))
		}
		queue[i] = question{card: c, dir: d}
	}

	total := len(queue)
	firstTry := 0
	missed := map[string]question{}
	var missedOrder []string
	asked := map[string]bool{}

	fmt.Fprintf(g.out, "\n%s  %d карточек. Пустой Enter — показать ответ, ? — подсказка, :q — выход.\n",
		bold("Cardlet"), total)

	for i := 0; i < len(queue); i++ {
		q := queue[i]
		key := q.card.English + "\x00" + q.card.Russian
		retry := asked[key]
		asked[key] = true

		ok, quit := g.ask(q, i+1, len(queue), retry)
		if quit {
			break
		}
		if ok && !retry {
			firstTry++
		}
		if !ok {
			if _, seen := missed[key]; !seen {
				missed[key] = q
				missedOrder = append(missedOrder, key)
			}
			if g.opts.Retry {
				queue = append(queue, q)
			}
		}
	}

	g.summary(total, firstTry, missed, missedOrder)
}

// ask shows one question. Returns whether it was answered correctly without
// help, and whether the user wants to quit.
func (g *Game) ask(q question, n, of int, retry bool) (ok, quit bool) {
	c := q.card
	english := q.dir == RuToEn
	accepted := g.index.Accepted(c, q.dir)
	prompt := c.Russian
	if !english {
		prompt = c.English
		if c.Transcription != "" {
			prompt += "  " + dim(c.Transcription)
		}
	}
	answer := c.English
	if !english {
		answer = c.Russian
	}

	tag := "RU → EN"
	if !english {
		tag = "EN → RU"
	}
	extra := ""
	if retry {
		extra = yellow(" ↻ повтор")
	}
	fmt.Fprintf(g.out, "\n%s %s%s\n", dim(fmt.Sprintf("[%d/%d] %s", n, of, tag)), dim(c.Section), extra)
	fmt.Fprintf(g.out, "  %s\n", bold(prompt))

	usedHint := false
	for {
		fmt.Fprint(g.out, "  > ")
		line, err := g.in.ReadString('\n')
		if err != nil && line == "" {
			return false, true
		}
		line = strings.TrimSpace(line)

		switch line {
		case ":q", ":quit", ":exit":
			return false, true
		case "?", ":h":
			usedHint = true
			fmt.Fprintf(g.out, "  %s %s\n", dim("подсказка:"), Hint(answer))
			continue
		case "":
			fmt.Fprintf(g.out, "  %s %s\n", red("✗ Ответ:"), bold(answer))
			g.details(c, english)
			g.waitEnter()
			return false, false
		}

		switch Check(line, accepted, english) {
		case Correct:
			fmt.Fprintf(g.out, "  %s", green("✓ Верно!"))
			if !sameAnswer(line, answer, english) {
				fmt.Fprintf(g.out, " %s", dim("("+answer+")"))
			}
			fmt.Fprintln(g.out)
			g.details(c, english)
			return !usedHint, false
		case Typo:
			fmt.Fprintf(g.out, "  %s %s\n", yellow("≈ Почти! Правильно пишется:"), bold(answer))
			g.details(c, english)
			return !usedHint, false
		default:
			fmt.Fprintf(g.out, "  %s %s\n", red("✗ Неверно. Правильно:"), bold(answer))
			g.details(c, english)
			fmt.Fprint(g.out, dim("  Засчитать как верный? (y — да, Enter — нет) "))
			resp, _ := g.in.ReadString('\n')
			if strings.EqualFold(strings.TrimSpace(resp), "y") {
				return !usedHint, false
			}
			return false, false
		}
	}
}

func (g *Game) details(c deck.Card, english bool) {
	if english && c.Transcription != "" {
		fmt.Fprintf(g.out, "    %s\n", dim(c.Transcription))
	}
	if c.Example != "" {
		fmt.Fprintf(g.out, "    %s %s\n", dim("пример:"), italic(c.Example))
	}
}

func (g *Game) waitEnter() {
	fmt.Fprint(g.out, dim("  (Enter — дальше)"))
	g.in.ReadString('\n')
}

func (g *Game) summary(total, firstTry int, missed map[string]question, order []string) {
	fmt.Fprintf(g.out, "\n%s\n", bold("━━━━━━━━━━ Итог ━━━━━━━━━━"))
	pct := 0
	if total > 0 {
		pct = firstTry * 100 / total
	}
	fmt.Fprintf(g.out, "  С первой попытки: %s из %d (%d%%)\n", bold(fmt.Sprint(firstTry)), total, pct)
	if len(order) == 0 {
		fmt.Fprintln(g.out, green("  Без ошибок, отлично! 🎉"))
		return
	}
	fmt.Fprintf(g.out, "  Стоит повторить (%d):\n", len(order))
	for _, k := range order {
		c := missed[k].card
		fmt.Fprintf(g.out, "    • %s — %s\n", bold(c.English), c.Russian)
	}
}

func sameAnswer(input, answer string, english bool) bool {
	return normalize(input, english) == normalize(answer, english)
}

// --- colors ---

var useColor = os.Getenv("NO_COLOR") == "" && os.Getenv("TERM") != "dumb"

func esc(code, s string) string {
	if !useColor || s == "" {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}

func bold(s string) string   { return esc("1", s) }
func dim(s string) string    { return esc("2", s) }
func italic(s string) string { return esc("3", s) }
func red(s string) string    { return esc("31", s) }
func green(s string) string  { return esc("32", s) }
func yellow(s string) string { return esc("33", s) }
