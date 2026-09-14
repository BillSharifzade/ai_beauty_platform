package profile

import "strings"

// What the box says beats what the description says.
//
// The model reads a description, and a description is prose written to
// sell: a primer's says it smooths and mattifies, a serum's may spend three
// sentences on the cleansing line it belongs to. Read alone, «SHIK face
// primer spf15 крем-праймер» came back as a cleansing gel and «BIODERMA
// hyalu+ serum» as a foam. The name on the box and the kind the shop filed
// it under are short and rarely wrong about what a thing is, so they get the
// last word on the step and on whether it is makeup.

// Keywords in names, by tier. Hair and body phrases first, because they
// contain the face words («hair mask», «body scrub»); then the specific face
// words, which win over makeup words; makeup words win over the generic words
// («cream», «gel») a primer's name carries too.
var (
	careWords = []struct {
		word string
		step string
	}{
		// Hair.
		{"shampoo", StepHairWash}, {"шампун", StepHairWash},
		{"conditioner", StepHairCondition}, {"кондиционер", StepHairCondition},
		{"бальзам для волос", StepHairCondition}, {"бальзам-ополаскиватель", StepHairCondition},
		{"ополаскиватель для волос", StepHairCondition},
		{"hair mask", StepHairMask}, {"маска для волос", StepHairMask},
		{"hair serum", StepHairTreat}, {"hair oil", StepHairTreat}, {"leave-in", StepHairTreat},
		{"термозащит", StepHairTreat}, {"heat protect", StepHairTreat}, {"сыворотка для волос", StepHairTreat},
		{"масло для волос", StepHairTreat}, {"несмываем", StepHairTreat}, {"флюид для волос", StepHairTreat},
		{"крем для волос", StepHairTreat}, {"спрей для волос", StepHairTreat},
		{"hairspray", StepHairStyle}, {"hair spray", StepHairStyle}, {"лак для волос", StepHairStyle},
		{"воск для волос", StepHairStyle}, {"гель для волос", StepHairStyle}, {"мусс для волос", StepHairStyle},
		{"пенка для волос", StepHairStyle}, {"паста для волос", StepHairStyle}, {"styling", StepHairStyle},
		{"для укладки", StepHairStyle},
		// Body, hands, feet.
		{"shower gel", StepBodyWash}, {"гель для душа", StepBodyWash}, {"body wash", StepBodyWash},
		{"мыло для рук", StepHands}, {"hand cream", StepHands}, {"крем для рук", StepHands}, {"для рук", StepHands},
		{"foot", StepFeet}, {"для ног", StepFeet}, {"для стоп", StepFeet},
		{"body scrub", StepBodyCare}, {"скраб для тела", StepBodyCare}, {"body lotion", StepBodyCare},
		{"body cream", StepBodyCare}, {"body milk", StepBodyCare}, {"body oil", StepBodyCare},
		{"body butter", StepBodyCare}, {"body mist", StepBodyCare}, {"для тела", StepBodyCare},
		{"мыло", StepBodyWash}, {"soap", StepBodyWash},
		// Face: specific words.
		{"cleansing", StepCleanse}, {"cleanser", StepCleanse}, {"face wash", StepCleanse},
		{"foam", StepCleanse}, {"micellar", StepCleanse}, {"hydrophilic", StepCleanse},
		{"makeup remover", StepCleanse}, {"умыван", StepCleanse}, {"очища", StepCleanse},
		{"мицелляр", StepCleanse}, {"гидрофильн", StepCleanse}, {"пенка", StepCleanse},
		{"toner", StepTone}, {"tonic", StepTone}, {"тонер", StepTone}, {"тоник", StepTone},
		{"sunscreen", StepProtect}, {"sun cream", StepProtect}, {"sun block", StepProtect},
		{"sunblock", StepProtect}, {"sun stick", StepProtect}, {"sun milk", StepProtect},
		{"sun fluid", StepProtect}, {"sun gel", StepProtect}, {"солнцезащит", StepProtect},
		{"санскрин", StepProtect},
		{"peeling", StepExfoliate}, {"scrub", StepExfoliate}, {"exfoliat", StepExfoliate},
		{"пилинг", StepExfoliate}, {"скраб", StepExfoliate},
		// The form before the active: «тканевая маска с сывороткой» is a
		// mask, «патчи с ретинолом» are patches.
		{"sheet mask", StepMask}, {"mask", StepMask}, {"маска", StepMask}, {"modeling", StepMask},
		{" pack", StepMask}, {"патчи", StepEyes},
		{"patch", StepEyes}, {"eye cream", StepEyes}, {"для глаз", StepEyes}, {"вокруг глаз", StepEyes},
		{"lip balm", StepLips}, {"для губ", StepLips},
		{"serum", StepTreat}, {"ampoule", StepTreat}, {"ampule", StepTreat}, {"essence", StepTreat},
		{"сыворот", StepTreat}, {"ампул", StepTreat}, {"эссенц", StepTreat},
	}
	makeupWords = []string{
		"primer", "праймер", "foundation", "тональн", "concealer", "консилер",
		"powder", "пудра", "blush", "румяна", "highlighter", "хайлайтер", "bronzer", "бронзер",
		"sculptor", "скульптор", "contour", "контур", "lipstick", "помада", "lip gloss", "блеск для губ",
		"tint", "тинт", "mascara", "тушь", "eyeshadow", "тени", "eyeliner", "подводка",
		"карандаш", "pencil", "bb cream", "bb крем", "cc cream", "cc крем", "бб крем", "сс крем",
		"cushion", "кушон", "setting spray", "фиксатор макияжа",
	}
	// Makeup words that win over every care word: a brow soap says «styling»
	// and a lash serum says «serum», and neither is a step of anything. The
	// words above are not in this list because care names carry them —
	// «baking powder cleansing foam» is a cleanser.
	makeupFirst = []string{
		"eyebrow", "brow ", "бров", "mascara", "тушь",
		"eyeliner", "подводка", "eyeshadow", "foundation", "тональн", "concealer", "консилер",
		"cushion", "кушон", "lipstick",
	}
	// Serums and oils for lashes and brows are care — the eye step — and
	// the brow words above must not take them: a brow serum is not a brow
	// pencil.
	lashCare = []string{"сыворотка для ресниц", "сыворотка для бровей", "lash serum", "brow serum",
		"для роста ресниц", "масло для ресниц", "lash oil", "eyelash serum"}
)

// Reconcile corrects a card against the name on the box and the kind the shop
// filed it under. Returns whether anything changed.
func Reconcile(c *Card, name, productType string) bool {
	before := *c
	lname := strings.ToLower(name)
	ltype := strings.ToLower(productType)
	both := lname + " " + ltype

	// The shop's own kind, read with the same table the resolver reads a
	// buyer's position with.
	shop := Read(productType)

	// A name that says face as well («мист для лица и тела») is read by
	// its face words: the hair and body phrases are skipped for it.
	facial := facesIn(lname)
	nameStep := ""
	for _, w := range careWords {
		if facial && Family(w.step) != FamilyFace {
			continue
		}
		if strings.Contains(lname, w.word) {
			nameStep = w.step
			break
		}
	}
	makeup := false
	lash := false
	for _, w := range lashCare {
		if strings.Contains(both, w) {
			lash = true
			nameStep = StepEyes
			c.IsDecorative = false
			if c.Domain == "makeup" {
				c.Domain = "skincare"
			}
			break
		}
	}
	for _, w := range makeupFirst {
		if !lash && strings.Contains(both, w) {
			makeup = true
			break
		}
	}
	if !makeup && nameStep == "" {
		for _, w := range makeupWords {
			if strings.Contains(both, w) {
				makeup = true
				break
			}
		}
	}
	sunInName := strings.Contains(lname, "spf") || strings.Contains(lname, "sun") ||
		strings.Contains(lname, "солнцезащит") || strings.Contains(lname, "uv")

	switch {
	case makeup:
		c.IsDecorative = true
		c.Step = StepNone
		if step := MakeupStepOf(both); step != "" {
			c.Step = step
		}
		if c.Domain == "skincare" || c.Domain == "other" {
			c.Domain = "makeup"
		}
	case nameStep != "":
		// The name has the last word, and once it has spoken the shop's kind
		// is not consulted: «light cleansing oil» filed under «масло для
		// лица» is a cleanser, not the cream step. The one exception is a
		// product whose name says sun as well as its form — «sun block
		// cream», «тональный spf» — which stays the protection step. An SPF
		// the card alone claims does not count: a sheet mask whose card
		// said «SPF 50» was handed out as the sunscreen of a routine.
		if !(c.Step == StepProtect && sunInName) {
			c.Step = nameStep
		}
	case shop.IsCare() && shop.Step != c.Step && c.Step != StepProtect &&
		!(facial && Family(shop.Step) != FamilyFace):
		// The shop's kind, unless the box says face and the shop filed the
		// product with the body: «мист для лица и тела» under «мист для
		// тела» is the face mist the model read.
		c.Step = shop.Step
	}
	if c.Step == StepProtect && !sunInName && c.SPF < 15 {
		// Protection claimed by nothing: neither the name nor the card's SPF.
		if shop.IsCare() {
			c.Step = shop.Step
		} else {
			c.Step = StepMoisturise
		}
	}

	// The model's domain is the one reading that saw the description. When
	// it says hair, body, hygiene or home and nothing on the box says face,
	// the product is not a step of a face routine whatever the shop filed
	// it under: «OLLIN oxy окисляющая эмульсия» is filed as an emulsion and
	// is hair-dye developer.
	if Family(c.Step) == FamilyFace && !facesIn(both) {
		switch c.Domain {
		case "haircare", "bodycare", "hygiene", "home", "tools", "fragrance":
			c.Step = StepNone
		}
	}

	// Where it goes, by the box and the shop's kind. A body scrub whose
	// name says «scrub» is not the exfoliating step of a face routine, and
	// a hair mask is not a face mask: the part of the body the box names
	// settles the family, and a step of another family is dropped.
	if area := areaOf(lname, ltype); area != "" {
		c.Area = area
		if c.Step != StepNone && Family(c.Step) != AreaFamily(area) {
			c.Step = StepNone
		}
	} else if c.Step != StepNone && !IsMakeup(c.Step) && AreaFamily(c.Area) != Family(c.Step) {
		// The name or the shop kind put it in a family the model's area
		// disagrees with: they are about this product, the area is not.
		c.Area = stepArea(c.Step)
	}
	if c.Step != StepNone && (c.Area == "" || c.Area == "any") {
		c.Area = stepArea(c.Step)
	}

	// Makeup the model flagged without a step gets its step from the words.
	if c.IsDecorative && !IsMakeup(c.Step) {
		if step := MakeupStepOf(both); step != "" {
			c.Step = step
		} else if Family(c.Step) != "" && c.Step != StepProtect {
			c.Step = StepNone
		}
	}

	// The domain follows the family a hair or body step puts it in.
	switch Family(c.Step) {
	case FamilyHair:
		if c.Domain == "skincare" || c.Domain == "other" {
			c.Domain = "haircare"
		}
	case FamilyBody, FamilyHands, FamilyFeet:
		if c.Domain == "skincare" || c.Domain == "other" {
			c.Domain = "bodycare"
		}
	}

	return c.Step != before.Step || c.Area != before.Area ||
		c.IsDecorative != before.IsDecorative || c.Domain != before.Domain
}

// facesIn reports whether the text names the face.
func facesIn(text string) bool {
	for _, w := range []string{"для лица", "лица ", "лицо", " face", "facial", "для глаз", "для губ", "lip "} {
		if strings.Contains(text, w) {
			return true
		}
	}
	return false
}

// areaOf reads a part of the body other than the face off the name and the
// shop's kind, or "" when neither names one — or when the face is named too
// («мист для лица и тела»).
func areaOf(lname, ltype string) string {
	both := lname + " " + ltype
	if facesIn(both) {
		return ""
	}
	areas := []struct {
		word string
		area string
	}{
		{"для волос", "hair"}, {"волос", "hair"}, {" hair", "hair"}, {"shampoo", "hair"},
		{"шампун", "hair"}, {"conditioner", "hair"}, {"кондиционер", "hair"},
		{"кожи головы", "scalp"}, {"scalp", "scalp"},
		{"для тела", "body"}, {" body", "body"}, {"для душа", "body"}, {"shower", "body"},
		{"для рук", "hands"}, {" hand", "hands"}, {"для ног", "feet"}, {"для стоп", "feet"},
		{" foot", "feet"}, {" feet", "feet"},
		{"для ногтей", "nails"}, {" nail", "nails"},
		{"зубн", "oral"}, {"полости рта", "oral"}, {"tooth", "oral"},
		{"интим", "intimate"},
	}
	for _, a := range areas {
		if strings.Contains(both, a.word) {
			return a.area
		}
	}
	return ""
}
