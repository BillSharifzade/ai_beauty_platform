package retrieve

import "testing"

func form(s string) brandForm { return brandForm{words: brandWords(s)} }

func TestBrandScoring(t *testing.T) {
	cases := []struct {
		brand, query string
		want         bool
	}{
		{"Vivienne Sabo", "мне нужен vivene sabo", true},
		{"Vivienne Sabo", "Есть ли VIVIENNE SABÓ сыворотка", true},
		{"вивьен сабо", "вивен сабо", true},
		{"вивьен сабо", "вивиен сабо", true},
		{"вивьен сабо", "а вивьен сабо есть?", true},
		{"Round Lab", "раунд лаб тонер", true},
		{"Dr.Althea", "dr althea 345", true},
		{"Кря Кря", "нужен крем для рук", false},
		{"Vivienne Sabo", "сыворотка с ретинолом", false},
	}
	for _, c := range cases {
		score, matched := scoreForm(form(c.brand), queryWords(c.query))
		got := score >= brandAccept && len(matched) >= len(brandWords(c.brand))
		if got != c.want {
			t.Errorf("%q in %q: score %.2f matched %v, want %v", c.brand, c.query, score, matched, c.want)
		}
	}
}

func testIndex() *brandIndex {
	idx := &brandIndex{kinds: map[string]bool{}}
	for _, k := range []string{"сыворотка", "крем", "тонер", "тоник", "помада", "шампунь", "тушь"} {
		idx.kinds[stem(k)] = true
	}
	for _, name := range []string{
		"Avene", "Vivienne Sabo", "Dabo", "Round Lab", "Anua", "Lindsay", "Chloe", "Tenzero",
		"Perwoll", "Prada", "Crome", "Тоника", "Garnier", "L'Oreal", "Я САМАЯ", "Dr.Althea", "Vichy",
	} {
		e := brandEntry{Name: name, Products: 10, shortest: 99}
		e.forms = append(e.forms, form(name))
		for _, w := range brandWords(name) {
			if n := len([]rune(w)); n < e.shortest {
				e.shortest = n
			}
		}
		idx.entries = append(idx.entries, e)
	}
	idx.entries[1].forms = append(idx.entries[1].forms, form("вивьен сабо"))
	return idx
}

func TestDetect(t *testing.T) {
	idx := testIndex()
	cases := map[string]string{
		"vivene sabo":                        "Vivienne Sabo",
		"мне нужен вивен сабо":               "Vivienne Sabo",
		"есть ли avene":                      "Avene",
		"anua тонер":                         "Anua",
		"раунд лаб тонер":                    "Round Lab",
		"garnie шампунь":                     "Garnier",
		"loreal тушь":                        "L'Oreal",
		"dr althea 345 крем":                 "Dr.Althea",
		"хочу vichy":                         "Vichy",
		"сыворотка с ретинолом":              "",
		"нужен крем для рук":                 "",
		"а этот товар у вас есть":            "",
		"сыворотка для лица":                 "",
		"а есть что-то дешевле с ретинолом?": "",
		"тонер":                              "",
		"тоник для лица":                     "",
		"шампунь от перхоти":                 "",
		"помада":                             "",
		"самая дешёвая помада":               "",
	}
	for q, want := range cases {
		got := ""
		if hit := idx.detect(queryWords(q)); hit != nil {
			got = hit.Name
		}
		if got != want {
			t.Errorf("%q: got %q, want %q", q, got, want)
		}
	}
}

func TestSameKind(t *testing.T) {
	if !SameKind("сыворотка", "сыворотки") || !SameKind("сыворотка для лица", "сыворотки") {
		t.Error("serum kinds should match")
	}
	if SameKind("бальзам для губ", "крем для рук") {
		t.Error("balm and cream should not match")
	}
}
