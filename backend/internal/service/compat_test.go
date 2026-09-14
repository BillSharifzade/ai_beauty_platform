package service

import "testing"

// A skin type is not a question about chemistry.
func TestAsksCompatibilityIgnoresCombinationSkin(t *testing.T) {
	if asksCompatibility("Соберите вечерний уход: тоник с кислотами и сыворотка с ретинолом. Кожа комбинированная, поры.") {
		t.Fatal("«кожа комбинированная» is a skin type, not a compatibility question")
	}
	if !asksCompatibility("можно ли ниацинамид и ретинол наносить вместе?") {
		t.Fatal("a compatibility question must still be one")
	}
	if !asksCompatibility("как комбинировать кислоты с ретинолом") {
		t.Fatal("the verb still asks about chemistry")
	}
}
