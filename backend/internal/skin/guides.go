package skin

import "strings"

// Guide is how one step is done: how much, how, and how long to wait before
// the next one.
//
// Curated rather than generated. These sentences are read every morning by
// someone with a jar in one hand and a phone in the other, and they have to
// be the same sentence every morning. They are statements about products and
// technique — «горошина», «вбивайте, не растирайте» — never about the person.
type Guide struct {
	// Amount in words, the way a person measures: a pea, two fingers, a drop.
	Amount string `json:"amount"`
	// How, in one or two sentences.
	How string `json:"how"`
	// WaitSeconds before the next step, so a serum has sunk in before the
	// cream goes over it. Zero for the last step.
	WaitSeconds int `json:"wait_seconds"`
	// DoseML is the same amount as a number, for the months-left arithmetic.
	DoseML float64 `json:"dose_ml"`
	// Tip is the one thing people get wrong with this kind of product.
	Tip string `json:"tip,omitempty"`
}

// guidesByStep is the skincare routine's steps, keyed by the step kind
// Suggest uses, with a product-type override where the technique differs
// (a hydrophilic oil is not used like a foam).
var guidesByStep = map[string]Guide{
	"очищение": {
		Amount:      "размером с лесной орех",
		How:         "Вспеньте во влажных ладонях, помассируйте лицо 30–60 секунд, смойте тёплой водой. Промокните полотенцем, не трите.",
		WaitSeconds: 0,
		DoseML:      1.0,
		Tip:         "Утром достаточно воды или лёгкой пенки — гель оставьте на вечер.",
	},
	"тонизирование": {
		Amount:      "5–7 капель на ладонь",
		How:         "Нанесите ладонями или ватным диском, слегка прижимая. Дайте впитаться.",
		WaitSeconds: 30,
		DoseML:      1.0,
		Tip:         "На влажную после умывания кожу тонер впитывается лучше.",
	},
	"актив": {
		Amount:      "3–4 капли",
		How:         "Точками по лбу, щекам и подбородку, затем распределите подушечками пальцев. Вбивайте, не растирайте.",
		WaitSeconds: 60,
		DoseML:      0.3,
		Tip:         "Кислоты и ретинол — вечером и не в один день; с утра после них обязателен SPF.",
	},
	"увлажнение": {
		Amount:      "горошина",
		How:         "Согрейте между пальцами, нанесите от центра лица к краям по массажным линиям. Шею не пропускайте.",
		WaitSeconds: 180,
		DoseML:      0.5,
		Tip:         "Крему нужно 2–3 минуты, прежде чем сверху ляжет SPF или макияж.",
	},
	"защита": {
		Amount:      "два пальца (полоска на указательном и среднем)",
		How:         "Последним слоем, ровно, за 15 минут до выхода. Не забудьте уши и шею.",
		WaitSeconds: 0,
		DoseML:      1.25,
		Tip:         "На улице обновляйте каждые 2 часа — поверх макияжа подойдёт спрей или пудра с SPF.",
	},
}

// guidesByType overrides a step's guide for product kinds that are applied
// differently from the step's default.
var guidesByType = map[string]Guide{
	"гидрофильное масло": {
		Amount:      "2–3 нажатия",
		How:         "На сухую кожу сухими руками: помассируйте минуту, растворяя макияж и SPF, затем смочите руки и эмульгируйте до молочка, смойте.",
		WaitSeconds: 0,
		DoseML:      1.5,
		Tip:         "Это первый этап вечернего очищения — после него идёт пенка или гель.",
	},
	"мист для лица": {
		Amount:      "2–3 распыления",
		How:         "С расстояния 20 см, с закрытыми глазами. Не вытирайте — дайте впитаться.",
		WaitSeconds: 30,
		DoseML:      0.5,
	},
	"масло для лица": {
		Amount:      "2–3 капли",
		How:         "Согрейте в ладонях и прижмите к лицу, не растирая. Последним шагом вечером или смешайте с кремом.",
		WaitSeconds: 0,
		DoseML:      0.2,
	},
	"эмульсия для лица": {
		Amount:      "полторы горошины",
		How:         "Как крем, но тоньше: распределите по лицу и дайте впитаться.",
		WaitSeconds: 120,
		DoseML:      0.6,
	},
}

// GuideFor picks the guide for a step, by the product's own kind first.
func GuideFor(stepKind, productType string) Guide {
	if g, ok := guidesByType[strings.ToLower(strings.TrimSpace(productType))]; ok {
		return g
	}
	if g, ok := guidesByStep[stepKind]; ok {
		return g
	}
	return Guide{Amount: "по инструкции на упаковке", How: "Наносите так, как указано производителем.", DoseML: 0.5}
}

// appsPerDay is how many times a day a step is used, for the months-left
// arithmetic: a cleanser twice, a serum by its own schedule, SPF once.
func appsPerDay(stepKind string, days []int, frequency string) float64 {
	perWeek := 7.0
	if len(days) > 0 && len(days) < 7 {
		perWeek = float64(len(days))
	}
	f := strings.ToLower(frequency)
	switch {
	case strings.Contains(f, "2–3 раза в неделю"), strings.Contains(f, "2-3 раза в неделю"):
		perWeek = 2.5
	case strings.Contains(f, "1–2 раза в неделю"), strings.Contains(f, "1-2 раза в неделю"):
		perWeek = 1.5
	case strings.Contains(f, "раз в неделю"):
		perWeek = 1
	}
	perDay := perWeek / 7
	if stepKind == "очищение" || strings.Contains(f, "утром и вечером") {
		perDay *= 2
	}
	return perDay
}

// DaysSupply is how many days a jar lasts at this step's dose and rhythm.
// Zero when the volume is unknown: a guess printed as a number is a lie with
// a decimal point.
func DaysSupply(volumeML, doseML, perDay float64) int {
	if volumeML <= 0 || doseML <= 0 || perDay <= 0 {
		return 0
	}
	return int(volumeML / (doseML * perDay))
}

/* ---- Makeup ------------------------------------------------------------- */

// MakeupStep is one step of a basic face, with the kinds on the shelf that
// answer it in order of preference.
type MakeupStep struct {
	Kind  string
	Types []string
	Guide Guide
}

// makeupSteps is the order a face is made up in, and why: each layer sits on
// the one before it, and powder before cream blush cakes.
var makeupSteps = []MakeupStep{
	{
		Kind:  "база",
		Types: []string{"праймер", "база под макияж"},
		Guide: Guide{
			Amount:      "горошина",
			How:         "Тонким слоем по Т-зоне и туда, где макияж обычно «плывёт». Подождите минуту.",
			WaitSeconds: 60, DoseML: 0.4,
			Tip: "После SPF, а не вместо него.",
		},
	},
	{
		Kind:  "тон",
		Types: []string{"тональный крем", "bb крем", "бб крем", "тональный флюид"},
		Guide: Guide{
			Amount:      "капля с горошину на каждую зону",
			How:         "Точки на лбу, щеках, носу и подбородке; растушуйте спонжем или кистью от центра лица к краям, вбивающими движениями.",
			WaitSeconds: 30, DoseML: 0.6,
			Tip: "Оттенок проверяйте на линии челюсти при дневном свете, не на руке.",
		},
	},
	{
		Kind:  "консилер",
		Types: []string{"консилер", "корректор"},
		Guide: Guide{
			Amount:      "три точки под каждым глазом",
			How:         "Треугольником под глазами и точечно на покраснения, вбейте безымянным пальцем.",
			WaitSeconds: 20, DoseML: 0.2,
			Tip: "Меньше — лучше: толстый слой подчёркивает морщинки.",
		},
	},
	{
		Kind:  "пудра",
		Types: []string{"пудра для лица"},
		Guide: Guide{
			Amount:      "пушистой кистью, слегка",
			How:         "Закрепите там, где блестит: Т-зона и под глазами. Излишки стряхните с кисти заранее.",
			WaitSeconds: 0, DoseML: 0.1,
		},
	},
	{
		Kind:  "брови",
		Types: []string{"карандаш для бровей", "гель для бровей", "фиксатор для бровей", "фиксаторы для бровей"},
		Guide: Guide{
			Amount:      "короткие штрихи",
			How:         "Прорисуйте пробелы короткими штрихами по росту волосков, затем причешите щёточкой вверх.",
			WaitSeconds: 0, DoseML: 0.05,
			Tip: "Начало брови — светлее, хвостик — чётче.",
		},
	},
	{
		Kind:  "тени",
		Types: []string{"тени", "тени для век", "палетка", "жидкие тени"},
		Guide: Guide{
			Amount:      "два оттенка",
			How:         "Светлый — на всё подвижное веко, тёмный — во внешний угол и в складку, растушуйте границу.",
			WaitSeconds: 0, DoseML: 0.05,
		},
	},
	{
		Kind:  "тушь",
		Types: []string{"тушь", "тушь для ресниц"},
		Guide: Guide{
			Amount:      "один-два слоя",
			How:         "Зигзагом от корней к кончикам, второй слой — пока первый не высох.",
			WaitSeconds: 0, DoseML: 0.05,
			Tip: "Тушь живёт 3–6 месяцев после открытия.",
		},
	},
	{
		Kind:  "румяна",
		Types: []string{"румяна"},
		Guide: Guide{
			Amount:      "чуть-чуть, кистью или пальцем",
			How:         "На яблочки щёк с улыбкой, растушуйте вверх к вискам.",
			WaitSeconds: 0, DoseML: 0.05,
		},
	},
	{
		Kind:  "губы",
		Types: []string{"помада", "помада для губ", "блеск для губ", "тинт для губ", "бальзам для губ"},
		Guide: Guide{
			Amount:      "один слой",
			How:         "Сначала бальзам, затем цвет от центра к уголкам. Промокните салфеткой и повторите — так держится дольше.",
			WaitSeconds: 0, DoseML: 0.05,
		},
	},
}
