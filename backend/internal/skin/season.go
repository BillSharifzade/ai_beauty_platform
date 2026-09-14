package skin

import (
	"fmt"
	"time"
)

// Season is the routine's weather mode: what the air outside asks of the
// skin today, and why the plan leans the way it does.
type Season struct {
	Key   string `json:"key"`   // winter | summer | mid
	Title string `json:"title"` // «зимний режим»
	Why   string `json:"why"`   // one sentence over the numbers
}

// SeasonOf reads the mode off the weather. Cold and dry air strips water
// from the skin — the plan leans to richer textures and fewer acids; hot and
// bright wants lighter textures and SPF first. Between the two the plan is
// the plan. No weather → the calendar decides, and the sentence says so.
func SeasonOf(w *Weather, now time.Time) Season {
	if w == nil || w.FetchedAt.IsZero() {
		m := now.Month()
		if m == time.December || m == time.January || m == time.February {
			return Season{Key: "winter", Title: "зимний режим", Why: "по календарю зима: без сводки погоды план считает воздух сухим и холодным"}
		}
		if m >= time.June && m <= time.August {
			return Season{Key: "summer", Title: "летний режим", Why: "по календарю лето: без сводки погоды план считает солнце сильным"}
		}
		return Season{Key: "mid", Title: "обычный режим", Why: "межсезонье: план без поправок на погоду"}
	}
	switch {
	case w.TempC <= 8 || (w.TempC <= 14 && w.Humidity <= 35):
		return Season{Key: "winter", Title: "зимний режим",
			Why: fmt.Sprintf("%.0f° и влажность %.0f%%: сухой холодный воздух — плотнее крем, меньше кислот, умывание мягче", w.TempC, w.Humidity)}
	case w.TempC >= 27 || w.UVMax >= 7:
		return Season{Key: "summer", Title: "летний режим",
			Why: fmt.Sprintf("%.0f° и УФ до %.0f: легче текстуры, SPF первым делом, активы — на вечер", w.TempC, w.UVMax)}
	}
	return Season{Key: "mid", Title: "обычный режим",
		Why: fmt.Sprintf("%.0f° и влажность %.0f%%: погода спокойная, план без поправок", w.TempC, w.Humidity)}
}

// Cycle is where the person is in their cycle, for those who turned it on.
type Cycle struct {
	Phase   string `json:"phase"`    // menstrual | follicular | ovulation | luteal
	PhaseRU string `json:"phase_ru"` // «лютеиновая фаза»
	Day     int    `json:"day"`      // day of the cycle, from 1
	Tip     string `json:"tip"`
}

// CyclePhase places today on the cycle from its length and the last start.
// Nothing here is a diagnosis; the tip is about what the skin usually does
// in that week, and it says «обычно».
func CyclePhase(length int, lastOn string, now time.Time) (*Cycle, bool) {
	if length < 20 || length > 40 || lastOn == "" {
		return nil, false
	}
	start, err := time.Parse(time.DateOnly, lastOn)
	if err != nil {
		return nil, false
	}
	day := int(now.Sub(start).Hours()/24)%length + 1
	if day <= 0 {
		day += length
	}
	c := &Cycle{Day: day}
	switch {
	case day <= 5:
		c.Phase, c.PhaseRU = "menstrual", "менструация"
		c.Tip = "первые дни цикла кожа обычно чувствительнее: без кислот и ретинола, мягкое очищение и увлажнение"
	case day <= length/2-2:
		c.Phase, c.PhaseRU = "follicular", "фолликулярная фаза"
		c.Tip = "середина первой половины цикла: кожа обычно спокойная — хорошее время для активов и новых средств"
	case day <= length/2+2:
		c.Phase, c.PhaseRU = "ovulation", "овуляция"
		c.Tip = "кожа обычно в лучшей форме; можно позволить себе более лёгкий уход"
	default:
		c.Phase, c.PhaseRU = "luteal", "лютеиновая фаза"
		c.Tip = "вторая половина цикла: обычно больше жирности и высыпаний — не начинать новое, очищение тщательнее, точечно"
	}
	return c, true
}
