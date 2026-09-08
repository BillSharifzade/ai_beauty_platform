package planner

import (
	"beauty-ai/internal/dto"
	"slices"
	"strings"
	"unicode"
)

// The list named after somebody the buyer never mentioned.
//
// From live QA. «Подарок девушке за 100 сомон» — three questions answered, a
// sensible set assembled, and the list on screen headed «Подарок маме». Nothing
// in the conversation said мама. The prompt did: it carried «подарок маме» in
// five examples, and a model writing a goal for a gift reached for the phrase
// it had read five times rather than the one word the buyer had typed once.
//
// The examples are varied now, which makes it rarer. This file is why it stops
// happening: who a purchase is for is in the buyer's own message, in one word,
// and checking a goal against that word is arithmetic rather than judgement.
// Same bargain as gift.go and dropCategories — a rule that is ours to enforce
// gets enforced rather than requested, because the alternative is somebody
// reading their own list under a stranger's name and concluding, correctly,
// that they were not listened to.
//
// It renames rather than refuses: the list itself is fine — creams for an adult
// woman are creams for an adult woman — and it is the label that lies. Nothing
// is said in the note about the correction, because there is nothing for the
// buyer to check. They wrote «девушке» and the list says «девушке».

// recipient is one person a purchase can be for: how a goal names them, and
// every form of the word that names them in a message.
type recipient struct {
	// dative is the form a goal is written in — «Подарок девушке» — which is
	// what a correction has to substitute in.
	dative string

	// forms are the whole-word spellings that identify this person. Written
	// out rather than stemmed: «жен» is one letter from «женщине» and «женский», and a
	// guard that renames a list on a false match is worse than the defect it
	// closes.
	forms []string
}

var recipients = []recipient{
	{"маме", []string{"мама", "маме", "маму", "мамы", "мамой", "мамочке", "мамочку"}},
	{"папе", []string{"папа", "папе", "папу", "папы", "папой", "отец", "отцу", "отца"}},
	{"жене", []string{"жена", "жене", "жену", "жены", "женой"}},
	{"мужу", []string{"муж", "мужу", "мужа", "мужем"}},
	{"сестре", []string{"сестра", "сестре", "сестру", "сестры", "сестрой"}},
	{"брату", []string{"брат", "брату", "брата", "братом"}},
	{"бабушке", []string{"бабушка", "бабушке", "бабушку", "бабушки"}},
	{"дедушке", []string{"дедушка", "дедушке", "дедушку", "деду", "дед", "деда"}},
	{"подруге", []string{"подруга", "подруге", "подругу", "подруги"}},
	{"другу", []string{"друг", "другу", "друга", "приятелю"}},
	{"дочке", []string{"дочь", "дочка", "дочке", "дочку", "дочери", "дочерью"}},
	{"сыну", []string{"сын", "сыну", "сына", "сыном"}},
	{"девушке", []string{"девушка", "девушке", "девушку", "девушки", "девушкой"}},
	{"парню", []string{"парень", "парню", "парня", "парнем"}},
	{"коллеге", []string{"коллега", "коллеге", "коллегу", "коллеги"}},
	{"себе", []string{"себе", "себя"}},

	// Tajik. The same protection as everywhere else in this package: a buyer
	// writing in Tajik gets a goal in Tajik, and it has to name their person
	// too.
	{"модар", []string{"модар", "модарам", "модари"}},
	{"падар", []string{"падар", "падарам", "падари"}},
	{"хоҳар", []string{"хоҳар", "хоҳарам", "хохар", "хохарам"}},
	{"бародар", []string{"бародар", "бародарам"}},
	{"дӯст", []string{"дӯст", "дӯстам", "дуст", "дустам"}},
	{"духтар", []string{"духтар", "духтарам", "духтари"}},
}

// byForm indexes every spelling to the person it names, built once.
var byForm = func() map[string]string {
	out := make(map[string]string, 64)
	for _, r := range recipients {
		for _, form := range r.forms {
			out[form] = r.dative
		}
	}
	return out
}()

// recipientForms is every spelling this file knows, for the plan fingerprint.
// A cached plan was shaped by this correction exactly as it was shaped by
// dropCategories, so adding a word here has to reach the entries already
// stored.
func recipientForms() []string {
	out := make([]string, 0, len(recipients)*4)
	for _, r := range recipients {
		out = append(out, r.dative)
		out = append(out, r.forms...)
	}
	return out
}

// fixGoalRecipient renames a goal that is addressed to the wrong person.
//
// The buyer's most recent word wins. A conversation moves on — «а теперь папе»
// is a new task with a new person in it — so the newest message that names
// anybody is the one the goal is checked against, and everything older is
// context that has already been served.
//
// Everything that is not a plain contradiction is left alone. A goal with no
// person in it («Уход за сухой кожей»), a buyer who never named one, a goal
// naming exactly who they named: all unchanged. The correction fires only when
// both sides name somebody and the two are different people, which is the one
// case that cannot be anything but wrong.
func fixGoalRecipient(goal string, messages []dto.Message) (string, bool) {
	goal = strings.TrimSpace(goal)
	if goal == "" {
		return goal, false
	}

	said := saidRecipients(messages)
	if len(said) == 0 {
		return goal, false
	}

	// Which person the goal is addressed to, if any, and where the word sits.
	inGoal := make(map[string]bool)
	for _, word := range words(goal) {
		if who, ok := byForm[word]; ok {
			inGoal[who] = true
		}
	}
	if len(inGoal) == 0 {
		return goal, false
	}

	// One of them is who the buyer asked about: the goal is right, whatever
	// else it also mentions.
	for who := range inGoal {
		if said[who] {
			return goal, false
		}
	}

	return renameTo(goal, firstSaid(messages)), true
}

// The second person, collected and then dropped.
//
// From live QA. «Бюджет 1000 сомони, хочу сделать подарок девушке и маме» was
// answered with «Кому сначала подбираем — девушке или маме?», the buyer chose,
// and мама was never mentioned again: the goal came back «Подарок девушке», the
// list held three things for her, and the whole thousand was aimed at one of the
// two people it was for. The question had been asked properly and its answer
// used to throw half the errand away.
//
// Two people is not an ambiguity to resolve — it is an errand to serve. The
// budget is one sum across both, the basket is one basket, and the only thing
// missing was a way for a position to say who it is for. That is
// dto.SearchItem.For; the rest of this section is what keeps it honest.

// namedRecipients is everybody the buyer named, in the order they wrote them.
//
// Read from the newest message that names anybody, for the reason firstSaid
// gives: a conversation moves on, and «а теперь папе» is a new errand rather
// than a third person added to the last one.
//
// Order is kept because it is the buyer's own priority. «Подарок девушке и
// маме» puts the girlfriend first, and when a sum has to be split or a
// remainder handed out, going in the order somebody wrote their people in is
// the only ordering that needs no explanation.
func namedRecipients(messages []dto.Message) []string {
	for _, m := range slices.Backward(messages) {
		if m.Role != dto.RoleUser {
			continue
		}

		out := make([]string, 0, 2)
		seen := make(map[string]bool, 2)
		for _, word := range words(m.Content) {
			who, ok := byForm[word]
			if !ok || seen[who] {
				continue
			}
			seen[who] = true
			out = append(out, who)
		}
		if len(out) > 0 {
			return out
		}
	}
	return nil
}

// normaliseRecipient folds whatever the model wrote into the dative this
// package names people in.
//
// A model asked who a position is for answers «мама», «для мамы» or «маме» with
// equal willingness, and three spellings of one person is three people to
// everything downstream that groups by this field. Anything that names nobody
// this file knows becomes empty rather than being passed through: an
// unrecognised person would split a budget on a word nobody can check.
func normaliseRecipient(raw string) string {
	for _, word := range words(raw) {
		if who, ok := byForm[word]; ok {
			return who
		}
	}
	return ""
}

// fixItemRecipients keeps only the attributions the buyer's own words support.
//
// Same bargain as the rest of this package: a rule that is ours to enforce gets
// enforced rather than requested. A position marked for somebody who was never
// mentioned would put a stranger's name over part of a list and, worse, claim a
// share of the budget for them — so an unsupported name is cleared and the
// position falls back to belonging to the list as a whole.
//
// Attribution is also dropped wholesale when the buyer named only one person.
// There is nothing to group and nothing to split, and one recipient repeated on
// every line is a label that only ever states the obvious.
func fixItemRecipients(items []dto.SearchItem, messages []dto.Message) ([]dto.SearchItem, bool) {
	said := namedRecipients(messages)

	allowed := make(map[string]bool, len(said))
	for _, who := range said {
		allowed[who] = true
	}

	changed := false
	for i := range items {
		was := items[i].For
		now := normaliseRecipient(was)
		if len(said) < 2 || !allowed[now] {
			now = ""
		}
		if now != was {
			items[i].For = now
			changed = true
		}
	}
	return items, changed
}

// recipientsOf is every person the finished list is actually split between, in
// the order the positions name them.
//
// Empty when the list is for one person, which is what almost every list is.
func recipientsOf(items []dto.SearchItem) []string {
	out := make([]string, 0, 2)
	seen := make(map[string]bool, 2)
	for _, it := range items {
		if it.For == "" || seen[it.For] {
			continue
		}
		seen[it.For] = true
		out = append(out, it.For)
	}
	return out
}

// saidRecipients is everybody named in the newest message that names anybody.
//
// A set rather than one word because «подарок маме и папе» is one list for two
// people, and a goal naming either of them is naming the right person.
func saidRecipients(messages []dto.Message) map[string]bool {
	for _, m := range slices.Backward(messages) {
		if m.Role != dto.RoleUser {
			continue
		}
		found := make(map[string]bool, 2)
		for _, word := range words(m.Content) {
			if who, ok := byForm[word]; ok {
				found[who] = true
			}
		}
		if len(found) > 0 {
			return found
		}
	}
	return nil
}

// firstSaid is the person the correction writes in: the first one named in the
// newest message that names anybody. First rather than any, so two runs over
// the same conversation produce the same goal — a goal that changes between
// turns is a second list.
func firstSaid(messages []dto.Message) string {
	for _, m := range slices.Backward(messages) {
		if m.Role != dto.RoleUser {
			continue
		}
		for _, word := range words(m.Content) {
			if who, ok := byForm[word]; ok {
				return who
			}
		}
	}
	return ""
}

// nameEveryRecipient rewrites a goal so it names everybody the list serves.
//
// The label is the only place a buyer can check that both halves of their
// errand survived. A basket headed «Подарок девушке» that also holds a hand
// cream for somebody's mother is not wrong about its contents — it is wrong
// about what it is, which is the same defect fixGoalRecipient closes one person
// at a time.
//
// It substitutes only when the goal names exactly one person, and appends when
// it names none. A goal that already names two — right or wrong — is left to
// fixGoalRecipient, whose business contradictions are: rewriting it here would
// need a rule for which of the two names to keep, and there is no honest one.
func nameEveryRecipient(goal string, served []string, tajik bool) (string, bool) {
	goal = strings.TrimSpace(goal)
	if len(served) < 2 || goal == "" {
		return goal, false
	}

	inGoal := make(map[string]bool, 2)
	for _, word := range words(goal) {
		if who, ok := byForm[word]; ok {
			inGoal[who] = true
		}
	}

	named := 0
	for _, who := range served {
		if inGoal[who] {
			named++
		}
	}
	if named == len(served) {
		return goal, false
	}

	joined := joinRecipients(served, tajik)
	switch len(inGoal) {
	case 0:
		return goal + " " + joined, true
	case 1:
		return renameTo(goal, joined), true
	default:
		return goal, false
	}
}

// joinRecipients writes a list of people the way somebody says it out loud.
func joinRecipients(who []string, tajik bool) string {
	and := " и "
	if tajik {
		and = " ва "
	}

	switch len(who) {
	case 0:
		return ""
	case 1:
		return who[0]
	}
	return strings.Join(who[:len(who)-1], ", ") + and + who[len(who)-1]
}

// renameTo rewrites every person named in the goal into the one the buyer
// named, keeping the capitalisation the goal already had.
func renameTo(goal, who string) string {
	if who == "" {
		return goal
	}

	var b strings.Builder
	b.Grow(len(goal))

	runes := []rune(goal)
	for i := 0; i < len(runes); {
		if !isWordRune(runes[i]) {
			b.WriteRune(runes[i])
			i++
			continue
		}

		start := i
		for i < len(runes) && isWordRune(runes[i]) {
			i++
		}

		word := string(runes[start:i])
		if _, ok := byForm[strings.ToLower(word)]; !ok {
			b.WriteString(word)
			continue
		}
		b.WriteString(matchCase(word, who))
	}
	return b.String()
}

// matchCase writes the replacement the way the word it replaces was written.
// «Подарок Маме» is nobody's spelling, but a goal that starts with the person
// — «Маме в подарок» — is, and lower-casing its first letter mid-sentence
// would be a second defect introduced by the fix for the first.
func matchCase(was, now string) string {
	old := []rune(was)
	if len(old) == 0 || !unicode.IsUpper(old[0]) {
		return now
	}
	fresh := []rune(now)
	fresh[0] = unicode.ToUpper(fresh[0])
	return string(fresh)
}

// words splits text the way this file compares it: whole words, lower case.
func words(text string) []string {
	return strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !isWordRune(r)
	})
}

// isWordRune keeps letters, digits and the hyphen of a compound word. Anything
// else is a boundary.
func isWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-'
}
