package procure

import "testing"

// The supplier choice decides where real money goes, and its whole claim is
// that the cheapest sticker price is not always the cheapest supplier. These
// tests pin the cases where that claim is either true or dangerous.

func fixture() (map[int64]*Supplier, SelectionParams) {
	return map[int64]*Supplier{
		1: {ID: 1, Name: "Быстрый", LeadTimeDays: 5, LeadStddevDays: 1.5,
			Reliability: 0.96, IsActive: true},
		2: {ID: 2, Name: "Медленный", LeadTimeDays: 30, LeadStddevDays: 9,
			Reliability: 0.80, IsActive: true},
	}, DefaultSelectionParams()
}

func TestCheapestWinsWhenTermsAreSimilar(t *testing.T) {
	suppliers, sel := fixture()
	suppliers[2].LeadTimeDays = 6
	suppliers[2].LeadStddevDays = 1.6
	suppliers[2].Reliability = 0.95

	choice, err := ChooseSupplier(100, 200, []Offer{
		{SupplierID: 1, PurchasePrice: 120, MOQ: 1, PackSize: 1, Available: true},
		{SupplierID: 2, PurchasePrice: 100, MOQ: 1, PackSize: 1, Available: true},
	}, suppliers, sel)
	if err != nil {
		t.Fatal(err)
	}

	if choice.Supplier.ID != 2 {
		t.Fatalf("на равных условиях должен побеждать дешёвый, выбран %s", choice.Supplier.Name)
	}
}

// The case the whole function exists for: a supplier 25% cheaper on paper who
// takes six times as long and fails one order in five. If this test ever
// starts choosing on sticker price, the reasoning has been lost.
func TestSlowAndUnreliableLosesDespiteLowerPrice(t *testing.T) {
	suppliers, sel := fixture()

	choice, err := ChooseSupplier(100, 400, []Offer{
		{SupplierID: 1, PurchasePrice: 200, MOQ: 1, PackSize: 1, Available: true},
		{SupplierID: 2, PurchasePrice: 150, MOQ: 1, PackSize: 1, Available: true},
	}, suppliers, sel)
	if err != nil {
		t.Fatal(err)
	}

	if choice.Supplier.ID != 1 {
		t.Fatalf("медленный и ненадёжный не должен выигрывать: выбран %s по %.2f/шт",
			choice.Supplier.Name, choice.EffectiveUnitCost)
	}

	// The explanation must say that the sticker price lost, or a buyer reading
	// the order will think the agent overpaid by mistake.
	if len(choice.Reason) == 0 || choice.Considered == nil {
		t.Fatal("выбор должен нести объяснение и список рассмотренных")
	}
	if len(choice.Considered) != 2 {
		t.Fatalf("оба поставщика должны остаться в записи, их %d", len(choice.Considered))
	}
}

func TestPackRoundingIsCharged(t *testing.T) {
	suppliers, sel := fixture()

	// Seven needed, sold in cases of twelve. The five surplus units are not
	// free: they occupy capital and shelf life, and for cosmetics they may
	// expire unsold.
	choice, err := ChooseSupplier(7, 100, []Offer{
		{SupplierID: 1, PurchasePrice: 50, MOQ: 12, PackSize: 12, Available: true},
	}, suppliers, sel)
	if err != nil {
		t.Fatal(err)
	}

	if choice.Qty != 12 {
		t.Fatalf("ожидали округление до упаковки 12, получили %d", choice.Qty)
	}
	if choice.EffectiveUnitCost <= 50 {
		t.Fatalf("итоговая стоимость должна учитывать излишек: %.2f при прайсе 50",
			choice.EffectiveUnitCost)
	}
}

func TestPausedAndUnavailableAreRecordedNotSilent(t *testing.T) {
	suppliers, sel := fixture()
	suppliers[1].IsActive = false

	choice, err := ChooseSupplier(10, 100, []Offer{
		{SupplierID: 1, PurchasePrice: 40, MOQ: 1, PackSize: 1, Available: true},
		{SupplierID: 2, PurchasePrice: 60, MOQ: 1, PackSize: 1, Available: true},
	}, suppliers, sel)
	if err != nil {
		t.Fatal(err)
	}

	if choice.Supplier.ID != 2 {
		t.Fatal("поставщик на паузе не должен выбираться")
	}

	var rejected int
	for _, c := range choice.Considered {
		if c.Rejected != "" {
			rejected++
		}
	}
	if rejected != 1 {
		t.Fatalf("отказ должен быть записан с причиной, записей: %d", rejected)
	}
}

func TestNoOfferIsAnError(t *testing.T) {
	suppliers, sel := fixture()

	// A product nobody sells is not a product to order at a guessed price. The
	// honest outcome is a refusal the envelope can report as "нет поставщика".
	if _, err := ChooseSupplier(10, 100, nil, suppliers, sel); err == nil {
		t.Fatal("без предложений выбор должен возвращать ошибку, а не догадку")
	}
}

func TestRoundToPack(t *testing.T) {
	cases := []struct{ need, moq, pack, want int }{
		{7, 1, 1, 7},
		{7, 12, 12, 12},
		{13, 1, 6, 18},
		{24, 24, 12, 24},
		{1, 1, 0, 1}, // a zero pack size must not divide by zero
	}
	for _, c := range cases {
		if got := roundToPack(c.need, c.moq, c.pack); got != c.want {
			t.Errorf("roundToPack(%d,%d,%d) = %d, ожидали %d",
				c.need, c.moq, c.pack, got, c.want)
		}
	}
}
