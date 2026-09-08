package skin

import (
	"strings"
	"testing"
	"time"
)

func kinds(tips []Tip) []string {
	out := make([]string, 0, len(tips))
	for _, t := range tips {
		out = append(out, t.Kind)
	}
	return out
}

func hasKind(tips []Tip, kind string) bool {
	for _, t := range tips {
		if t.Kind == kind {
			return true
		}
	}
	return false
}

func TestRhythmTipsQuietDay(t *testing.T) {
	tips, notes := RhythmTips(nil, nil, time.Date(2026, 9, 6, 10, 0, 0, 0, time.UTC))
	if len(tips) != 0 || len(notes) != 0 {
		t.Fatalf("a day with no flags should say nothing, got tips=%v notes=%v", kinds(tips), notes)
	}
}

func TestRhythmTipsSunTodayFlagsTheActive(t *testing.T) {
	tips, notes := RhythmTips([]string{"sun"}, nil, time.Date(2026, 9, 6, 20, 0, 0, 0, time.UTC))
	if !hasKind(tips, "recovery") {
		t.Fatalf("sun today should give a recovery tip, got %v", kinds(tips))
	}
	if len(notes) != 1 || notes[0].Kind != "актив" || !notes[0].Skip {
		t.Fatalf("sun today should mark the active step to skip, got %+v", notes)
	}
}

func TestRhythmTipsSunYesterdayIsStillRecovery(t *testing.T) {
	tips, notes := RhythmTips(nil, []string{"sun"}, time.Date(2026, 9, 6, 9, 0, 0, 0, time.UTC))
	if !hasKind(tips, "recovery") {
		t.Fatalf("sun yesterday should still give a recovery tip, got %v", kinds(tips))
	}
	if len(notes) != 1 || !notes[0].Skip {
		t.Fatalf("the active should wait a second day, got %+v", notes)
	}
	if !strings.Contains(tips[0].Text, "Вчера") {
		t.Fatalf("the tip should say it is about yesterday: %q", tips[0].Text)
	}
}

func TestRhythmTipsSunTodayWinsOverYesterday(t *testing.T) {
	tips, _ := RhythmTips([]string{"sun"}, []string{"sun"}, time.Date(2026, 9, 6, 9, 0, 0, 0, time.UTC))
	n := 0
	for _, tip := range tips {
		if tip.Kind == "recovery" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("two sunny days in a row should give one recovery tip, got %d", n)
	}
}

func TestRhythmTipsWorkout(t *testing.T) {
	morning := time.Date(2026, 9, 6, 9, 0, 0, 0, time.UTC)
	tips, notes := RhythmTips([]string{"workout"}, nil, morning)
	if !hasKind(tips, "workout") {
		t.Fatalf("workout should give a workout tip, got %v", kinds(tips))
	}
	if len(notes) != 1 || notes[0].Kind != "увлажнение" || notes[0].Skip {
		t.Fatalf("a morning workout should suggest a lighter moisturiser, not a skip: %+v", notes)
	}

	evening := time.Date(2026, 9, 6, 20, 0, 0, 0, time.UTC)
	_, notes = RhythmTips([]string{"workout"}, nil, evening)
	if len(notes) != 0 {
		t.Fatalf("in the evening the workout note is not needed, got %+v", notes)
	}
}

func TestRhythmTipsOneNotePerStep(t *testing.T) {
	// Sun and travel both talk about the active; the checklist gets one line.
	_, notes := RhythmTips([]string{"sun", "travel", "new_product"}, nil, time.Date(2026, 9, 6, 20, 0, 0, 0, time.UTC))
	seen := map[string]int{}
	for _, n := range notes {
		seen[n.Kind]++
	}
	if seen["актив"] != 1 {
		t.Fatalf("expected exactly one note for «актив», got %+v", notes)
	}
	if !notes[0].Skip {
		t.Fatalf("the sun note should win, it came first: %+v", notes[0])
	}
}

func TestRhythmTipsNeverAboutThePerson(t *testing.T) {
	all := []string{}
	for _, f := range DayFlags {
		all = append(all, f.Key)
	}
	tips, notes := RhythmTips(all, all, time.Date(2026, 9, 6, 9, 0, 0, 0, time.UTC))
	// The words a diagnosis is made of. The rule is «без диагнозов», and a
	// tip that names a condition breaks it however kindly it is phrased.
	for _, banned := range []string{"у вас", "ваша кожа", "акне", "дерматит", "розацеа", "экзем"} {
		for _, tip := range tips {
			if strings.Contains(strings.ToLower(tip.Text), banned) {
				t.Errorf("tip %q speaks about the person: %q", tip.Kind, banned)
			}
		}
		for _, n := range notes {
			if strings.Contains(strings.ToLower(n.Text), banned) {
				t.Errorf("note for %q speaks about the person: %q", n.Kind, banned)
			}
		}
	}
}

func TestFlagsOf(t *testing.T) {
	got := flagsOf([]byte(`{"sun": true, "workout": false, "note": "x", "unknown": true, "travel": true}`))
	if len(got) != 2 || got[0] != "sun" || got[1] != "travel" {
		t.Fatalf("flagsOf should keep only known true flags, sorted; got %v", got)
	}
	if got := flagsOf(nil); len(got) != 0 {
		t.Fatalf("nil context should give no flags, got %v", got)
	}
	if got := flagsOf([]byte(`not json`)); len(got) != 0 {
		t.Fatalf("bad context should give no flags, got %v", got)
	}
}

func TestIsDayFlag(t *testing.T) {
	if !IsDayFlag("workout") || IsDayFlag("diagnosis") {
		t.Fatal("IsDayFlag should accept the vocabulary and nothing else")
	}
}
