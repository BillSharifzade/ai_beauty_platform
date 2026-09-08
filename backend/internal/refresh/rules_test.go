package refresh

import (
	"strings"
	"testing"
)

func TestPointsFor(t *testing.T) {
	cases := []struct {
		code string
		qty  int
		want int
	}{
		{"glass", 2, 10},
		{"plastic", 1, 3},
		{"pump", 3, 12},
		{"tube", 1, 2},
		{"aerosol", 5, 0},
		{"unknown", 1, 0},
		{"glass", 0, 0},
		{"glass", -1, 0},
	}
	for _, c := range cases {
		if got := PointsFor(c.code, c.qty); got != c.want {
			t.Errorf("PointsFor(%q, %d) = %d, want %d", c.code, c.qty, got, c.want)
		}
	}
}

func TestMaxRedeem(t *testing.T) {
	cases := []struct {
		name    string
		total   float64
		balance int
		want    int
	}{
		{"a fifth of the basket", 100, 50, 20},
		{"capped by the balance", 100, 7, 7},
		{"rounds down", 99, 50, 19},
		{"nothing to spend", 100, 0, 0},
		{"nothing to buy", 0, 50, 0},
		{"a basket under five somoni earns no discount", 4, 50, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := MaxRedeem(c.total, c.balance); got != c.want {
				t.Fatalf("MaxRedeem(%v, %d) = %d, want %d", c.total, c.balance, got, c.want)
			}
		})
	}
}

func TestNewCode(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 200; i++ {
		code, err := NewCode()
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(code, "HR-") || len(code) != len("HR-")+codeLength {
			t.Fatalf("bad shape: %q", code)
		}
		for _, r := range code[len("HR-"):] {
			if !strings.ContainsRune(codeAlphabet, r) {
				t.Fatalf("character outside the alphabet in %q", code)
			}
			if strings.ContainsRune("0O1I", r) {
				t.Fatalf("ambiguous character in %q", code)
			}
		}
		if seen[code] {
			t.Fatalf("duplicate code %q in 200 draws", code)
		}
		seen[code] = true
	}
}

func TestNormalizeCode(t *testing.T) {
	cases := map[string]string{
		"HR-7K3M2Q": "HR-7K3M2Q",
		"hr-7k3m2q": "HR-7K3M2Q",
		" 7K3M 2Q ": "HR-7K3M2Q",
		"HR7K3M2Q":  "HR-7K3M2Q",
		"hr-7k3m2o": "HR-7K3M2Q", // O was never issued; the nearest letter is Q
		"HR-7K3M20": "HR-7K3M2Q",
		"HR-1K3M2Q": "HR-LK3M2Q",
		"":          "",
		"   ":       "",
	}
	for in, want := range cases {
		if got := NormalizeCode(in); got != want {
			t.Errorf("NormalizeCode(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDescribeMatchesRules(t *testing.T) {
	s := Describe()
	for _, m := range Materials {
		if !strings.Contains(strings.ToLower(s), strings.ToLower(m.Label)) {
			t.Errorf("Describe() does not mention %q", m.Label)
		}
	}
	if !strings.Contains(s, "20%") {
		t.Errorf("Describe() should state the redeem share: %q", s)
	}
	if !strings.Contains(s, "аэрозоль") || !strings.Contains(s, "Не принимает") {
		t.Errorf("Describe() should say what is refused: %q", s)
	}
}

func TestCurrentRules(t *testing.T) {
	r := CurrentRules()
	if r.MaxItems != MaxItemsPerReturn || r.MaxOpen != MaxOpenReturns || len(r.Materials) != len(Materials) {
		t.Fatalf("CurrentRules() should mirror the constants: %+v", r)
	}
}
