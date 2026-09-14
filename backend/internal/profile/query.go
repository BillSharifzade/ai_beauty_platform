package profile

import (
	"strings"
)

// Ask is a buyer's position read against the card vocabulary: which step it
// names, on what area, and the kind word that is left once the area is
// taken out.
//
// Zero Step means the position is not a care step at all — a perfume, a
// lipstick, a brush — and the ordinary name search answers it.
type Ask struct {
	Step string
	Area string
	// Kind is the kind phrase without the area: «пенка для умывания» for
	// «пенка для умывания для лица». Used to prefer the exact kind inside a
	// step, never to filter.
	Kind string
	// Kinds are the card kinds this phrase is known to mean, in preference
	// order: «тоник» is also «тонер».
	Kinds []string
}

// stepKinds maps the words a buyer uses for a step onto the step and the
// kinds a card may carry for it. Longest phrases are matched first, so
// «гель для умывания» wins over «гель» and «маска для волос» over «маска».
var stepKinds = []struct {
	phrase string
	step   string
	kinds  []string
}{
	// Face: cleansing.
	{"гель для умывания", StepCleanse, []string{"гель для умывания"}},
	{"пенка для умывания", StepCleanse, []string{"пенка для умывания", "пенка"}},
	{"мусс для умывания", StepCleanse, []string{"мусс для умывания", "мусс"}},
	{"очищающий гель", StepCleanse, []string{"гель для умывания"}},
	{"очищающая пенка", StepCleanse, []string{"пенка для умывания"}},
	{"средство для умывания", StepCleanse, nil},
	{"умывалка", StepCleanse, nil},
	{"умывание", StepCleanse, nil},
	{"гидрофильное масло", StepCleanse, []string{"гидрофильное масло"}},
	{"гидрофильный бальзам", StepCleanse, []string{"гидрофильный бальзам"}},
	{"мицеллярная вода", StepCleanse, []string{"мицеллярная вода"}},
	{"мицеллярка", StepCleanse, []string{"мицеллярная вода"}},
	{"очищение", StepCleanse, nil},
	{"пенка", StepCleanse, []string{"пенка для умывания", "пенка"}},
	// Face: toning.
	{"тоник", StepTone, []string{"тоник", "тонер"}},
	{"тонер", StepTone, []string{"тонер", "тоник"}},
	{"лосьон для лица", StepTone, []string{"лосьон"}},
	{"мист для лица", StepTone, []string{"мист", "спрей"}},
	// Face: exfoliating.
	{"пилинг", StepExfoliate, []string{"пилинг"}},
	{"скраб для лица", StepExfoliate, []string{"скраб"}},
	{"кислотные пады", StepExfoliate, []string{"пады"}},
	{"пады", StepExfoliate, []string{"пады"}},
	{"энзимная пудра", StepExfoliate, []string{"энзимная пудра"}},
	// Face: treatment.
	{"сыворотка", StepTreat, []string{"сыворотка"}},
	{"эссенция", StepTreat, []string{"эссенция", "сыворотка"}},
	{"ампула", StepTreat, []string{"ампула", "сыворотка"}},
	{"эмульсия", StepTreat, []string{"эмульсия"}},
	{"концентрат", StepTreat, []string{"концентрат", "сыворотка"}},
	{"актив", StepTreat, nil},
	// Face: moisturising.
	{"гель-крем", StepMoisturise, []string{"гель-крем", "крем"}},
	{"крем для лица", StepMoisturise, []string{"крем", "гель-крем"}},
	{"дневной крем", StepMoisturise, []string{"крем"}},
	{"ночной крем", StepMoisturise, []string{"крем"}},
	{"увлажняющий крем", StepMoisturise, []string{"крем", "гель-крем"}},
	{"флюид", StepMoisturise, []string{"флюид", "крем"}},
	{"масло для лица", StepMoisturise, []string{"масло"}},
	{"увлажнение", StepMoisturise, nil},
	// Face: eyes, lips, masks, protection.
	{"крем для глаз", StepEyes, []string{"крем"}},
	{"крем вокруг глаз", StepEyes, []string{"крем"}},
	{"патчи", StepEyes, []string{"патчи"}},
	{"бальзам для губ", StepLips, []string{"бальзам"}},
	{"масло для губ", StepLips, []string{"масло"}},
	{"скраб для губ", StepLips, []string{"скраб"}},
	{"тканевая маска", StepMask, []string{"тканевая маска", "маска"}},
	{"маска для лица", StepMask, []string{"маска", "тканевая маска"}},
	{"ночная маска", StepMask, []string{"маска"}},
	{"солнцезащитный крем", StepProtect, []string{"солнцезащитный крем", "крем"}},
	{"солнцезащитный флюид", StepProtect, []string{"флюид"}},
	{"солнцезащитное средство", StepProtect, nil},
	{"санскрин", StepProtect, nil},
	{"spf", StepProtect, nil},
	{"спф", StepProtect, nil},
	{"защита от солнца", StepProtect, nil},

	// Hair.
	{"шампунь", StepHairWash, []string{"шампунь"}},
	{"сухой шампунь", StepHairWash, []string{"сухой шампунь"}},
	{"кондиционер", StepHairCondition, []string{"кондиционер", "бальзам"}},
	{"бальзам для волос", StepHairCondition, []string{"бальзам", "кондиционер"}},
	{"бальзам-ополаскиватель", StepHairCondition, []string{"бальзам", "кондиционер"}},
	{"ополаскиватель для волос", StepHairCondition, []string{"кондиционер", "бальзам"}},
	{"маска для волос", StepHairMask, []string{"маска"}},
	{"сыворотка для волос", StepHairTreat, []string{"сыворотка"}},
	{"масло для волос", StepHairTreat, []string{"масло"}},
	{"спрей для волос", StepHairTreat, []string{"спрей"}},
	{"несмываемый уход", StepHairTreat, nil},
	{"термозащита", StepHairTreat, []string{"термозащита", "спрей"}},
	{"флюид для волос", StepHairTreat, []string{"флюид"}},
	{"крем для волос", StepHairTreat, []string{"крем"}},
	{"лак для волос", StepHairStyle, []string{"лак"}},
	{"гель для волос", StepHairStyle, []string{"гель"}},
	{"воск для волос", StepHairStyle, []string{"воск"}},
	{"мусс для волос", StepHairStyle, []string{"мусс"}},
	{"пенка для волос", StepHairStyle, []string{"пенка"}},
	{"паста для волос", StepHairStyle, []string{"паста"}},

	// Body, hands, feet.
	{"гель для душа", StepBodyWash, []string{"гель для душа"}},
	{"мыло", StepBodyWash, []string{"мыло"}},
	{"пенка для душа", StepBodyWash, []string{"пенка"}},
	{"скраб для тела", StepBodyCare, []string{"скраб"}},
	{"крем для тела", StepBodyCare, []string{"крем", "лосьон"}},
	{"лосьон для тела", StepBodyCare, []string{"лосьон", "крем"}},
	{"молочко для тела", StepBodyCare, []string{"молочко", "лосьон"}},
	{"масло для тела", StepBodyCare, []string{"масло"}},
	{"бальзам для тела", StepBodyCare, []string{"бальзам"}},
	{"баттер для тела", StepBodyCare, []string{"баттер"}},
	{"мист для тела", StepBodyCare, []string{"мист", "спрей"}},
	{"спрей для тела", StepBodyCare, []string{"спрей", "мист"}},
	{"крем для рук", StepHands, []string{"крем"}},
	{"мыло для рук", StepHands, []string{"мыло"}},
	{"крем для ног", StepFeet, []string{"крем"}},
	{"крем для стоп", StepFeet, []string{"крем"}},
	{"скраб для ног", StepFeet, []string{"скраб"}},
	{"помада для волос", StepHairStyle, []string{"помада"}},

	// Makeup.
	{"праймер", StepMakeupBase, []string{"праймер", "база"}},
	{"база под макияж", StepMakeupBase, []string{"база", "праймер"}},
	{"основа под макияж", StepMakeupBase, []string{"база", "праймер"}},
	{"тональный крем", StepMakeupFace, []string{"тональный крем"}},
	{"тональная основа", StepMakeupFace, []string{"тональный крем"}},
	{"тональный", StepMakeupFace, []string{"тональный крем"}},
	{"консилер", StepMakeupFace, []string{"консилер"}},
	{"корректор", StepMakeupFace, []string{"консилер", "корректор"}},
	{"пудра", StepMakeupFace, []string{"пудра"}},
	{"bb крем", StepMakeupFace, []string{"bb-крем"}},
	{"bb-крем", StepMakeupFace, []string{"bb-крем"}},
	{"cc крем", StepMakeupFace, []string{"cc-крем"}},
	{"кушон", StepMakeupFace, []string{"кушон"}},
	{"румяна", StepMakeupCheeks, []string{"румяна"}},
	{"бронзер", StepMakeupCheeks, []string{"бронзер"}},
	{"хайлайтер", StepMakeupCheeks, []string{"хайлайтер"}},
	{"скульптор", StepMakeupCheeks, []string{"скульптор"}},
	{"контуринг", StepMakeupCheeks, []string{"скульптор"}},
	{"карандаш для бровей", StepMakeupBrows, []string{"карандаш"}},
	{"гель для бровей", StepMakeupBrows, []string{"гель"}},
	{"тени для бровей", StepMakeupBrows, []string{"тени"}},
	{"помада для бровей", StepMakeupBrows, []string{"помада"}},
	{"тушь для бровей", StepMakeupBrows, []string{"тушь"}},
	{"для бровей", StepMakeupBrows, nil},
	{"тени для век", StepMakeupEyes, []string{"тени"}},
	{"тени", StepMakeupEyes, []string{"тени"}},
	{"палетка теней", StepMakeupEyes, []string{"тени", "палетка"}},
	{"подводка", StepMakeupEyes, []string{"подводка"}},
	{"лайнер", StepMakeupEyes, []string{"подводка"}},
	{"карандаш для глаз", StepMakeupEyes, []string{"карандаш"}},
	{"тушь для ресниц", StepMakeupEyes, []string{"тушь"}},
	{"тушь", StepMakeupEyes, []string{"тушь"}},
	{"помада", StepMakeupLips, []string{"помада"}},
	{"жидкая помада", StepMakeupLips, []string{"помада"}},
	{"блеск для губ", StepMakeupLips, []string{"блеск"}},
	{"блеск", StepMakeupLips, []string{"блеск"}},
	{"тинт", StepMakeupLips, []string{"тинт"}},
	{"тинт для губ", StepMakeupLips, []string{"тинт"}},
	{"карандаш для губ", StepMakeupLips, []string{"карандаш"}},
	{"контур для губ", StepMakeupLips, []string{"карандаш"}},
	{"фиксатор макияжа", StepMakeupFix, []string{"фиксатор"}},
	{"спрей для фиксации макияжа", StepMakeupFix, []string{"фиксатор"}},
	{"фиксирующий спрей", StepMakeupFix, []string{"фиксатор"}},
}

var areaWords = []struct {
	phrase string
	area   string
}{
	{"для лица", "face"}, {"для кожи лица", "face"}, {"лица", "face"},
	{"вокруг глаз", "eyes"}, {"для глаз", "eyes"}, {"для век", "eyes"},
	{"для ресниц", "eyes"}, {"для бровей", "eyes"}, {"для роста ресниц", "eyes"},
	{"для губ", "lips"},
	{"для шеи", "neck"},
	{"для тела", "body"}, {"для рук", "hands"}, {"для ног", "feet"}, {"для стоп", "feet"},
	{"для волос", "hair"}, {"для кожи головы", "scalp"},
	{"для ногтей", "nails"},
}

// Read maps a position onto the card vocabulary. It is deliberately a
// table, not a model call: it runs on every position of every list.
func Read(query string) Ask {
	q := " " + strings.ToLower(strings.Join(strings.Fields(query), " ")) + " "
	q = strings.ReplaceAll(q, "ё", "е")

	var ask Ask
	for _, a := range areaWords {
		if strings.Contains(q, " "+strings.ReplaceAll(a.phrase, "ё", "е")+" ") {
			ask.Area = a.area
			break
		}
	}

	best := -1
	for i, sk := range stepKinds {
		phrase := " " + strings.ReplaceAll(sk.phrase, "ё", "е") + " "
		if !strings.Contains(q, phrase) {
			continue
		}
		if best < 0 || len(sk.phrase) > len(stepKinds[best].phrase) {
			best = i
		}
	}
	if best < 0 {
		return ask
	}
	hit := stepKinds[best]
	ask.Step = hit.step
	ask.Kinds = hit.kinds

	// Words like «крем» name several steps depending on the area. The face
	// table is read against the area the buyer named: eyes and lips are
	// their own steps, and a step of another family («сыворотка» for the
	// hair, when no hair phrase matched) is not a step at all.
	family := Family(ask.Step)
	if family == FamilyMakeup {
		family = FamilyFace
	}
	switch {
	case ask.Area == "":
		ask.Area = stepArea(ask.Step)
	case IsMakeup(ask.Step):
		// «карандаш для губ», «тени для век»: the area is in the phrase.
	case ask.Area == "eyes" && (hit.step == StepMoisturise || hit.step == StepTreat):
		// A cream or a serum for the eyes, lashes or brows is the eye step.
		ask.Step = StepEyes
	case ask.Area == "lips" && (hit.step == StepMoisturise || hit.step == StepExfoliate):
		ask.Step = StepLips
	case AreaFamily(ask.Area) != family:
		return Ask{Area: ask.Area}
	}

	// The kind phrase: the step phrase itself, or the first kind it maps to.
	ask.Kind = hit.phrase
	if len(hit.kinds) > 0 {
		ask.Kind = hit.kinds[0]
	}
	return ask
}

// stepArea is the area a step is on when nothing narrower was said.
func stepArea(step string) string {
	switch step {
	case StepEyes:
		return "eyes"
	case StepLips:
		return "lips"
	case StepNone:
		return ""
	}
	switch step {
	case StepMakeupBrows, StepMakeupEyes:
		return "eyes"
	case StepMakeupLips:
		return "lips"
	}
	switch Family(step) {
	case FamilyHair:
		return "hair"
	case FamilyBody:
		return "body"
	case FamilyHands:
		return "hands"
	case FamilyFeet:
		return "feet"
	}
	return "face"
}

// MakeupStepOf reads a makeup step off a name or a shop kind, longest phrase
// first, or "" when neither names one. Used by the rules to give the
// decorative half of the shelf its steps without a model call.
func MakeupStepOf(text string) string {
	t := " " + strings.ReplaceAll(strings.ToLower(strings.Join(strings.Fields(text), " ")), "ё", "е") + " "
	best, step := 0, ""
	for _, sk := range stepKinds {
		if !IsMakeup(sk.step) {
			continue
		}
		if strings.Contains(t, " "+sk.phrase+" ") && len(sk.phrase) > best {
			best, step = len(sk.phrase), sk.step
		}
	}
	if step == "" {
		for _, w := range makeupEnglish {
			if strings.Contains(t, w.word) {
				return w.step
			}
		}
	}
	return step
}

// makeupEnglish reads the Latin names this catalogue is full of.
var makeupEnglish = []struct {
	word string
	step string
}{
	{"primer", StepMakeupBase}, {"setting spray", StepMakeupFix}, {"fixing spray", StepMakeupFix},
	{"foundation", StepMakeupFace}, {"concealer", StepMakeupFace}, {"corrector", StepMakeupFace},
	{"powder", StepMakeupFace}, {"bb cream", StepMakeupFace}, {"cc cream", StepMakeupFace}, {"cushion", StepMakeupFace},
	{"blush", StepMakeupCheeks}, {"bronzer", StepMakeupCheeks}, {"highlighter", StepMakeupCheeks},
	{"sculptor", StepMakeupCheeks}, {"contour", StepMakeupCheeks},
	{"brow", StepMakeupBrows},
	{"eyeshadow", StepMakeupEyes}, {"eye shadow", StepMakeupEyes}, {"eyeliner", StepMakeupEyes}, {"liner", StepMakeupEyes},
	{"mascara", StepMakeupEyes}, {"eye pencil", StepMakeupEyes}, {"kajal", StepMakeupEyes},
	{"lipstick", StepMakeupLips}, {"lip gloss", StepMakeupLips}, {"lip tint", StepMakeupLips}, {"tint", StepMakeupLips},
	{"lip liner", StepMakeupLips}, {"lip pencil", StepMakeupLips}, {"lip oil", StepMakeupLips},
}

// IsCare reports whether the position is a care step the cards answer.
func (a Ask) IsCare() bool { return a.Step != "" && a.Step != StepNone }
