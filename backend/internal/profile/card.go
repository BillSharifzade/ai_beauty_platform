// Package profile is the product model the assistant reads.
//
// A shop row says what a product is called, what it costs and how many are
// on the shelf. It does not say what the product is for, and the one field
// that does — the description — is prose. This package turns that prose into
// a card with a closed vocabulary: a step in a routine, the skin or hair it
// is made for, the concerns it addresses, its actives, and two plain
// sentences a consultant would say about it. The card is what the planner's
// positions are matched against, what the chooser reads, and what gets
// embedded.
//
// Every vocabulary here is closed on purpose. A model asked to name a
// concern freely names it a dozen ways; asked to pick from a list, it picks.
// The lists are short and in English so they survive translation of the UI,
// and each has a Russian reading for the text the buyer sees.
package profile

import (
	"crypto/md5"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
)

/* ---- Vocabulary -------------------------------------------------------- */

// Steps: the face routine in the order it is applied, then hair, then body.
// A step is what a position asks for («тоник», «шампунь», «крем для рук»)
// and what a card answers with; the resolver matches the two.
const (
	StepCleanse    = "cleanse"
	StepTone       = "tone"
	StepExfoliate  = "exfoliate"
	StepTreat      = "treat"
	StepMoisturise = "moisturise"
	StepEyes       = "eyes"
	StepLips       = "lips"
	StepMask       = "mask"
	StepProtect    = "protect"

	StepHairWash      = "hair_wash"
	StepHairCondition = "hair_condition"
	StepHairMask      = "hair_mask"
	StepHairTreat     = "hair_treat"
	StepHairStyle     = "hair_style"

	StepBodyWash = "body_wash"
	StepBodyCare = "body_care"
	StepHands    = "hands"
	StepFeet     = "feet"

	// Makeup, in the order a face is made up.
	StepMakeupBase   = "makeup_base"
	StepMakeupFace   = "makeup_face"
	StepMakeupCheeks = "makeup_cheeks"
	StepMakeupBrows  = "makeup_brows"
	StepMakeupEyes   = "makeup_eyes"
	StepMakeupLips   = "makeup_lips"
	StepMakeupFix    = "makeup_fix"

	StepNone = "none"
)

var Steps = []string{
	StepCleanse, StepTone, StepExfoliate, StepTreat, StepMoisturise,
	StepEyes, StepLips, StepMask, StepProtect,
	StepHairWash, StepHairCondition, StepHairMask, StepHairTreat, StepHairStyle,
	StepBodyWash, StepBodyCare, StepHands, StepFeet,
	StepMakeupBase, StepMakeupFace, StepMakeupCheeks, StepMakeupBrows,
	StepMakeupEyes, StepMakeupLips, StepMakeupFix,
	StepNone,
}

// StepRU is how a step is named to a buyer.
var StepRU = map[string]string{
	StepCleanse:       "очищение",
	StepTone:          "тонизирование",
	StepExfoliate:     "отшелушивание",
	StepTreat:         "актив",
	StepMoisturise:    "увлажнение",
	StepEyes:          "уход за глазами",
	StepLips:          "уход за губами",
	StepMask:          "маска",
	StepProtect:       "защита от солнца",
	StepHairWash:      "мытьё волос",
	StepHairCondition: "кондиционер",
	StepHairMask:      "маска для волос",
	StepHairTreat:     "уход за волосами",
	StepHairStyle:     "укладка",
	StepBodyWash:      "мытьё тела",
	StepBodyCare:      "уход за телом",
	StepHands:         "уход за руками",
	StepFeet:          "уход за ногами",
	StepMakeupBase:    "база под макияж",
	StepMakeupFace:    "тон",
	StepMakeupCheeks:  "скулы",
	StepMakeupBrows:   "брови",
	StepMakeupEyes:    "глаза",
	StepMakeupLips:    "губы",
	StepMakeupFix:     "фиксация макияжа",
}

// Families group steps by the part of the body they belong to. A step and
// an area of different families is a card that contradicts itself.
const (
	FamilyFace  = "face"
	FamilyHair  = "hair"
	FamilyBody  = "body"
	FamilyHands  = "hands"
	FamilyFeet   = "feet"
	FamilyMakeup = "makeup"
)

// Family is the part of the body a step belongs to, "" for none.
func Family(step string) string {
	switch step {
	case StepCleanse, StepTone, StepExfoliate, StepTreat, StepMoisturise,
		StepEyes, StepLips, StepMask, StepProtect:
		return FamilyFace
	case StepHairWash, StepHairCondition, StepHairMask, StepHairTreat, StepHairStyle:
		return FamilyHair
	case StepBodyWash, StepBodyCare:
		return FamilyBody
	case StepHands:
		return FamilyHands
	case StepFeet:
		return FamilyFeet
	case StepMakeupBase, StepMakeupFace, StepMakeupCheeks, StepMakeupBrows,
		StepMakeupEyes, StepMakeupLips, StepMakeupFix:
		return FamilyMakeup
	}
	return ""
}

// IsMakeup reports whether a step is a makeup step: answered from the
// decorative half of the shelf, where every care step is answered from the
// other half.
func IsMakeup(step string) bool { return Family(step) == FamilyMakeup }

// AreaFamily is the family an area belongs to; "any" belongs to every one,
// and areas with no steps (nails, oral, home) to none.
func AreaFamily(area string) string {
	switch area {
	case "face", "eyes", "lips", "neck":
		return FamilyFace
	case "hair", "scalp":
		return FamilyHair
	case "body":
		return FamilyBody
	case "hands":
		return FamilyHands
	case "feet":
		return FamilyFeet
	case "any":
		return "any"
	}
	return ""
}

var Domains = []string{
	"skincare", "bodycare", "haircare", "makeup", "fragrance",
	"hygiene", "kids", "home", "tools", "other",
}

var Areas = []string{
	"face", "eyes", "lips", "neck", "body", "hands", "feet",
	"hair", "scalp", "nails", "oral", "intimate", "home", "any",
}

var AreaRU = map[string]string{
	"face": "лицо", "eyes": "глаза", "lips": "губы", "neck": "шея",
	"body": "тело", "hands": "руки", "feet": "ноги", "hair": "волосы",
	"scalp": "кожа головы", "nails": "ногти", "oral": "полость рта",
	"intimate": "интимная гигиена", "home": "дом", "any": "",
}

var SkinTypes = []string{"oily", "dry", "combination", "normal", "sensitive"}

var SkinTypeRU = map[string]string{
	"oily": "жирная", "dry": "сухая", "combination": "комбинированная",
	"normal": "нормальная", "sensitive": "чувствительная",
}

// Concerns a product can address: the face first, then hair, then body.
var Concerns = []string{
	"pores", "blackheads", "acne", "oiliness", "dehydration", "dryness",
	"redness", "sensitivity", "aging", "pigmentation", "dullness", "barrier",
	"dark_circles", "puffiness",
	"dandruff", "hair_loss", "damaged_hair", "frizz", "oily_scalp", "dry_hair",
	"colored_hair", "volume",
	"cellulite", "rough_skin",
}

var ConcernRU = map[string]string{
	"pores": "поры", "blackheads": "чёрные точки", "acne": "высыпания",
	"oiliness": "жирный блеск", "dehydration": "обезвоженность", "dryness": "сухость",
	"redness": "покраснения", "sensitivity": "чувствительность", "aging": "возрастные изменения",
	"pigmentation": "пигментация", "dullness": "тусклость", "barrier": "нарушенный барьер",
	"dark_circles": "тёмные круги", "puffiness": "отёчность",
	"dandruff": "перхоть", "hair_loss": "выпадение волос", "damaged_hair": "повреждённые волосы",
	"frizz": "пушистость", "oily_scalp": "жирные корни", "dry_hair": "сухие волосы",
	"colored_hair": "окрашенные волосы", "volume": "объём",
	"cellulite": "целлюлит", "rough_skin": "огрубевшая кожа",
}

var Textures = []string{
	"gel", "foam", "cream", "lotion", "milk", "oil", "balm", "water",
	"mist", "serum", "powder", "stick", "sheet", "other",
}

var TextureRU = map[string]string{
	"gel": "гель", "foam": "пенка", "cream": "крем", "lotion": "лосьон",
	"milk": "молочко", "oil": "масло", "balm": "бальзам", "water": "вода",
	"mist": "спрей", "serum": "сыворотка", "powder": "пудра", "stick": "стик",
	"sheet": "тканевая", "other": "",
}

var UsageTimes = []string{"morning", "evening", "any"}

var ForWhom = []string{"any", "women", "men", "kids", "baby"}

/* ---- The card ----------------------------------------------------------- */

// Active is one named ingredient, by its INCI name and its Russian name.
type Active struct {
	INCI string `json:"inci"`
	RU   string `json:"ru"`
}

// Card is the product as the assistant knows it.
type Card struct {
	ExtID string `json:"ext_id"`

	Domain string `json:"domain"`
	Area   string `json:"area"`
	Kind   string `json:"kind"`
	Step   string `json:"step"`

	SkinTypes []string `json:"skin_types"`
	Concerns  []string `json:"concerns"`
	Actives   []Active `json:"actives"`

	Texture      string `json:"texture"`
	SPF          int    `json:"spf"`
	UsageTime    string `json:"usage_time"`
	Strong       bool   `json:"strong"`
	IsDecorative bool   `json:"is_decorative"`
	ForWhom      string `json:"for_whom"`

	Claims  []string `json:"claims"`
	Summary string   `json:"summary"`

	Confidence float64 `json:"confidence"`
}

// Clean keeps only vocabulary values and trims the free text, so a model
// that answers outside the lists leaves a blank rather than garbage.
func (c *Card) Clean() {
	c.Domain = oneOf(c.Domain, Domains, "other")
	c.Area = oneOf(c.Area, Areas, "any")
	c.Step = oneOf(c.Step, Steps, StepNone)
	c.Texture = oneOf(c.Texture, Textures, "")
	c.UsageTime = oneOf(c.UsageTime, UsageTimes, "any")
	c.ForWhom = oneOf(c.ForWhom, ForWhom, "any")
	c.Kind = strings.ToLower(strings.TrimSpace(c.Kind))
	c.Summary = strings.TrimSpace(c.Summary)

	c.SkinTypes = subsetOf(c.SkinTypes, SkinTypes)
	// All five is the same as none, said at length.
	if len(c.SkinTypes) >= len(SkinTypes) {
		c.SkinTypes = nil
	}
	c.Concerns = subsetOf(c.Concerns, Concerns)

	actives := make([]Active, 0, len(c.Actives))
	seen := map[string]bool{}
	for _, a := range c.Actives {
		a.INCI = strings.TrimSpace(a.INCI)
		a.RU = strings.ToLower(strings.TrimSpace(a.RU))
		key := strings.ToLower(a.INCI)
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		actives = append(actives, a)
		if len(actives) == 6 {
			break
		}
	}
	c.Actives = actives

	claims := make([]string, 0, len(c.Claims))
	for _, cl := range c.Claims {
		cl = strings.TrimSpace(strings.TrimRight(cl, "."))
		if cl == "" {
			continue
		}
		claims = append(claims, cl)
		if len(claims) == 5 {
			break
		}
	}
	c.Claims = claims

	if c.SPF < 0 || c.SPF > 100 {
		c.SPF = 0
	}
	if c.Confidence < 0 {
		c.Confidence = 0
	}
	if c.Confidence > 1 {
		c.Confidence = 1
	}
	c.settleArea()
	// Makeup is a makeup step or no step: a foundation is not the cream
	// step, and a serum is not a makeup step.
	if c.IsDecorative && !IsMakeup(c.Step) && c.Step != StepNone && c.Step != StepProtect {
		c.Step = StepNone
	}
	if !c.IsDecorative && IsMakeup(c.Step) {
		c.IsDecorative = true
	}
}

// settleArea makes the step and the area agree: a step on an area of
// another family is dropped, a step on no area gets the step's own.
func (c *Card) settleArea() {
	if c.Step == StepNone {
		return
	}
	family := Family(c.Step)
	if family == FamilyMakeup {
		// Makeup goes on the face, the eyes or the lips; the family of the
		// area is the face's.
		family = FamilyFace
	}
	switch AreaFamily(c.Area) {
	case family, "any":
		if c.Area == "" || c.Area == "any" {
			c.Area = stepArea(c.Step)
		}
	default:
		c.Step = StepNone
	}
}

// Text renders the card as one line of searchable, embeddable Russian. The
// shape is fixed so that a query built the same way lands near it.
func (c Card) Text() string {
	var b strings.Builder
	if c.Kind != "" {
		b.WriteString(c.Kind)
	}
	if area := AreaRU[c.Area]; area != "" {
		b.WriteString(" для ")
		b.WriteString(genitive(area))
	}
	if step := StepRU[c.Step]; step != "" {
		b.WriteString("; шаг: ")
		b.WriteString(step)
	}
	if len(c.SkinTypes) > 0 {
		b.WriteString("; для кожи: ")
		b.WriteString(joinRU(c.SkinTypes, SkinTypeRU))
	} else if c.Area == "face" {
		b.WriteString("; для любой кожи")
	}
	if len(c.Concerns) > 0 {
		b.WriteString("; задачи: ")
		b.WriteString(joinRU(c.Concerns, ConcernRU))
	}
	if len(c.Actives) > 0 {
		names := make([]string, 0, len(c.Actives))
		for _, a := range c.Actives {
			if a.RU != "" {
				names = append(names, a.RU)
			} else {
				names = append(names, a.INCI)
			}
		}
		b.WriteString("; активы: ")
		b.WriteString(strings.Join(names, ", "))
	}
	if t := TextureRU[c.Texture]; t != "" {
		b.WriteString("; текстура: ")
		b.WriteString(t)
	}
	if c.SPF > 0 {
		fmt.Fprintf(&b, "; spf %d", c.SPF)
	}
	if c.Strong {
		b.WriteString("; сильный актив")
	}
	if c.IsDecorative {
		b.WriteString("; декоративная косметика")
	}
	if len(c.Claims) > 0 {
		b.WriteString("; ")
		b.WriteString(strings.Join(c.Claims, ", "))
	}
	if c.Summary != "" {
		b.WriteString(". ")
		b.WriteString(c.Summary)
	}
	return strings.TrimSpace(b.String())
}

// QueryText renders a position in the shape of a card's Text, so that its
// embedding lands near the cards that answer it: the same kind-and-area
// opening, the same «шаг», «для кожи», «задачи» labels, and the buyer's own
// words where a card carries its summary.
func QueryText(ask Ask, skin string, concerns []string, need string) string {
	var b strings.Builder
	if ask.Kind != "" {
		b.WriteString(ask.Kind)
	}
	if area := AreaRU[ask.Area]; area != "" {
		b.WriteString(" для ")
		b.WriteString(genitive(area))
	}
	if step := StepRU[ask.Step]; step != "" {
		b.WriteString("; шаг: ")
		b.WriteString(step)
	}
	if ru := SkinTypeRU[skin]; ru != "" {
		b.WriteString("; для кожи: ")
		b.WriteString(ru)
	}
	if len(concerns) > 0 {
		b.WriteString("; задачи: ")
		b.WriteString(joinRU(concerns, ConcernRU))
	}
	if need = strings.TrimSpace(need); need != "" {
		b.WriteString(". ")
		b.WriteString(need)
	}
	return strings.TrimSpace(b.String())
}

// SourceHash ties a card to the text it was read from.
func SourceHash(name, productType, description, ingredients string) string {
	sum := md5.Sum([]byte(name + "|" + productType + "|" + description + "|" + ingredients))
	return hex.EncodeToString(sum[:])
}

func oneOf(v string, allowed []string, fallback string) string {
	v = strings.ToLower(strings.TrimSpace(v))
	if slices.Contains(allowed, v) {
		return v
	}
	return fallback
}

func subsetOf(values, allowed []string) []string {
	out := make([]string, 0, len(values))
	for _, v := range values {
		v = strings.ToLower(strings.TrimSpace(v))
		if slices.Contains(allowed, v) && !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out
}

func joinRU(values []string, ru map[string]string) string {
	out := make([]string, 0, len(values))
	for _, v := range values {
		if name := ru[v]; name != "" {
			out = append(out, name)
		}
	}
	return strings.Join(out, ", ")
}

// genitive is the case «для» takes, for the handful of area words.
func genitive(area string) string {
	switch area {
	case "лицо":
		return "лица"
	case "глаза":
		return "глаз"
	case "губы":
		return "губ"
	case "шея":
		return "шеи"
	case "тело":
		return "тела"
	case "руки":
		return "рук"
	case "ноги":
		return "ног"
	case "волосы":
		return "волос"
	case "кожа головы":
		return "кожи головы"
	case "ногти":
		return "ногтей"
	case "полость рта":
		return "полости рта"
	case "интимная гигиена":
		return "интимной гигиены"
	case "дом":
		return "дома"
	}
	return area
}
