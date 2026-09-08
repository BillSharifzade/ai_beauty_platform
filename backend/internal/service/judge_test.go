package service

import (
	"beauty-ai/internal/dto"
	"testing"

	"go.uber.org/zap"
)

// The judge is the one part of the pipeline a fast eval cannot exercise
// end-to-end: it calls a model, so it is slow, priced and not the same twice.
//
// What can be checked without a model is everything that decides what a verdict
// is allowed to do. That is deliberate — the judge was built so its power is
// bounded by code rather than by a prompt, and the bounds are what these cover:
// it may narrow an answer and never widen one, silence leaves an answer alone,
// and a position whose every match was rejected must stop claiming it found
// something. Whether the model's judgement is good is a Tier 2 question; whether
// a bad judgement can do damage is this one.

func product(id, name string) dto.Product {
	return dto.Product{Source: "yovar", ID: id, Name: name}
}

func TestJudgeRemovesWrongMatches(t *testing.T) {
	groups := []dto.SearchGroup{{
		Query:   "горчичный порошок",
		Status:  dto.StatusFound,
		Matches: []dto.Product{product("a", "Порошок стиральный Файз шт")},
	}}

	out := applyVerdicts(groups, map[string]string{"a": verdictWrong}, zap.NewNop())

	if len(out[0].Matches) != 0 {
		t.Errorf("a match ruled wrong survived: %v", out[0].Matches)
	}
	if out[0].Status != dto.StatusNotFound {
		t.Errorf("status = %q, want not_found: a position whose every match was "+
			"rejected has not found what was asked for", out[0].Status)
	}
}

func TestJudgeDemotesToSubstitute(t *testing.T) {
	groups := []dto.SearchGroup{{
		Query:  "специи для плова",
		Status: dto.StatusFound,
		Matches: []dto.Product{
			product("a", "Куркума молотая Нур 50 г"),
			product("b", "Зира Ёвар 50 г"),
		},
	}}

	out := applyVerdicts(groups, map[string]string{
		"a": verdictSubstitute,
		"b": verdictExact,
	}, zap.NewNop())

	if len(out[0].Matches) != 1 || out[0].Matches[0].ID != "b" {
		t.Errorf("matches = %v, want only the exact one", out[0].Matches)
	}
	if len(out[0].Substitutes) != 1 || out[0].Substitutes[0].ID != "a" {
		t.Errorf("substitutes = %v, want the demoted one", out[0].Substitutes)
	}
	if out[0].Status != dto.StatusFound {
		t.Errorf("status = %q, want found: one match survived", out[0].Status)
	}
}

// TestJudgeNeverPromotes is the guarantee that makes the judge safe to run in
// front of a buyer. Precision bought by the deterministic gate cannot be spent
// here: a substitute may not become a match, whatever the model says.
func TestJudgeNeverPromotes(t *testing.T) {
	groups := []dto.SearchGroup{{
		Query:       "кунжутное масло",
		Status:      dto.StatusNotFound,
		Matches:     []dto.Product{},
		Substitutes: []dto.Product{product("a", "Масло подсолнечное Злато Сомон 1 л")},
	}}

	out := applyVerdicts(groups, map[string]string{"a": verdictExact}, zap.NewNop())

	if len(out[0].Matches) != 0 {
		t.Errorf("the judge promoted a substitute into matches: %v", out[0].Matches)
	}
	if out[0].Status != dto.StatusNotFound {
		t.Errorf("status = %q, want not_found", out[0].Status)
	}
	if len(out[0].Substitutes) != 1 {
		t.Errorf("substitutes = %v, want the substitute kept", out[0].Substitutes)
	}
}

// TestJudgeSilenceIsNotAVerdict covers a truncated or partial reply. A product
// nobody ruled on keeps its place; treating silence as rejection would let one
// short answer empty a basket.
func TestJudgeSilenceIsNotAVerdict(t *testing.T) {
	groups := []dto.SearchGroup{{
		Query:  "рис",
		Status: dto.StatusFound,
		Matches: []dto.Product{
			product("a", "Рис Алянга круглозёрный Файз 1.5 кг"),
			product("b", "Рис басмати Нур 1 кг"),
		},
	}}

	out := applyVerdicts(groups, map[string]string{"a": verdictExact}, zap.NewNop())

	if len(out[0].Matches) != 2 {
		t.Errorf("matches = %d, want 2: a product with no verdict keeps its place",
			len(out[0].Matches))
	}
	if out[0].Status != dto.StatusFound {
		t.Errorf("status = %q, want found", out[0].Status)
	}
}

// TestJudgeCleansSubstitutes closes the gap that was left open when substitutes
// were first introduced: they were whatever a synonym happened to find, and for
// a bad synonym that was laundry detergent offered as "something close".
func TestJudgeCleansSubstitutes(t *testing.T) {
	groups := []dto.SearchGroup{{
		Query:  "горчичный порошок",
		Status: dto.StatusNotFound,
		Substitutes: []dto.Product{
			product("a", "Порошок стиральный Файз шт"),
			product("b", "Куркума молотая Нур 50 г"),
		},
	}}

	out := applyVerdicts(groups, map[string]string{
		"a": verdictWrong,
		"b": verdictSubstitute,
	}, zap.NewNop())

	if len(out[0].Substitutes) != 1 || out[0].Substitutes[0].ID != "b" {
		t.Errorf("substitutes = %v, want only the sensible one", out[0].Substitutes)
	}
}

// TestJudgeRequestIsAClosedList checks the structural anti-hallucination
// property: the ids the judge may name are exactly the ids it was shown.
func TestJudgeRequestIsAClosedList(t *testing.T) {
	groups := []dto.SearchGroup{
		{
			Query:       "рис",
			Matches:     []dto.Product{product("a", "Рис Алянга")},
			Substitutes: []dto.Product{product("b", "Рис басмати")},
		},
		{
			Query:   "лук",
			Matches: []dto.Product{product("c", "Лук репчатый")},
		},
		{
			Query: "горчица",
		},
	}

	ids, prompt := judgeRequest("Плов на 6", groups)

	if len(ids) != 3 {
		t.Fatalf("ids = %v, want exactly the three products shown", ids)
	}
	for _, want := range []string{"a", "b", "c"} {
		found := false
		for _, id := range ids {
			if id == want {
				found = true
			}
		}
		if !found {
			t.Errorf("id %q was shown to the judge but is not in its allowed list", want)
		}
	}
	if prompt == "" {
		t.Error("the judge was given an empty prompt")
	}
}

// TestJudgeCannotInventAShortage is the guard against the judge's own failure
// mode, found by running the finished pipeline rather than by reasoning.
//
// Asked to rule on "морковь" against "Морковь мытая Файз 2 кг", the model called
// it a substitute — the pack size read to it as a difference — and the shopping
// list came back saying the shop had no carrots while offering carrots
// underneath. Nothing was wrong with the retrieval; the judge invented a
// shortage. Demoting every match without rejecting any is the shape of an
// over-strict verdict, not a finding, so the position keeps what it had.
func TestJudgeCannotInventAShortage(t *testing.T) {
	groups := []dto.SearchGroup{{
		Query:  "морковь",
		Status: dto.StatusFound,
		Matches: []dto.Product{
			product("a", "Морковь мытая Файз 2 кг"),
			product("b", "Морковь мытая Нур 900 г"),
		},
	}}

	out := applyVerdicts(groups, map[string]string{
		"a": verdictSubstitute,
		"b": verdictSubstitute,
	}, zap.NewNop())

	if out[0].Status != dto.StatusFound {
		t.Errorf("status = %q, want found: nothing was ruled wrong, so the "+
			"position still found what it found", out[0].Status)
	}
	if len(out[0].Matches) != 2 {
		t.Errorf("matches = %d, want 2 restored", len(out[0].Matches))
	}
	if len(out[0].Substitutes) != 0 {
		t.Errorf("substitutes = %v, want none: the demoted products went back",
			out[0].Substitutes)
	}
}

// TestJudgeStillEmptiesOnRealRejection keeps the counterpart honest: when the
// judge actually finds something wrong, the position must still be able to end
// up empty. Otherwise the guard above would have disarmed the judge entirely.
func TestJudgeStillEmptiesOnRealRejection(t *testing.T) {
	groups := []dto.SearchGroup{{
		Query:  "горчичный порошок",
		Status: dto.StatusFound,
		Matches: []dto.Product{
			product("a", "Порошок стиральный Файз шт"),
			product("b", "Порошок стиральный Нур шт"),
		},
	}}

	out := applyVerdicts(groups, map[string]string{
		"a": verdictWrong,
		"b": verdictSubstitute,
	}, zap.NewNop())

	if out[0].Status != dto.StatusNotFound {
		t.Errorf("status = %q, want not_found: one match was genuinely wrong",
			out[0].Status)
	}
	if len(out[0].Matches) != 0 {
		t.Errorf("matches = %v, want none", out[0].Matches)
	}
}
