package service

import "testing"

func TestSameQuestion(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"Мама взрослая или это подарок для подростка?", "Это подарок взрослой маме или подростку?", true},
		{"Сколько лет маме?", "Сколько лет маме?", true},
		{"Маме больше подойдёт уход или парфюм?", "Сколько лет маме?", false},
		{"Какой уход маме ближе?", "Для какого возраста маме подарок?", false},
	}
	for _, c := range cases {
		if got := sameQuestion(c.a, c.b); got != c.want {
			t.Errorf("sameQuestion(%q, %q) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}
