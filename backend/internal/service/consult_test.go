package service

import (
	"beauty-ai/internal/db/sqlc"
	"beauty-ai/internal/dto"
	"strings"
	"testing"
)

// The dialogue these tests are cut from, in the order it happened:
//
//	assistant  «Уход за губами на каждый день» — one position, not approved
//	buyer      а кто производитель? и цена какая?
//	assistant  Производитель — Loya, цена 13 сомони… могу коротко сравнить
//	           его с Sanoro по объёму и цене.
//	buyer      давай
//	assistant  Уточните, пожалуйста, какой именно бальзам сравнить с Sanoro:
//	           что у вас сейчас на экране?
//	buyer      loya and sanoro
//	assistant  Уточните, какой именно бальзам у Loya и какой у Sanoro?
//	buyer      так ты сам предложил
//	assistant  Нужно уточнить, какие именно бальзамы вы сравниваете: что у вас
//	           сейчас открыто на экране?
//
// Two things went wrong. The assistant could not see the offer it had itself
// made, so "давай" referred to nothing; and having asked a question it kept
// asking it after being answered.

func dialogue() []dto.Message {
	return []dto.Message{
		{Role: dto.RoleUser, Content: "нужен уход за губами"},
		{Role: dto.RoleAssistant, Content: "Собрал «Уход за губами на каждый день»."},
		{Role: dto.RoleUser, Content: "а кто производитель? и цена какая?"},
		{Role: dto.RoleAssistant, Content: "Производитель — Loya, цена 13 сомони. " +
			"Могу коротко сравнить его с Sanoro по объёму и цене."},
		{Role: dto.RoleUser, Content: "давай"},
	}
}

func TestConsultOfferIsTheAssistantsOwnLastReply(t *testing.T) {
	offer := consultOffer(dialogue())

	if !strings.Contains(offer, "Sanoro") {
		t.Fatalf("the offer the buyer said «давай» to was lost: %q", offer)
	}
	if strings.Contains(offer, "давай") {
		t.Fatalf("the buyer's own words leaked into the assistant's offer: %q", offer)
	}
}

// The whole reason consultSubject is buyer-only is that the model's guesses
// must not come back as things the buyer said. Widening the sheet must not
// have quietly undone that.
func TestConsultSubjectStaysBuyerOnly(t *testing.T) {
	subject := consultSubject(dialogue())

	if strings.Contains(subject, "Loya") || strings.Contains(subject, "Sanoro") {
		t.Fatalf("the assistant's own words reached the buyer's subject: %q", subject)
	}
	if !strings.Contains(subject, "давай") {
		t.Fatalf("the buyer's last words are missing from the subject: %q", subject)
	}
}

func TestAcceptsOffer(t *testing.T) {
	compare := "Производитель — Loya, цена 13 сомони. " +
		"Могу коротко сравнить его с Sanoro по объёму и цене."
	shop := "Собрал «Уход за губами». Могу показать полку или подобрать ещё."

	cases := []struct {
		reply string
		offer string
		want  bool
		why   string
	}{
		{"давай", compare, true, "the reported turn"},
		{"да, пожалуйста", compare, true, "an acceptance with a filler in it"},
		{"сравни", compare, true, "naming the offered thing accepts it"},
		{"давай", shop, false, "an offer to shop is the planner's"},
		{"давай", "", false, "nothing was offered"},
		{"давай соберём список на неделю для всей семьи", compare, false,
			"a request that happens to start with давай is a request"},
		{"а сколько стоит", compare, false, "a question is not an acceptance"},
		{"loya and sanoro", compare, false, "naming brands is not an acceptance"},
	}

	for _, c := range cases {
		if got := AcceptsOffer(c.reply, c.offer); got != c.want {
			t.Errorf("AcceptsOffer(%q, …) = %v, want %v (%s)", c.reply, got, c.want, c.why)
		}
	}
}

func TestConsultAskedCollectsAnsweredQuestions(t *testing.T) {
	messages := append(dialogue(),
		dto.Message{Role: dto.RoleAssistant, Content: "Уточните, пожалуйста, какой именно бальзам сравнить с Sanoro?"},
		dto.Message{Role: dto.RoleUser, Content: "loya and sanoro"},
	)

	asked := consultAsked(messages)
	if len(asked) != 1 {
		t.Fatalf("expected the one answered question, got %d: %v", len(asked), asked)
	}
	if !strings.Contains(asked[0], "какой именно бальзам") {
		t.Fatalf("wrong question remembered: %q", asked[0])
	}
}

// A question nobody has answered yet is not a repeat waiting to happen — it is
// the question currently on screen, and the buyer's reply to it is the next
// turn.
func TestConsultAskedIgnoresAnUnansweredQuestion(t *testing.T) {
	messages := []dto.Message{
		{Role: dto.RoleUser, Content: "нужен бальзам"},
		{Role: dto.RoleAssistant, Content: "Для губ или для рук?"},
	}

	if asked := consultAsked(messages); asked != nil {
		t.Fatalf("an unanswered question must not count as asked: %v", asked)
	}
}

func TestConsultAskedKeepsOnlyTheRecentOnes(t *testing.T) {
	messages := []dto.Message{}
	for i := range 6 {
		messages = append(messages,
			dto.Message{Role: dto.RoleAssistant, Content: strings.Repeat("q", i+1) + "?"},
			dto.Message{Role: dto.RoleUser, Content: "не знаю"},
		)
	}

	asked := consultAsked(messages)
	if len(asked) != maxAskedBack {
		t.Fatalf("expected %d questions, got %d", maxAskedBack, len(asked))
	}
	if asked[len(asked)-1] != "qqqqqq?" {
		t.Fatalf("the most recent question was dropped: %v", asked)
	}
}

func TestOnlyAsks(t *testing.T) {
	cases := []struct {
		text string
		want bool
		why  string
	}{
		{
			"Уточните, пожалуйста, какой именно бальзам сравнить с Sanoro: " +
				"что у вас сейчас на экране?",
			true,
			"the live repeat: one sentence, and it is a question",
		},
		{
			"Нужно уточнить, какие именно бальзамы вы сравниваете. " +
				"Что у вас сейчас открыто на экране?",
			true,
			"two sentences, both of them asking",
		},
		{
			"Loya — объём 15 мл, цена 13 сомони. Sanoro — объём 10 мл, цена 18 сомони. " +
				"Я бы взял Loya: больше объём и дешевле. Показать полку?",
			false,
			"an answer that ends with an offer is an answer",
		},
		{
			"Производитель — Loya, цена 13 сомони.",
			false,
			"no question at all",
		},
		{
			"Хорошо. Какой у вас тип кожи?",
			true,
			"a filler word in front of a question is still just a question",
		},
	}

	for _, c := range cases {
		if got := onlyAsks(c.text); got != c.want {
			t.Errorf("onlyAsks(%q) = %v, want %v (%s)", c.text, got, c.want, c.why)
		}
	}
}

// The fallback is a legitimate reply and must not be mistaken for a repeat: it
// says what it is doing before it asks.
func TestOnlyAsksLetsTheFallbackThrough(t *testing.T) {
	if onlyAsks(consultFallback) {
		t.Fatal("the consultation fallback was read as an empty repeat")
	}
}

func TestSplitSentences(t *testing.T) {
	got := splitSentences("Первое. Второе? Третье!")
	if len(got) != 3 {
		t.Fatalf("expected three sentences, got %d: %q", len(got), got)
	}
	if strings.TrimSpace(got[1]) != "Второе?" {
		t.Fatalf("the question mark was lost: %q", got[1])
	}
}

func TestScreenTextCarriesTheWordsTheShelfIsSearchedBy(t *testing.T) {
	text := screenText("Уход за губами на каждый день", []consultPosition{{
		Position: "бальзам для губ",
		Variants: []consultChosen{
			{Name: "Loya Lip Balm", Brand: "Loya", Type: "бальзам для губ"},
			{Name: "Sanoro Lip Care", Brand: "Sanoro", Type: "бальзам для губ"},
		},
	}})

	for _, want := range []string{"бальзам для губ", "Loya", "Sanoro", "Уход за губами"} {
		if !strings.Contains(text, want) {
			t.Errorf("%q is missing from the shelf lookup: %q", want, text)
		}
	}
}

func TestScreenTextSaysNothingAboutNothing(t *testing.T) {
	if text := screenText("Уход за губами", nil); text != "" {
		t.Fatalf("an empty screen produced search terms: %q", text)
	}
}

func TestPositionsOnlyKeepsTheAmounts(t *testing.T) {
	got := positionsOnly([]dto.SearchItem{
		{Query: "бальзам для губ", Qty: 2, Unit: "шт"},
		{Query: "крем для рук"},
	})

	if len(got) != 2 {
		t.Fatalf("expected two positions, got %d", len(got))
	}
	if got[0].Amount != "2 шт" {
		t.Errorf("amount lost: %q", got[0].Amount)
	}
	if got[1].Amount != "" {
		t.Errorf("an amount nobody counted was invented: %q", got[1].Amount)
	}
	if got[0].Variants != nil {
		t.Error("positions with no shop to price them must carry no products")
	}
}

func TestVariantIDsPutsTheChosenFirstAndDoesNotRepeat(t *testing.T) {
	chosen := sqlc.PriceCandidatesRow{ID: 7}
	got := variantIDs(resolvedItem{
		chosen: &chosen,
		options: []sqlc.PriceCandidatesRow{
			{ID: 5}, {ID: 7}, {ID: 9},
		},
	})

	want := []int64{7, 5, 9}
	if len(got) != len(want) {
		t.Fatalf("expected %v, got %v", want, got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("expected %v, got %v", want, got)
		}
	}
}

func TestVariantIDsIsBounded(t *testing.T) {
	options := make([]sqlc.PriceCandidatesRow, 0, 30)
	for i := range 30 {
		options = append(options, sqlc.PriceCandidatesRow{ID: int64(i + 1)})
	}

	if got := variantIDs(resolvedItem{options: options}); len(got) != maxScreenVariants {
		t.Fatalf("expected %d variants, got %d", maxScreenVariants, len(got))
	}
}

func TestVariantIDsOfNothing(t *testing.T) {
	if got := variantIDs(resolvedItem{}); len(got) != 0 {
		t.Fatalf("a position nothing answered produced %v", got)
	}
}

// The chips under a consultation, and the four rules the schema cannot state.
//
// The turn they come from: «какие духи подходят парням» was answered with two
// questions in one sentence, the answers to both spelled out inside it, and
// nothing to press — while the planner had been asking one question with
// buttons under it all along.
func TestChipsFor(t *testing.T) {
	cases := []struct {
		name     string
		answer   string
		proposed []string
		want     int
		why      string
	}{
		{
			name:     "a question with a finite choice keeps its chips",
			answer:   "Какой аромат ближе?",
			proposed: []string{"Свежий", "Древесный", "Сладкий"},
			want:     3,
		},
		{
			name:     "an answer that asks nothing offers nothing",
			answer:   "У нас есть туалетная вода Loya, 180 сомони.",
			proposed: []string{"Свежий", "Древесный"},
			want:     0,
			why:      "options belong to a question; under a statement they re-ask it",
		},
		{
			name: "a question with a full stop is still a question",
			answer: "Чтобы подсказать по мужским ароматам, нужно уточнить, " +
				"что вам ближе по направлению.",
			proposed: []string{"Свежий", "Древесный", "Сладкий"},
			want:     3,
			why: "the live turn: the model asked without a question mark, and " +
				"the chips were thrown away for want of punctuation",
		},
		{
			name:     "one option is not a choice",
			answer:   "Кожа скорее сухая?",
			proposed: []string{"Да"},
			want:     0,
			why: "the planner's rule in toRefinement, and the same reason: " +
				"a single chip is an answer picked for the buyer",
		},
		{
			name:     "prose does not fit on a chip",
			answer:   "Какой аромат ближе?",
			proposed: []string{"Свежий", "мне кажется, что древесный подойдёт лучше всего"},
			want:     0,
			why:      "one survivor is not a choice either",
		},
		{
			name:     "a chip is an answer, never another question",
			answer:   "Какой аромат ближе?",
			proposed: []string{"Свежий", "Древесный", "А что посоветуете?"},
			want:     2,
		},
		{
			name:     "repeats and blanks are dropped",
			answer:   "Какой аромат ближе?",
			proposed: []string{"Свежий", "  ", "свежий", "Древесный"},
			want:     2,
		},
		{
			name:   "a row of chips is not a menu",
			answer: "Какой аромат ближе?",
			proposed: []string{
				"Свежий", "Древесный", "Сладкий", "Цитрусовый", "Пудровый", "Фужерный",
			},
			want: maxConsultOptions,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := chipsFor(c.answer, c.proposed); len(got) != c.want {
				t.Errorf("chipsFor(%q, %v) = %v, want %d of them (%s)",
					c.answer, c.proposed, got, c.want, c.why)
			}
		})
	}
}
