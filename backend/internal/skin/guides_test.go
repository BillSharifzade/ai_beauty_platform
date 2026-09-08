package skin

import "testing"

func TestDaysSupply(t *testing.T) {
	cases := []struct {
		name                 string
		volume, dose, perDay float64
		want                 int
	}{
		{"50 ml cream, pea a day", 50, 0.5, 1, 100},
		{"cleanser twice a day", 150, 1.0, 2, 75},
		{"serum twice a week", 30, 0.3, 2.0 / 7, 350},
		{"unknown volume is zero, not a guess", 0, 0.5, 1, 0},
		{"unknown dose is zero", 50, 0, 1, 0},
		{"never used is zero", 50, 0.5, 0, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := DaysSupply(c.volume, c.dose, c.perDay); got != c.want {
				t.Fatalf("DaysSupply(%v, %v, %v) = %d, want %d", c.volume, c.dose, c.perDay, got, c.want)
			}
		})
	}
}

func TestAppsPerDay(t *testing.T) {
	all := []int{1, 2, 3, 4, 5, 6, 7}
	cases := []struct {
		name string
		kind string
		days []int
		freq string
		want float64
	}{
		{"a cream every day", "увлажнение", all, "", 1},
		{"a cleanser is used twice", "очищение", all, "", 2},
		{"morning and evening doubles", "увлажнение", all, "утром и вечером", 2},
		{"two days a week from the plan", "актив", []int{2, 5}, "", 2.0 / 7},
		{"frequency text overrides the plan", "актив", all, "2–3 раза в неделю", 2.5 / 7},
		{"once a week", "актив", all, "раз в неделю", 1.0 / 7},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := appsPerDay(c.kind, c.days, c.freq)
			if diff := got - c.want; diff > 1e-9 || diff < -1e-9 {
				t.Fatalf("appsPerDay(%q, %v, %q) = %v, want %v", c.kind, c.days, c.freq, got, c.want)
			}
		})
	}
}

func TestGuideForFallsBack(t *testing.T) {
	if g := GuideFor("очищение", ""); g.Amount == "" || g.DoseML <= 0 {
		t.Fatalf("a known step should have a guide: %+v", g)
	}
	// A hydrophilic oil is not used like a foam: the product type wins.
	oil := GuideFor("очищение", "гидрофильное масло")
	foam := GuideFor("очищение", "пенка для лица")
	if oil.How == foam.How {
		t.Fatal("a product-type override should change the technique")
	}
	if g := GuideFor("никакой", ""); g.Amount == "" || g.DoseML <= 0 {
		t.Fatalf("an unknown step still needs a usable guide, got %+v", g)
	}
}
