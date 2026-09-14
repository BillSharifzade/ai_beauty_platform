package planner

import (
	"beauty-ai/internal/dto"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// The sum said in the first message and forgotten by the fourth.
//
// The budget field was added to the plan and the model filled it in — and the
// live turn still came back at 121 сомони against «за 100 сомон». Not because
// the model ignored the field: by the turn that assembled the list, the message
// carrying the sum was no longer in front of it. The planner sees the last six
// messages (contextMessages), a gift takes three questions to pin down, and
// three questions with three answers is seven — so the request itself, the one
// message with the money and the person in it, falls off the top of the window.
//
// That window is deliberate and worth keeping: older turns pull the model
// towards merging finished tasks into the new one. What is not acceptable is
// losing a number the buyer typed. So the number is read here, from the whole
// conversation, by code — the same bargain as everywhere else in this package.
// A sum somebody wrote in digits is not a judgement call, and asking a model to
// remember what it cannot see is asking it to guess.
//
// The model's own answer is still used when this finds nothing: «тысячи на три»
// is a budget, and no regular expression is going to read it.

// budgetWords introduce a sum without naming a currency: «бюджет 500», «не
// больше 300». They are the words that can only be about money.
var budgetWords = regexp.MustCompile(
	`(?i)(?:бюджет|в\s+пределах|не\s+больше|не\s+дороже|максимум|буҷа)[^0-9]{0,12}(\d[\d\s]{0,8})`,
)

// moneyNamed is a sum with the currency printed next to it, in either language
// and in the shortenings people actually type.
var moneyNamed = regexp.MustCompile(
	`(?i)(\d[\d\s]{0,8})\s*(?:сомони|сомонӣ|сомон|смн|tjs)`,
)

// looseAmount is «за 100», «до 300» — a preposition and a number, which is a
// budget only when the number is not counting something else. What follows it
// is captured so the unit can be read, because RE2 has no lookahead and
// «до 30 лет» is not thirty сомони.
//
// What precedes it is captured for the same reason: «UV-индекс до 7» is a
// forecast, not seven сомони, and the word that says so stands before the
// preposition rather than after the number.
var looseAmount = regexp.MustCompile(
	`(?i)(\S*)\s*(?:до|за|около|примерно)\s+(\d[\d\s]{0,8})\s*([а-яёa-z%]*)`,
)

// numberUnit is any number with a word glued to it — «30 лет», «50 мл» — for
// checking a sum the model returned against the buyer's own words.
//
// The preposition between the word and the number is stepped over so that the
// word captured is the one that says what the number is — «индекс», not «до».
var numberUnit = regexp.MustCompile(
	`(?i)(\S*)\s*(?:(?:до|за|около|примерно|от|в|на|по|с)\s+)?(\d[\d\s]{0,8})\s*([а-яёa-z%]*)`,
)

// notMoney are the units that turn a number into something other than a price.
// Volume, weight, age, count, percentage: everything a buyer says in the same
// breath as a budget and means differently.
var notMoney = map[string]bool{
	"мл": true, "л": true, "г": true, "гр": true, "мг": true, "кг": true,
	"лет": true, "год": true, "года": true, "годика": true,
	"шт": true, "штук": true, "штуки": true, "мес": true, "месяцев": true,
	"дней": true, "дня": true, "недель": true, "процентов": true, "spf": true,
	"%": true,
}

// notMoneyBefore are the words that make the number after them a reading on a
// scale rather than a price: an index, a factor, a temperature, an age. Matched
// as substrings of the preceding word, because the word arrives declined and
// hyphenated — «UV-индекс», «индексом», «SPF-фактор».
var notMoneyBefore = []string{
	"индекс", "uv", "уф", "spf", "фактор", "температур", "градус",
	"возраст", "балл", "рейтинг", "оценк",
}

// measuresElse reports whether the word before a number says the number is
// not money.
func measuresElse(before string) bool {
	before = strings.ToLower(before)
	for _, w := range notMoneyBefore {
		if strings.Contains(before, w) {
			return true
		}
	}
	return false
}

// budgetSaid is the sum the buyer named, read from their own messages.
//
// The newest message that names one wins, for the reason the recipient works
// the same way: «а давайте до 300» replaces «за 100», and a budget that only
// ever went down would be the assistant arguing with somebody about their own
// money.
func budgetSaid(messages []dto.Message) float64 {
	for _, m := range slices.Backward(messages) {
		if m.Role != dto.RoleUser {
			continue
		}
		if sum := budgetIn(m.Content); sum > 0 {
			return sum
		}
	}
	return 0
}

// budgetIn reads the sum out of one message, in the order the three patterns
// can be trusted: a word that can only mean money, then a number wearing a
// currency, then a bare number after a preposition.
//
// The last match of each pattern rather than the first: «за 100, ну максимум
// 150» is a buyer talking themselves up to 150, and the sentence ends where
// they finished deciding.
func budgetIn(text string) float64 {
	if sum := lastMatch(budgetWords.FindAllStringSubmatch(text, -1), false); sum > 0 {
		return sum
	}
	if sum := lastMatch(moneyNamed.FindAllStringSubmatch(text, -1), false); sum > 0 {
		return sum
	}
	return lastMatch(looseAmount.FindAllStringSubmatch(text, -1), true)
}

// lastMatch reads the amount out of the last match that is actually an amount.
//
// A loose match — a preposition and a number — carries the word before and the
// word after, and either can say the number is not money: «крем до 100 мл,
// подарок до 300» has both kinds in one sentence, and «UV-индекс до 7» has
// only the wrong kind. Such a match is skipped rather than ending the search.
func lastMatch(matches [][]string, loose bool) float64 {
	for _, m := range slices.Backward(matches) {
		if !loose {
			if sum := digits(m[1]); sum > 0 {
				return sum
			}
			continue
		}
		if notMoney[strings.ToLower(m[3])] || measuresElse(m[1]) {
			continue
		}
		if sum := digits(m[2]); sum > 0 {
			return sum
		}
	}
	return 0
}

// budgetDenied reports whether the sum the model took for a budget appears in
// the buyer's own words only as something that is not money. The model reads
// «UV-индекс до 7» with the same eyes as «до 300», and its answer is the one
// number in the plan that shapes every pick — so when the digits are there and
// every occurrence of them is measured in something else, the model is wrong.
func budgetDenied(messages []dto.Message, sum float64) bool {
	denied := false
	for _, msg := range messages {
		if msg.Role != dto.RoleUser {
			continue
		}
		for _, m := range numberUnit.FindAllStringSubmatch(msg.Content, -1) {
			if digits(m[2]) != sum {
				continue
			}
			if notMoney[strings.ToLower(m[3])] || measuresElse(m[1]) {
				denied = true
				continue
			}
			// The same number written once as money settles it in the
			// model's favour: it was said, and the ambiguity is theirs.
			return false
		}
	}
	return denied
}

// digits reads a number a person typed, spaces and all: «2 000» is two
// thousand, and it is written that way as often as not.
func digits(raw string) float64 {
	clean := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, raw)

	sum, err := strconv.ParseFloat(clean, 64)
	if err != nil {
		return 0
	}
	return sanitiseBudget(sum)
}

// budgetRules renders the patterns for the plan fingerprint. They shape a
// cached plan exactly as the category words do — a cached «подарок девушке за
// 100 сомони» carries the budget read by these — so editing one has to reach
// the entries already stored.
func budgetRules() string {
	return strings.Join([]string{
		budgetWords.String(),
		moneyNamed.String(),
		looseAmount.String(),
		sortedKeys(notMoney),
		strings.Join(notMoneyBefore, ","),
	}, "\x1f")
}
