package main

import (
	"fmt"
	"github.com/Jockesss/cardlet/internal/deck"
)

func main() {
	cards, _ := deck.Load("/Users/andrewkim/Desktop/my_library/English")
	seen := map[string]bool{}
	withTr := 0
	for _, c := range cards {
		if !seen[c.Lesson] {
			seen[c.Lesson] = true
			fmt.Printf("Lesson: %q\n", c.Lesson)
		}
		if c.Transcription != "" {
			withTr++
		}
	}
	fmt.Printf("\nTotal: %d cards, %d with transcription\n", len(cards), withTr)
}
