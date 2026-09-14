package service

import "testing"

func TestProductMentions(t *testing.T) {
	got := productMentions("Чем отличается NIVEA derma skin clear toner от MIXIT тоник матовая кожа 12ч, и какой из них лучше для жирной кожи с порами?")
	if len(got) != 2 || got[0] != "чем отличается nivea derma skin clear toner" || got[1] != "mixit тоник матовая кожа 12ч" {
		t.Fatalf("got %q", got)
	}
	if got := productMentions("нужен тоник для жирной кожи"); got != nil {
		t.Fatalf("one product is not several: %q", got)
	}
}
