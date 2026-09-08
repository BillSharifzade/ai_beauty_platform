package planner

import (
	"testing"

	"beauty-ai/internal/dto"
)

func said(texts ...string) []dto.Message {
	out := make([]dto.Message, 0, len(texts))
	for _, text := range texts {
		out = append(out, dto.Message{Role: dto.RoleUser, Content: text})
	}
	return out
}

// The defect itself. «Подарок девушке за 100 сомон», three answered questions,
// and a list headed «Подарок маме» — a word from the prompt's examples, not
// from anything the buyer wrote.
func TestGoalKeepsTheRecipientTheBuyerNamed(t *testing.T) {
	cases := []struct {
		name     string
		goal     string
		messages []dto.Message
		want     string
	}{
		{
			name:     "the recipient several turns back still wins",
			goal:     "Подарок маме",
			messages: said("Подарок девушке за 100 сомон", "Уход", "Взрослая", "Без ограничений"),
			want:     "Подарок девушке",
		},
		{
			name:     "the right recipient is left alone",
			goal:     "Подарок девушке",
			messages: said("подарок девушке за 100 сомон"),
			want:     "Подарок девушке",
		},
		{
			name:     "a new task moves the recipient",
			messages: said("подарок девушке", "а теперь папе"),
			goal:     "Подарок маме",
			want:     "Подарок папе",
		},
		{
			name:     "two recipients in one message: either is right",
			goal:     "Подарок папе",
			messages: said("подарок маме и папе"),
			want:     "Подарок папе",
		},
		{
			name:     "a goal about nobody in particular is untouched",
			goal:     "Уход за сухой кожей",
			messages: said("подарок девушке"),
			want:     "Уход за сухой кожей",
		},
		{
			name:     "nobody named, nothing to correct",
			goal:     "Подарок маме",
			messages: said("что-нибудь в подарок до 300"),
			want:     "Подарок маме",
		},
		{
			name:     "capitalisation of the word replaced is kept",
			goal:     "Маме в подарок",
			messages: said("подарок жене"),
			want:     "Жене в подарок",
		},
		{
			name:     "buying for themselves is a recipient too",
			goal:     "Подарок маме",
			messages: said("хочу подарок себе"),
			want:     "Подарок себе",
		},
		{
			name:     "Tajik is corrected in Tajik",
			goal:     "Тӯҳфа ба модар",
			messages: said("ба хоҳарам тӯҳфа"),
			want:     "Тӯҳфа ба хоҳар",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, _ := fixGoalRecipient(c.goal, c.messages)
			if got != c.want {
				t.Errorf("goal %q → %q, want %q", c.goal, got, c.want)
			}
		})
	}
}

// «Подарок девушке и маме» is one errand for two people, and the order they
// were written in is the buyer's own priority.
func TestNamedRecipientsKeepsBothAndTheirOrder(t *testing.T) {
	got := namedRecipients(said("бюджет 1000, хочу подарок девушке и маме"))
	want := []string{"девушке", "маме"}

	if len(got) != len(want) {
		t.Fatalf("named %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("named %v, want %v", got, want)
			break
		}
	}
}

// Attribution is checked against the buyer's own words, because an unsupported
// name does not merely mislabel a line — it claims a share of the budget for
// somebody nobody mentioned.
func TestItemRecipientsAreCheckedAgainstWhatWasSaid(t *testing.T) {
	messages := said("подарок девушке и маме, бюджет 1000")

	items := []dto.SearchItem{
		{Query: "парфюмерная вода", For: "девушке"},
		{Query: "крем для рук", For: "мама"},    // another spelling of a named person
		{Query: "бальзам для губ", For: "жене"}, // never mentioned
	}

	got, changed := fixItemRecipients(items, messages)
	if !changed {
		t.Fatal("nothing was corrected")
	}
	if got[0].For != "девушке" {
		t.Errorf("a supported recipient was cleared: %q", got[0].For)
	}
	if got[1].For != "маме" {
		t.Errorf("«мама» did not fold to the dative: %q", got[1].For)
	}
	if got[2].For != "" {
		t.Errorf("a recipient nobody named survived: %q", got[2].For)
	}
}

// One person named is the ordinary list, and a label repeated on every line of
// it only ever states the obvious.
func TestItemRecipientsAreDroppedForASinglePerson(t *testing.T) {
	items := []dto.SearchItem{
		{Query: "парфюмерная вода", For: "девушке"},
		{Query: "крем для рук", For: "девушке"},
	}

	got, changed := fixItemRecipients(items, said("подарок девушке"))
	if !changed {
		t.Fatal("attribution was kept on a list for one person")
	}
	for _, it := range got {
		if it.For != "" {
			t.Errorf("%q kept a recipient on a single-person list", it.Query)
		}
	}
}

// The label is the only place the buyer can check that both halves of their
// errand survived.
func TestGoalNamesEveryRecipientServed(t *testing.T) {
	cases := []struct {
		name   string
		goal   string
		served []string
		want   string
	}{
		{
			name:   "one named, the other appended",
			goal:   "Подарок девушке",
			served: []string{"девушке", "маме"},
			want:   "Подарок девушке и маме",
		},
		{
			name:   "nobody in the goal at all",
			goal:   "Подарок",
			served: []string{"девушке", "маме"},
			want:   "Подарок девушке и маме",
		},
		{
			name:   "already names both",
			goal:   "Подарок девушке и маме",
			served: []string{"девушке", "маме"},
			want:   "Подарок девушке и маме",
		},
		{
			name:   "one person is not a split",
			goal:   "Подарок девушке",
			served: []string{"девушке"},
			want:   "Подарок девушке",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, _ := nameEveryRecipient(c.goal, c.served, false)
			if got != c.want {
				t.Errorf("goal %q → %q, want %q", c.goal, got, c.want)
			}
		})
	}
}

// Running it over its own output changes nothing, for the reason the
// single-recipient correction is checked the same way.
func TestGoalWideningIsStable(t *testing.T) {
	served := []string{"девушке", "маме"}

	first, fixed := nameEveryRecipient("Подарок девушке", served, false)
	if !fixed {
		t.Fatal("a goal naming one of two people was left as it was")
	}
	if second, again := nameEveryRecipient(first, served, false); again || second != first {
		t.Errorf("the goal moved a second time: %q → %q", first, second)
	}
}

// Words that merely contain a recipient inside them are not recipients. A
// guard that renames a list on a false match is worse than the defect it
// closes: «женский парфюм» is not a wife, and «дружеский» is not a friend.
func TestRecipientIsNotFoundInsideAnotherWord(t *testing.T) {
	for _, text := range []string{
		"нужен женский парфюм",
		"что-нибудь дружеское по цене",
		"крем для женщин",
		"мамонт",
	} {
		if who := saidRecipients(said(text)); len(who) > 0 {
			t.Errorf("%q was read as naming somebody: %v", text, who)
		}
	}
}

// The correction is idempotent: running it over its own output changes
// nothing. A goal that drifts by one word per turn is a second list.
func TestGoalCorrectionIsStable(t *testing.T) {
	messages := said("подарок девушке за 100 сомон", "Уход")

	first, fixed := fixGoalRecipient("Подарок маме", messages)
	if !fixed {
		t.Fatal("a goal naming somebody the buyer never mentioned was left as it was")
	}

	second, again := fixGoalRecipient(first, messages)
	if again || second != first {
		t.Errorf("the correction moved a second time: %q → %q", first, second)
	}
}
