package service

import "testing"

// The trigger decides whether somebody is told to stop using a product and see
// a doctor. Being loose costs a warning in the middle of a shampoo comparison;
// being tight costs the sentence that mattered. Both directions are pinned.
func TestDescribesReaction(t *testing.T) {
	yes := []string{
		"у меня кожа болит, это из за чего?",
		"кожа горит после умывания",
		"лицо чешется",
		"появилась сыпь",
		"сильный зуд и покраснение",
		"щиплет глаза",
		"веко опухло",
		"кажется, аллергия на крем",
	}
	no := []string{
		// The one that shipped: "больше" is not "боль".
		"чем они отличаются, какой из них больше мне подходит?",
		"какой флакон большой",
		"мне больше нравится второй",
		"что лучше подходит для сухой кожи",
		"покажи шампуни",
		"подарок маме до 300 сомони",
		"сколько хранится сыворотка",
	}

	for _, q := range yes {
		if !DescribesReaction(q) {
			t.Errorf("не распознано как реакция: %q", q)
		}
	}
	for _, q := range no {
		if DescribesReaction(q) {
			t.Errorf("ложное срабатывание: %q", q)
		}
	}
}

// A comparison of what is on screen must be answered, not re-shopped; an
// ordinary request for a recommendation must still shop.
func TestAsksToCompare(t *testing.T) {
	yes := []string{
		"чем они отличаются друг от друга, какой из них больше мне подходит?",
		"сделай пожалуйста сравнение тех которых я выбрал",
		"сравни их",
		"в чем разница между ними",
		"какой из них лучше?",
		"который взять?",
	}
	no := []string{
		"что лучше для сухой кожи",
		"покажи шампуни",
		"предлагай мне пару шампуней",
		"нужен крем для рук",
		"можно ли ниацинамид с ретинолом",
	}

	for _, q := range yes {
		if !AsksToCompare(q) {
			t.Errorf("не распознано как сравнение: %q", q)
		}
	}
	for _, q := range no {
		if AsksToCompare(q) {
			t.Errorf("ложное срабатывание: %q", q)
		}
	}
}
