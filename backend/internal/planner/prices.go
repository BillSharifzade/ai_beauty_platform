package planner

import (
	"beauty-ai/internal/dto"
	"fmt"
	"strings"
)

// The shelf the planner was choosing from with its eyes shut.
//
// From live QA. «Бюджет 1000 сомони, хочу сделать подарок девушке» came back as
// парфюмерная вода 281, крем для рук 38, маска 17 — 336 сомони against a
// thousand, and the assistant's own sentence said «бюджет 1000 сомони учёл как
// общий на весь список». It had not. It could not have: there was not one price
// anywhere in this package. The plan names kinds of product, the kinds were
// chosen by relevance alone, and the money only ever arrived afterwards, in
// service/budget.go, where it could shrink a list that came out too big and do
// nothing whatever to one that came out too small.
//
// Raising the sum made it worse rather than better, which is the tell. At 200
// сомони the same request produced 174 — a sensible 87% of the money. At 3000 it
// produced 167, five per cent, a cheaper basket from fifteen times the budget.
// Nothing was choosing between a 127-сомони bottle and a 1043-сомони one because
// nothing knew the two existed.
//
// So the bands are shown to the model with the vocabulary they belong to. Not
// per product — per kind, which is the granularity the plan is actually written
// at. The model picks «парфюмерная вода» or «бальзам для губ»; knowing the first
// runs 127–1043 and the second 13–82 is exactly what it needs to tell a
// thousand-сомони gift from a fifty-сомони one, and it is no help at all in
// naming a price, which is deliberate — see the prompt section below.
//
// Which product inside the chosen kind is still not decided here. That is
// service/budget.go's half, and it stays there: the picking pass can see the
// real rows with their real prices, and a plan that named a bottle would be the
// model choosing a product off a summary statistic.

// pricesSection renders the bands for the prompt.
//
// Only kinds that have a band are printed. A kind the shop lists but has no
// priced stock for is left out rather than shown with zeros: the vocabulary
// section above has already named it, and a zero here reads as free.
func pricesSection(bands []dto.TypePrice) string {
	if len(bands) == 0 {
		return ""
	}

	var b strings.Builder
	b.WriteString("\n\n# СКОЛЬКО ЭТО СТОИТ\n\n")
	b.WriteString(pricesIntro)
	b.WriteString("\n\n")

	for _, band := range bands {
		fmt.Fprintf(&b, "%s: %d–%d, обычно %d · на полке %d\n",
			band.Type, band.Low, band.High, band.Median, band.Count)
	}

	b.WriteString("\n")
	b.WriteString(pricesRules)
	return b.String()
}

// pricesIntro says what the three numbers are.
const pricesIntro = "Реальные цены на полке, в сомони: самое дешёвое – самое " +
	"дорогое, и что стоит обычная позиция этого вида, и сколько товаров этого " +
	"вида сейчас на полке. Это диапазон по ВИДУ товара, а не цена конкретного " +
	"флакона. Виды у магазина бывают почти одинаковые — «духи», «парфюм», " +
	"«парфюмерная вода»: из таких бери тот, где товаров на полке больше, " +
	"иначе покупатель увидит два флакона вместо ста шестидесяти."

// pricesRules is what the bands are for.
//
// Two rules, and the second matters as much as the first. The bands exist so a
// sum can be matched to a shelf — and a model handed prices will otherwise start
// quoting them, which is a defect rather than a feature here: the numbers under
// the list are printed by the service from the rows it actually resolved, and a
// band is a statistic about a category. A model that says «парфюм у нас около
// 356 сомони» has invented a price for a bottle nobody has chosen yet, and the
// buyer will read it as the price of the one on their screen.
const pricesRules = `Бюджет и эти диапазоны читаются вместе.

Названная сумма — это то, что человек отложил, а не потолок, от которого надо
убежать подальше. «Подарок за 1000» и «подарок за 100» — это разные подарки, и
разными их делает ВИД товара: на тысячу берут парфюм, на сотню — бальзам для
губ и крем для рук. Собрать из самых дешёвых видов список на треть суммы —
это не бережность, это подарок, который стыдно вручить.

Так же и в обратную сторону: если денег на названный вид не хватает даже по
нижней границе, не ставь его в список. Возьми вид, который в эти деньги
укладывается, и скажи об этом в note.

Цены в ответе НЕ называй. Числа под списком печатает система — по тем товарам,
которые действительно нашлись. Диапазон нужен тебе, чтобы выбрать вид товара
под деньги, и только для этого: сказать «обычно 356» про товар, который ещё не
выбран, — значит назвать цену, которой нет.`

// priceRules renders the section for the plan fingerprint.
//
// The wording is hashed for the reason the gift note is: a cached plan was
// shaped by the rules the model read when it was written, and «подарок девушке
// за 1000 сомони» is a single message, which is exactly the shape the cache
// stores. Editing the advice above without this would leave every entry already
// written answering out of the old advice.
func priceRules() string {
	return strings.Join([]string{pricesIntro, pricesRules}, "\x1f")
}
