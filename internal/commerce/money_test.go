package commerce

import (
	"errors"
	"math"
	"testing"
)

func brl(minor int64) Money { return Money{AmountMinor: minor, Currency: BRL} }

func TestParse(t *testing.T) {
	ok := map[string]int64{
		"0": 0, "1": 100, "1.5": 150, "1.05": 105, "1234.56": 123456, "-0.99": -99,
		"92233720368547758.07": math.MaxInt64,
	}
	for in, want := range ok {
		got, err := Parse(in, BRL)
		if err != nil || got.AmountMinor != want {
			t.Errorf("Parse(%q) = %v, %v; want %d", in, got, err, want)
		}
	}
	for _, in := range []string{"", "-", ".5", "1.", "1.234", "1,50", "1e3", "R$1", " 1", "+1", "1.-5"} {
		if _, err := Parse(in, BRL); !errors.Is(err, ErrInvalidAmount) {
			t.Errorf("Parse(%q) err = %v, want ErrInvalidAmount", in, err)
		}
	}
	if _, err := Parse("92233720368547758.08", BRL); !errors.Is(err, ErrOverflow) {
		t.Errorf("overflow not detected: %v", err)
	}
	if _, err := Parse("1", "USD"); !errors.Is(err, ErrUnsupportedCurrency) {
		t.Errorf("USD accepted: %v", err)
	}
}

// 0.1 + 0.2 is the classic float failure; minor units make it exact.
func TestAddIsExact(t *testing.T) {
	a, _ := Parse("0.10", BRL)
	b, _ := Parse("0.20", BRL)
	sum, err := a.Add(b)
	if err != nil || sum != brl(30) {
		t.Fatalf("0.10 + 0.20 = %v, %v", sum, err)
	}
}

func TestArithmeticErrors(t *testing.T) {
	if _, err := brl(1).Add(Money{AmountMinor: 1, Currency: "USD"}); !errors.Is(err, ErrCurrencyMismatch) {
		t.Errorf("Add mismatch: %v", err)
	}
	if _, err := brl(math.MaxInt64).Add(brl(1)); !errors.Is(err, ErrOverflow) {
		t.Errorf("Add overflow: %v", err)
	}
	if _, err := brl(math.MinInt64).Add(brl(-1)); !errors.Is(err, ErrOverflow) {
		t.Errorf("Add underflow: %v", err)
	}
	if _, err := brl(0).Sub(brl(math.MinInt64)); !errors.Is(err, ErrOverflow) {
		t.Errorf("Sub MinInt64: %v", err)
	}
	if _, err := brl(math.MaxInt64/2 + 1).Mul(2); !errors.Is(err, ErrOverflow) {
		t.Errorf("Mul overflow: %v", err)
	}
	if _, err := brl(math.MinInt64).Mul(-1); !errors.Is(err, ErrOverflow) {
		t.Errorf("Mul MinInt64 * -1: %v", err)
	}
	if got, err := brl(-1999).Mul(3); err != nil || got != brl(-5997) {
		t.Errorf("Mul = %v, %v", got, err)
	}
	if got, _ := brl(5).Sub(brl(8)); got != brl(-3) {
		t.Errorf("Sub = %v", got)
	}
}

func TestSplitSumsBack(t *testing.T) {
	for _, total := range []int64{0, 1, 99, 1000, 99999, -1001} {
		for n := 1; n <= 12; n++ {
			parts, err := brl(total).Split(n)
			if err != nil {
				t.Fatal(err)
			}
			var sum int64
			for _, p := range parts {
				sum += p.AmountMinor
				if d := p.AmountMinor - parts[0].AmountMinor; d < -1 || d > 1 {
					t.Fatalf("%d/%d: uneven parts %v", total, n, parts)
				}
			}
			if sum != total {
				t.Fatalf("%d/%d: parts sum to %d", total, n, sum)
			}
		}
	}
	parts, _ := brl(1000).Split(3) // R$ 10,00 in 3x
	if parts[0] != brl(334) || parts[1] != brl(333) || parts[2] != brl(333) {
		t.Errorf("Split = %v", parts)
	}
	if _, err := brl(1).Split(0); err == nil {
		t.Error("Split(0) accepted")
	}
}

func TestCmpAndString(t *testing.T) {
	if c, _ := brl(1).Cmp(brl(2)); c != -1 {
		t.Error("1 < 2")
	}
	if c, _ := brl(2).Cmp(brl(2)); c != 0 {
		t.Error("2 == 2")
	}
	if _, err := brl(1).Cmp(Money{Currency: "USD"}); err == nil {
		t.Error("Cmp across currencies")
	}
	cases := map[Money]string{
		brl(123456): "BRL 1234.56", brl(-5): "BRL -0.05", brl(0): "BRL 0.00",
		brl(math.MinInt64): "BRL -92233720368547758.08",
	}
	for m, want := range cases {
		if m.String() != want {
			t.Errorf("String() = %q, want %q", m.String(), want)
		}
	}
}

func FuzzParseRoundTrip(f *testing.F) {
	for _, s := range []string{"0", "1.5", "-12.34", "99999999.99"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		m, err := Parse(s, BRL)
		if err != nil {
			return
		}
		back, err := Parse(m.String()[len("BRL "):], BRL)
		if err != nil || back != m {
			t.Fatalf("%q -> %v -> %v (%v)", s, m, back, err)
		}
	})
}
