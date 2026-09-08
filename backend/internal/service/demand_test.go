package service

import (
	"strings"
	"testing"

	"beauty-ai/internal/dto"
)

// The gate that decides what a purchasing report contains.
//
// Both directions cost something and they are not symmetric. A missed request
// loses one row that the catalogue path usually counts anyway; an admitted
// question puts "что чаще покупают" on a list of things to order, which is the
// one failure that would make a buyer stop opening the screen.
func TestAsksForGoods(t *testing.T) {
	yes := []string{
		"а есть у вас мицеллярная вода?",
		"нужен крем для лица для чувствительной кожи",
		"ищу средство для снятия макияжа",
		"подскажите, продаёте ли вы солнцезащитный крем",
		"нет ли шампуня без сульфатов",
		"хочу купить духи с цитрусом",
		"покажите тушь для ресниц",
	}
	no := []string{
		"можно ли ниацинамид с ретинолом",
		"сколько хранится сыворотка после вскрытия",
		"что чаще покупают",
		"какой состав у этого крема",
		"чем они отличаются",
		"а как им пользоваться",
	}

	for _, q := range yes {
		if !asksForGoods(q) {
			t.Errorf("не распознано как спрос на товар: %q", q)
		}
	}
	for _, q := range no {
		if asksForGoods(q) {
			t.Errorf("информационный вопрос учтён как спрос: %q", q)
		}
	}
}

// The second gate, which subtracts.
//
// asksForGoods is an allow-list of buying words, and a question about a
// composition can contain every one of them: «нужен полный состав этого крема»
// asks for nothing orderable while reading, word for word, like a request for
// goods. Without this the purchasing report fills with rows no supplier sells,
// and the gap they describe — a label nobody has typed into
// products.ingredients — belongs to the catalogue screen instead.
func TestAsksAboutComposition(t *testing.T) {
	yes := []string{
		"какой состав у этого крема",
		"нужен полный состав этого крема",
		"пришлите состав, пожалуйста",
		"покажите ингредиенты этой сыворотки",
		"из чего он сделан",
		"что входит в этот шампунь",
		"есть ли INCI на эту помаду",
	}
	no := []string{
		"а есть у вас мицеллярная вода?",
		"нужен крем для лица для чувствительной кожи",
		"можно ли ниацинамид с ретинолом",
		"сколько стоит эта сыворотка",
	}

	for _, q := range yes {
		if !asksAboutComposition(q) {
			t.Errorf("вопрос про состав не распознан: %q", q)
		}
	}
	for _, q := range no {
		if asksAboutComposition(q) {
			t.Errorf("обычный вопрос принят за вопрос о составе: %q", q)
		}
	}

	// The one that matters: it passes the buying gate and must still not be
	// counted as demand.
	const both = "нужен полный состав этого крема"
	if !asksForGoods(both) {
		t.Fatalf("предпосылка теста изменилась: %q больше не читается как спрос", both)
	}
	if !asksAboutComposition(both) {
		t.Errorf("вопрос о составе попал бы в справочник спроса: %q", both)
	}
}

// The grouping key. A report that lists the same shelf gap four times because
// four people were polite about it has lost the count it exists to give.
func TestDemandSubject(t *testing.T) {
	same := []string{
		"а есть ли у вас мицеллярная вода?",
		"Здравствуйте, нужна мицеллярная вода",
		"ищу мицеллярную воду",
		"мицеллярная вода",
	}
	want := []string{
		"мицеллярная вода",
		"мицеллярная вода",
		"мицеллярную воду",
		"мицеллярная вода",
	}
	for i, q := range same {
		if got := demandSubject(q); got != want[i] {
			t.Errorf("demandSubject(%q) = %q, ожидалось %q", q, got, want[i])
		}
	}

	// Nothing orderable left after the wrapper is stripped: better no row than
	// a row keyed on "это".
	for _, q := range []string{"а есть ли у вас?", "нужно", "покажи", "???"} {
		if got := demandSubject(q); got != "" {
			t.Errorf("demandSubject(%q) = %q, ожидалась пустая строка", q, got)
		}
	}

	// A sentence that does not reduce survives verbatim rather than being
	// guessed at — and a paragraph is not a grouping key at all.
	if got := demandSubject("крем для рук с ароматом цитруса и ёлки"); got == "" {
		t.Error("нераспознанная фраза должна сохраняться целиком")
	}
	if got := demandSubject(strings.Repeat("очень длинный запрос ", 20)); got != "" {
		t.Errorf("слишком длинная фраза не должна становиться ключом: %q", got)
	}
}

// Case and spacing were the only thing separating one shelf gap from three
// rows a purchaser had to add up by eye.
func TestNormaliseTerm(t *testing.T) {
	for _, q := range []string{"Мицеллярная вода", "мицеллярная  вода", "  МИЦЕЛЛЯРНАЯ ВОДА.  "} {
		if got := normaliseTerm(q); got != "мицеллярная вода" {
			t.Errorf("normaliseTerm(%q) = %q", q, got)
		}
	}
}

// Skin type is stored in the words the report shows, so that "sensitive" and
// "чувствительная кожа" cannot appear as two different wishes for one shelf.
func TestItemAttributes(t *testing.T) {
	got := itemAttributes(dto.SearchItem{
		Query: "крем для лица", SkinType: "sensitive", Domain: "beauty",
	})
	if len(got) != 2 || got[0] != "чувствительная кожа" || got[1] != "beauty" {
		t.Errorf("itemAttributes = %v", got)
	}

	if got := itemAttributes(dto.SearchItem{Query: "шампунь"}); len(got) != 0 {
		t.Errorf("без атрибутов ожидался пустой список, получено %v", got)
	}
}

// A long phrasing is evidence, not a payload: it is shown in a table cell.
func TestClipExample(t *testing.T) {
	long := strings.Repeat("а", maxExampleLen+50)
	got := clipExample(long)
	if len([]rune(got)) != maxExampleLen+1 {
		t.Errorf("длина обрезанного примера = %d", len([]rune(got)))
	}
	if got := clipExample("  нужна   мицеллярная\nвода "); got != "нужна мицеллярная вода" {
		t.Errorf("clipExample = %q", got)
	}
}
