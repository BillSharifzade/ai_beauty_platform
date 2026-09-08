package skin

import (
	"testing"
	"time"
)

func TestTipsWeather(t *testing.T) {
	noon := time.Date(2026, 4, 10, 12, 0, 0, 0, time.UTC) // spring: no season tip

	t.Run("high UV asks for SPF and reapplication", func(t *testing.T) {
		tips := Tips(&Weather{UVMax: 8, Humidity: 50, TempC: 25}, noon)
		if len(tips) != 1 || tips[0].Kind != "spf" {
			t.Fatalf("expected one SPF tip, got %v", kinds(tips))
		}
	})

	t.Run("dry hot air adds hydration and texture", func(t *testing.T) {
		tips := Tips(&Weather{UVMax: 8, Humidity: 20, TempC: 35}, noon)
		for _, k := range []string{"spf", "hydrate", "light"} {
			if !hasKind(tips, k) {
				t.Errorf("missing %q in %v", k, kinds(tips))
			}
		}
		if hasKind(tips, "cold") {
			t.Errorf("a hot day is not a cold one: %v", kinds(tips))
		}
	})

	t.Run("cold day", func(t *testing.T) {
		tips := Tips(&Weather{UVMax: 1, Humidity: 60, TempC: -3}, noon)
		if !hasKind(tips, "cold") || !hasKind(tips, "spf") {
			t.Fatalf("expected cold and low-UV tips, got %v", kinds(tips))
		}
	})

	t.Run("no weather still has a calendar", func(t *testing.T) {
		winterEvening := time.Date(2026, 1, 10, 21, 0, 0, 0, time.UTC)
		tips := Tips(nil, winterEvening)
		if !hasKind(tips, "season") || !hasKind(tips, "evening") {
			t.Fatalf("expected season and evening tips without weather, got %v", kinds(tips))
		}
		if hasKind(tips, "spf") {
			t.Fatalf("no reading, no UV claim: %v", kinds(tips))
		}
	})
}

func TestWeatherText(t *testing.T) {
	cases := map[int]string{0: "ясно", 2: "малооблачно", 3: "пасмурно", 45: "туман", 61: "дождь", 73: "снег", 81: "ливень", 95: "гроза", 40: "переменно"}
	for code, want := range cases {
		if got := weatherText(code); got != want {
			t.Errorf("weatherText(%d) = %q, want %q", code, got, want)
		}
	}
}
