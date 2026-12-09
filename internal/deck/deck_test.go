package deck

import (
	"strings"
	"testing"
)

const sample = `---
tags:
  - english
---

# Words

| English | Транскрипция | Русский | Пример | Откуда | Статус |
|---|---|---|---|---|---|
| | | | | | ⚪ |

### [[5. Things you have]]

**👜 Личные вещи**

| English | Транскрипция | Русский | Пример | Откуда | Статус |
|---|---|---|---|---|---|
| wallet | /ˈwɒlɪt/ | кошелёк (мужской) | My **wallet** is black. | [[5. Things you have]] | ⚪ |
| keys | /kiːz/ | ключи |  | [[5. Things you have]] | 🟢 |

> [!tip] go home — not a card

## Other

- cat — кошка
- собака - dog
- just a sentence without translation
`

func TestParse(t *testing.T) {
	cards, err := Parse(strings.NewReader(sample))
	if err != nil {
		t.Fatal(err)
	}
	if len(cards) != 4 {
		t.Fatalf("got %d cards: %+v", len(cards), cards)
	}
	w := cards[0]
	if w.English != "wallet" || w.Russian != "кошелёк (мужской)" || w.Transcription != "/ˈwɒlɪt/" ||
		w.Example != "My wallet is black." || w.Lesson != "5. Things you have" || w.Section != "👜 Личные вещи" {
		t.Errorf("unexpected card: %+v", w)
	}
	if !cards[1].Learned() {
		t.Errorf("keys should be learned")
	}
	if cards[2].English != "cat" || cards[2].Russian != "кошка" {
		t.Errorf("list line: %+v", cards[2])
	}
	if cards[3].English != "dog" || cards[3].Russian != "собака" {
		t.Errorf("reversed list line: %+v", cards[3])
	}
}
