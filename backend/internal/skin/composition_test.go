package skin

import "testing"

func testCatalogue() *Catalogue {
	c := &Catalogue{byINCI: map[string]activeMatcher{}}
	rows := []struct {
		inci, ru  string
		conflicts []string
		aliases   []string
	}{
		{"Retinol", "ретинол", []string{"Ascorbic Acid", "Glycolic Acid", "Salicylic Acid"}, []string{"витамин a"}},
		{"Ascorbic Acid", "витамин C", []string{"Retinol"}, []string{"аскорбиновая кислота"}},
		{"Glycolic Acid", "гликолевая кислота", []string{"Retinol"}, []string{"aha"}},
		{"Salicylic Acid", "салициловая кислота", []string{"Retinol"}, []string{"bha"}},
		{"Niacinamide", "ниацинамид", nil, []string{"витамин b3"}},
		{"Hyaluronic Acid", "гиалуроновая кислота", nil, []string{"гиалуронка"}},
	}
	for _, r := range rows {
		m := activeMatcher{inci: r.inci, ru: r.ru, conflicts: r.conflicts}
		for _, w := range append(append([]string{r.inci, r.ru}, r.aliases...), latinLabels[r.inci]...) {
			if p := wordPattern(w); p != nil {
				m.patterns = append(m.patterns, p)
			}
		}
		c.matchers = append(c.matchers, m)
		c.byINCI[m.inci] = m
	}
	return c
}

func has(comp Composition, inci string) bool {
	for _, a := range comp.Actives {
		if a.INCI == inci {
			return true
		}
	}
	return false
}

func TestReadFromName(t *testing.T) {
	c := testCatalogue()
	cases := []struct {
		name string
		want []string
		not  []string
	}{
		{"VIVIENNE SABO formule anti-age - сыворотка с липосомальным ретинол 1,5%", []string{"Retinol"}, []string{"Glycolic Acid"}},
		{"VIVIENNE SABO skin expertiq ночная сыворотка с AHA- и BHA- кислотами", []string{"Glycolic Acid", "Salicylic Acid"}, nil},
		{"LA ROCHE-POSAY pure vitamin c12 serum", []string{"Ascorbic Acid"}, nil},
		{"LA ROCHE-POSAY retinol B3 serum", []string{"Retinol"}, nil},
		{"крем с глицерином и гиалуроновой кислотой", []string{"Hyaluronic Acid"}, []string{"Glycolic Acid"}},
		{"Vichy normaderm phytosolution", nil, []string{"Retinol"}},
	}
	for _, cs := range cases {
		comp := c.Read(1, cs.name, "", "")
		for _, w := range cs.want {
			if !has(comp, w) {
				t.Errorf("%q: want %s, got %v", cs.name, w, comp.Actives)
			}
		}
		for _, n := range cs.not {
			if has(comp, n) {
				t.Errorf("%q: must not read %s, got %v", cs.name, n, comp.Actives)
			}
		}
	}
}

func TestReadFromIngredients(t *testing.T) {
	c := testCatalogue()
	comp := c.Read(1, "крем", "AQUA, GLYCERIN, RETINOL, ASCORBYL GLUCOSIDE, SODIUM HYALURONATE", "")
	if !comp.Recorded || !has(comp, "Retinol") || !has(comp, "Ascorbic Acid") || !has(comp, "Hyaluronic Acid") || has(comp, "Glycolic Acid") {
		t.Errorf("got %v recorded=%v", comp.Actives, comp.Recorded)
	}
}

func TestBetween(t *testing.T) {
	c := testCatalogue()
	a := c.Read(1, "сыворотка с ретинолом", "", "")
	b := c.Read(2, "сыворотка с витамином C", "", "")
	if got := c.Between(a, b); len(got) != 1 || got[0].A.INCI != "Retinol" || got[0].B.INCI != "Ascorbic Acid" {
		t.Errorf("got %v", got)
	}
	n := c.Read(3, "сыворотка с ниацинамидом", "", "")
	if got := c.Between(a, n); len(got) != 0 {
		t.Errorf("niacinamide should not conflict: %v", got)
	}
	if got := c.ConflictsWith(a.Actives); len(got) != 3 {
		t.Errorf("retinol conflicts: %v", got)
	}
}
