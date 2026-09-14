package profile

import "testing"

func TestRead(t *testing.T) {
	cases := []struct {
		query      string
		step, area string
	}{
		{"пенка для умывания", StepCleanse, "face"},
		{"гель для умывания", StepCleanse, "face"},
		{"мицеллярная вода", StepCleanse, "face"},
		{"тоник", StepTone, "face"},
		{"тонер для лица", StepTone, "face"},
		{"сыворотка для лица", StepTreat, "face"},
		{"сыворотка с ниацинамидом", StepTreat, "face"},
		{"крем для лица", StepMoisturise, "face"},
		{"крем для глаз", StepEyes, "eyes"},
		{"бальзам для губ", StepLips, "lips"},
		{"солнцезащитный крем", StepProtect, "face"},
		{"spf крем", StepProtect, "face"},
		{"маска для лица", StepMask, "face"},
		{"шампунь", StepHairWash, "hair"},
		{"шампунь для жирных волос", StepHairWash, "hair"},
		{"кондиционер для волос", StepHairCondition, "hair"},
		{"маска для волос", StepHairMask, "hair"},
		{"сыворотка для волос", StepHairTreat, "hair"},
		{"лак для волос", StepHairStyle, "hair"},
		{"гель для душа", StepBodyWash, "body"},
		{"крем для тела", StepBodyCare, "body"},
		{"лосьон для тела", StepBodyCare, "body"},
		{"крем для рук", StepHands, "hands"},
		{"крем для ног", StepFeet, "feet"},
		{"парфюмерная вода", "", ""},
		{"помада", StepMakeupLips, "lips"},
		{"тональный крем", StepMakeupFace, "face"},
		{"тушь", StepMakeupEyes, "eyes"},
		{"карандаш для бровей", StepMakeupBrows, "eyes"},
		{"база под макияж", StepMakeupBase, "face"},
		{"кисть для макияжа", "", ""},
	}
	for _, c := range cases {
		got := Read(c.query)
		if got.Step != c.step || got.Area != c.area {
			t.Errorf("Read(%q) = step %q area %q; want %q %q", c.query, got.Step, got.Area, c.step, c.area)
		}
	}
}

func TestCleanDropsAllFiveSkinTypes(t *testing.T) {
	c := Card{SkinTypes: []string{"oily", "dry", "combination", "normal", "sensitive"}, Area: "face", Step: StepTreat}
	c.Clean()
	if len(c.SkinTypes) != 0 {
		t.Fatalf("all five skin types should read as any, got %v", c.SkinTypes)
	}
	c = Card{SkinTypes: []string{"oily", "combination", "Проблемная"}, Area: "body", Step: StepMoisturise}
	c.Clean()
	if len(c.SkinTypes) != 2 || c.Step != StepNone {
		t.Fatalf("got %v step %q", c.SkinTypes, c.Step)
	}
	c = Card{Area: "hair", Step: StepHairWash}
	c.Clean()
	if c.Step != StepHairWash {
		t.Fatalf("a hair step on the hair must survive, got %q", c.Step)
	}
}

func TestReconcile(t *testing.T) {
	cases := []struct {
		name, ptype string
		in          Card
		step        string
		decorative  bool
	}{
		{"SHIK face primer spf15 крем-праймер для лица", "праймер", Card{Step: StepCleanse, Area: "face", SPF: 15}, StepMakeupBase, true},
		{"ART-VISAGE eclipse sculptor пудровый скульптор", "контуринг", Card{Step: StepCleanse, Area: "face"}, StepMakeupCheeks, true},
		{"BIODERMA hydrabio hyalu+serum self-rehydrating", "сыворотка для лица", Card{Step: StepCleanse, Area: "face"}, StepTreat, false},
		{"ETUDE baking powder b.b deep cleansing foam", "пенка для лица", Card{Step: StepCleanse, Area: "face"}, StepCleanse, false},
		{"FARM STAY hyaluronic UVshield sun block cream spf50+", "spf", Card{Step: StepMoisturise, Area: "face", SPF: 50}, StepProtect, false},
		{"MIXIT niacinamide face cream матирующий крем для лица", "крем для лица", Card{Step: StepMoisturise, Area: "face"}, StepMoisturise, false},
		{"NIVEA крем для рук", "крем для рук", Card{Step: StepMoisturise, Area: "hands"}, StepHands, false},
		{"HAMIDI luxury oud musk body scrub", "скраб для тела", Card{Step: StepExfoliate, Area: "face"}, StepBodyCare, false},
		{"Kuaf hair repair mask with argan маска для волос", "маска для волос", Card{Step: StepMask, Area: "face"}, StepHairMask, false},
		{"EAT MY fresh mist мист для лица и тела 200ml", "мист для тела", Card{Step: StepTone, Area: "face"}, StepTone, false},
		{"FARM STAY mask sheet acerola тканевая маска для лица", "маска для лица", Card{Step: StepMask, Area: "face"}, StepMask, false},
		{"FABRIK тканевая маска для лица с сывороткой плодов черники", "маска для лица", Card{Step: StepMask, Area: "face"}, StepMask, false},
		{"ROUND LAB pine calming cica ampoule", "сыворотка для лица", Card{Step: StepMoisturise, Area: "face"}, StepTreat, false},
		{"SKIN1004 madagascar centella light cleansing oil 30ml", "масло для лица", Card{Step: StepMoisturise, Area: "face"}, StepCleanse, false},
		{"MELOSO total solution rice тканевая маска", "маска для лица", Card{Step: StepProtect, Area: "face", SPF: 50}, StepMask, false},
		{"DEOPROCE collagen sun gel spf50+", "spf", Card{Step: StepProtect, Area: "face", SPF: 50}, StepProtect, false},
		{"OLLIN oxy окисляющая эмульcия 90ml", "эмульсия", Card{Domain: "haircare", Step: StepTreat, Area: "face"}, StepNone, false},
		{"NUIBE serum & cream modeling pack", "маска для лица", Card{Domain: "skincare", Step: StepMask, Area: "face"}, StepMask, false},
		{"L'OREAL ELSEVE шампунь для жирных волос", "шампунь", Card{Domain: "haircare", Step: StepNone, Area: "hair"}, StepHairWash, false},
		{"Kerastase resistance conditioner", "кондиционер", Card{Domain: "skincare", Step: StepMoisturise, Area: "face"}, StepHairCondition, false},
		{"NIVEA гель для душа", "гель для душа", Card{Domain: "bodycare", Step: StepCleanse, Area: "face"}, StepBodyWash, false},
	}
	for _, c := range cases {
		card := c.in
		Reconcile(&card, c.name, c.ptype)
		if card.Step != c.step || card.IsDecorative != c.decorative {
			t.Errorf("%q: step %q decorative %v; want %q %v", c.name, card.Step, card.IsDecorative, c.step, c.decorative)
		}
	}
}

func TestGroundDropsInventedActives(t *testing.T) {
	raw := Raw{
		Name:        "IMAGIC Mix&Blend Duraline",
		ProductType: "сыворотка для лица",
		Description: "IMAGIC Mix&Blend Duraline — универсальная жидкость, которая превращает любые сухие текстуры в водостойкие и кремовые. Усиливает пигмент, продлевает стойкость макияжа.",
	}
	c := Card{Kind: "гидрофильное масло", Step: StepTreat, Confidence: 0.9,
		Actives: []Active{{INCI: "Simmondsia Chinensis (Jojoba) Seed Oil", RU: "масло жожоба"}}}
	Ground(&c, raw)
	if len(c.Actives) != 0 || c.Confidence > 0.2 {
		t.Fatalf("invented card survived: %+v", c)
	}

	raw = Raw{
		Name:        "FARM STAY green tea pure cleansing foam",
		ProductType: "пенка для лица",
		Description: "Мягкая пенка для умывания с экстрактом зелёного чая и пантенолом: очищает поры, успокаивает покраснения, не сушит кожу после умывания.",
	}
	c = Card{Kind: "пенка для умывания", Step: StepCleanse, Confidence: 0.9,
		Actives: []Active{{INCI: "Camellia Sinensis Leaf Extract", RU: "экстракт зелёного чая"}, {INCI: "Panthenol", RU: "пантенол"}, {INCI: "Retinol", RU: "ретинол"}}}
	Ground(&c, raw)
	if len(c.Actives) != 2 || c.Confidence != 0.9 {
		t.Fatalf("grounded card damaged: %+v", c)
	}
}

func TestGroundVetoesDevelopersOnly(t *testing.T) {
	raw := Raw{
		Name:        "OLLIN oxy окисляющая эмульcия 90ml",
		ProductType: "эмульсия для лица",
		Description: "Окисляющая эмульсия Ollin oxy oxidizing emulsion имеет нежную кремообразную консистенцию и используется для активации красящих пигментов перманентной крем-краски.",
	}
	c := Card{Domain: "skincare", Area: "face", Kind: "эмульсия", Step: StepTreat, Confidence: 0.9}
	Ground(&c, raw)
	if c.Step != StepNone || c.Domain != "haircare" {
		t.Fatalf("hair-dye developer kept as a step: %+v", c)
	}

	raw = Raw{Name: "SKIN&LAB vitamin c brightening serum", ProductType: "сыворотка для лица",
		Description: "Осветляющая сыворотка с витамином C выравнивает тон, осветляет пигментацию и придаёт сияние. Подходит для всех типов кожи."}
	c = Card{Domain: "skincare", Area: "face", Kind: "сыворотка", Step: StepTreat, Confidence: 0.9}
	Ground(&c, raw)
	if c.Step != StepTreat {
		t.Fatalf("brightening serum vetoed: %+v", c)
	}
	raw = Raw{Name: "SUNLIKE mineral sunscreen", ProductType: "spf",
		Description: "Минеральный солнцезащитный крем с оксидом цинка и диоксидом титана, SPF 50, для чувствительной кожи лица."}
	c = Card{Domain: "skincare", Area: "face", Kind: "солнцезащитный крем", Step: StepProtect, SPF: 50, Confidence: 0.9}
	Ground(&c, raw)
	if c.Step != StepProtect {
		t.Fatalf("mineral sunscreen vetoed: %+v", c)
	}
	raw = Raw{Name: "L'OREAL ELSEVE шампунь для окрашенных волос", ProductType: "шампунь",
		Description: "Шампунь для окрашенных волос защищает цвет и питает, подходит для ежедневного применения."}
	c = Card{Domain: "haircare", Area: "hair", Kind: "шампунь", Step: StepHairWash, Confidence: 0.9}
	Ground(&c, raw)
	if c.Step != StepHairWash {
		t.Fatalf("colour-care shampoo vetoed: %+v", c)
	}
}

func TestSuspicious(t *testing.T) {
	if !suspicious(Card{Step: StepTreat, Domain: "haircare", Confidence: 0.9}, Raw{ProductType: "эмульсия для лица"}) {
		t.Fatal("a face step in the hair domain must be checked")
	}
	if suspicious(Card{Step: StepTreat, Domain: "skincare", Confidence: 0.9}, Raw{ProductType: "сыворотка для лица"}) {
		t.Fatal("a plain serum must not be checked")
	}
	if !suspicious(Card{Step: StepHairWash, Domain: "haircare", Confidence: 0.9}, Raw{ProductType: "крем для лица"}) {
		t.Fatal("a shampoo the shop filed as a face cream must be checked")
	}
}

// A card is bound to its product by the name the model echoed; an index
// alone, off by one, handed every product its neighbour's card.
func TestMatchByName(t *testing.T) {
	batch := []Raw{
		{ExtID: "1", Name: "MA:NYO pure cleansing oil гидрофильное масло"},
		{ExtID: "2", Name: "ART-VISAGE eclipse sculptor пудровый скульптор"},
		{ExtID: "3", Name: "NIVEA creme крем универсальный, 250 мл"},
	}
	if at := matchByName(batch, "ART-VISAGE eclipse sculptor пудровый скульптор", 1); at != 1 {
		t.Fatalf("exact name: got %d", at)
	}
	if at := matchByName(batch, "ma:nyo  pure cleansing oil гидрофильное масло", 3); at != 0 {
		t.Fatalf("case and spacing are not identity: got %d", at)
	}
	if at := matchByName(batch, "NIVEA creme крем универсальный", 3); at != 2 {
		t.Fatalf("a trimmed name still binds: got %d", at)
	}
	if at := matchByName(batch, "какой-то другой товар", 2); at != -1 {
		t.Fatalf("a card about nothing in the batch must be dropped, got %d", at)
	}
	if at := matchByName(batch, "pure cleansing oil MA:NYO гидрофильное масло", 0); at != 0 {
		t.Fatalf("a reordered name still binds by its words: got %d", at)
	}
	if at := matchByName(batch, "eclipse sculptor", 1); at != 1 {
		t.Fatalf("a distinctive fragment binds to the one row that has it: got %d", at)
	}
	two := []Raw{{ExtID: "1", Name: "MIXIT niacinamide face cream крем для лица"}, {ExtID: "2", Name: "BELITA young крем для лица безупречная кожа"}}
	if at := matchByName(two, "крем для лица", 0); at != -1 {
		t.Fatalf("a fragment two rows share binds to neither: got %d", at)
	}
}

func TestBrowProductsAreMakeup(t *testing.T) {
	c := Card{Domain: "skincare", Area: "face", Step: StepTreat, Kind: "мыло"}
	Reconcile(&c, "FOCALLURE brow styling soap мыло для бровей FA-182-01", "мыло для бровей")
	if c.Step != StepMakeupBrows || !c.IsDecorative {
		t.Fatalf("brow soap is the brow step of makeup: %+v", c)
	}
	c = Card{Domain: "bodycare", Area: "body", Step: StepBodyCare, Kind: "скраб"}
	Reconcile(&c, "TREE HUT brown sugar body scrub", "скраб для тела")
	if c.Step != StepBodyCare || c.IsDecorative {
		t.Fatalf("«brown» is not «brow»: %+v", c)
	}
}

// The card as one line: the shape a query is embedded in.
func TestCardText(t *testing.T) {
	c := Card{Kind: "гель для умывания", Area: "face", Step: StepCleanse, SkinTypes: []string{"oily"},
		Concerns: []string{"pores", "blackheads"}, Actives: []Active{{INCI: "Salicylic Acid", RU: "салициловая кислота"}},
		Texture: "gel", Claims: []string{"матирует"}, Summary: "Гель для жирной кожи."}
	got := c.Text()
	want := "гель для умывания для лица; шаг: очищение; для кожи: жирная; задачи: поры, чёрные точки; активы: салициловая кислота; текстура: гель; матирует. Гель для жирной кожи."
	if got != want {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
}

func TestQueryTextMatchesCardShape(t *testing.T) {
	ask := Read("гель для умывания")
	got := QueryText(ask, "oily", []string{"pores", "redness"}, "после умывания краснею и стягивает")
	want := "гель для умывания для лица; шаг: очищение; для кожи: жирная; задачи: поры, покраснения. после умывания краснею и стягивает"
	if got != want {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
}

func TestLashesAndBrows(t *testing.T) {
	if a := Read("сыворотка для роста ресниц"); a.Step != StepEyes || a.Area != "eyes" {
		t.Fatalf("lash serum: %+v", a)
	}
	c := Card{Domain: "makeup", Area: "eyes", Step: StepNone, Kind: "сыворотка", IsDecorative: true}
	Reconcile(&c, "QUEEN LASH eye lash enhancer serum сыворотка для ресниц", "сыворотка для ресниц")
	if c.Step != StepEyes || c.IsDecorative {
		t.Fatalf("lash serum is care: %+v", c)
	}
	c = Card{Domain: "skincare", Area: "face", Step: StepTreat, Kind: "мыло"}
	Reconcile(&c, "FOCALLURE brow styling soap мыло для бровей", "мыло для бровей")
	if c.Step != StepMakeupBrows || !c.IsDecorative {
		t.Fatalf("brow soap is makeup: %+v", c)
	}
}
