package sow

import (
	"strings"
	"testing"
)

func TestParseAmountGroupings(t *testing.T) {
	good := map[string]int64{
		"1500":         150000,
		"1500.5":       150050,
		"1500.05":      150005,
		"0.40":         40,
		"1,00,000":     10000000,  // Indian
		"12,34,567.89": 123456789, // Indian
		"100,000":      10000000,  // international
		"1,234,567":    123456700, // international
		"1,000":        100000,    // both
		" 2,500.00 ":   250000,
	}
	for in, want := range good {
		got, err := ParseAmount(in, "rate")
		if err != nil || got != want {
			t.Errorf("ParseAmount(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
}

// Trap 25: a comma that is not a thousands separator must be refused, and
// the message must repeat what was typed.
func TestParseAmountRefusesBadCommas(t *testing.T) {
	for _, in := range []string{"1,5", "1,00,00", "80,50", "1.234,56", "1,2345", "123,45,678", ",100", "1,000,00", "12,3456"} {
		_, err := ParseAmount(in, "rate")
		if err == nil {
			t.Errorf("ParseAmount(%q) accepted a malformed comma", in)
			continue
		}
		if !strings.Contains(err.Error(), in) {
			t.Errorf("ParseAmount(%q): message %q does not say what was typed", in, err)
		}
	}
}

func TestParseAmountRefusesOtherJunk(t *testing.T) {
	for _, in := range []string{"", "-5", "₹500", "5.", "5.123", "1e3", "abc", "1 000", "9999999999999999"} {
		if _, err := ParseAmount(in, "rate"); err == nil {
			t.Errorf("ParseAmount(%q) accepted", in)
		}
	}
}

func TestParseQuantity(t *testing.T) {
	if q, err := ParseQuantity("1.5", "qty"); err != nil || q != 150 {
		t.Fatalf("1.5 -> %d, %v", q, err)
	}
	for _, in := range []string{"0", "0.00", "1000001", "1.234"} {
		if _, err := ParseQuantity(in, "qty"); err == nil {
			t.Errorf("ParseQuantity(%q) accepted", in)
		}
	}
}

// Half up, stated and tested: 1.5 h × ₹1,234.55 = 1,851.825 -> 1,851.83.
func TestLineAmountRoundsHalfUp(t *testing.T) {
	cases := []struct{ qty, rate, want int64 }{
		{150, 123455, 185183}, // 1851.825 -> .83
		{150, 123453, 185180}, // 1851.795 -> .80
		{133, 100, 133},       // 1.33 × 1.00
		{1, 40, 0},            // 0.01 × 0.40 = 0.004 -> 0 (the caller must refuse this)
		{1, 50, 1},            // 0.005 -> 0.01
		{MaxQuantity, 100, 100000000},
	}
	for _, c := range cases {
		got, err := LineAmount(c.qty, c.rate)
		if err != nil || got != c.want {
			t.Errorf("LineAmount(%d, %d) = %d, %v; want %d", c.qty, c.rate, got, err, c.want)
		}
	}
	if _, err := LineAmount(MaxQuantity, MaxAmount); err == nil {
		t.Error("an overflowing line was accepted")
	}
}

func TestFormatMoney(t *testing.T) {
	cases := map[string]string{
		FormatMoney(INR, 10000000):     "₹1,00,000.00",
		FormatMoney(INR, 123456789):    "₹12,34,567.89",
		FormatMoney(PHP, 10000000):     "₱100,000.00",
		FormatMoney(PHP, 123456789):    "₱1,234,567.89",
		FormatMoney(INR, 5):            "₹0.05",
		FormatMoney(INR, 99999):        "₹999.99",
		FormatMoney(INR, 100000000000): "₹1,00,00,00,000.00",
		FormatQuantity(150):            "1.5",
		FormatQuantity(200):            "2",
		FormatQuantity(1):              "0.01",
		PlainAmount(150005):            "1500.05",
	}
	for got, want := range cases {
		if got != want {
			t.Errorf("got %q want %q", got, want)
		}
	}
	// What is printed must read back as the same number.
	for _, minor := range []int64{1, 99, 100, 123456789, 10000000} {
		back, err := ParseAmount(strings.TrimPrefix(FormatMoney(INR, minor), "₹"), "x")
		if err != nil || back != minor {
			t.Errorf("round trip %d -> %d, %v", minor, back, err)
		}
	}
}
