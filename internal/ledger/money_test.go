package ledger

import (
	"strings"
	"testing"
)

func TestParseDecimalCommas(t *testing.T) {
	good := []struct {
		in     string
		places int
		want   int64
	}{
		{"1,00,000", 2, 10000000},      // Indian grouping
		{"10,00,000.50", 2, 100000050}, // Indian, with decimals
		{"100,000", 2, 10000000},       // international grouping
		{"1,234,567.89", 2, 123456789},
		{"12500", 2, 1250000},
		{"0.5", 2, 50},
		{".75", 2, 75},
		{"83.2450", 4, 832450},
		{"1500", 0, 1500},  // yen has no minor unit
		{"1.250", 3, 1250}, // dinar has three
		{" 2,500.00 ", 2, 250000},
	}
	for _, c := range good {
		got, err := ParseDecimal(c.in, c.places)
		if err != nil || got != c.want {
			t.Errorf("ParseDecimal(%q,%d) = %d, %v; want %d", c.in, c.places, got, err, c.want)
		}
	}
	bad := []struct{ in, says string }{
		{"1,5", "thousands separator"},     // a decimal comma is not 15
		{"80,50", "thousands separator"},   // not 8050
		{"1,00,00", "thousands separator"}, // misplaced group, not 10000
		{"100,00,000", "thousands separator"},
		{"1,,000", "thousands separator"},
		{"12.345", "3 decimals"},
		{"83.24501", "5 decimals"},
		{"-5", "negative"},
		{"", "needed"},
		{"0", "zero"},
		{"0.00", "zero"},
		{"5.", "ends with a point"},
		{"1.2.3", "second point"},
		{"12a", "not a number"},
		{"1e5", "not a number"},
		{"99999999999999", "too large"},
	}
	for _, c := range bad {
		_, err := ParseDecimal(c.in, 2)
		if c.in == "83.24501" {
			_, err = ParseDecimal(c.in, 4)
		}
		if err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("ParseDecimal(%q) error = %v; want one saying %q", c.in, err, c.says)
		}
		if err != nil && c.in != "" && !strings.Contains(err.Error(), c.in) {
			t.Errorf("ParseDecimal(%q) error %q does not quote what was typed", c.in, err)
		}
	}
	if _, err := ParseDecimal("1500.5", 0); err == nil || !strings.Contains(err.Error(), "no minor unit") {
		t.Errorf("yen with decimals: %v", err)
	}
}

func TestConvertExactAndHalfUp(t *testing.T) {
	// USD 12,500.00 at Rs 83.0000 = Rs 10,37,500.00
	if got := Convert(1250000, 2, 830000, 1); got != 103750000 {
		t.Errorf("USD 12,500 at 83 = %d paise", got)
	}
	// USD 0.01 at Rs 83.1250 = 0.83125 rupees = 83.125 paise -> 83 paise (below half)
	if got := Convert(1, 2, 831250, 1); got != 83 {
		t.Errorf("got %d", got)
	}
	// USD 0.02 at Rs 83.1250 = 166.25 paise -> 166
	if got := Convert(2, 2, 831250, 1); got != 166 {
		t.Errorf("got %d", got)
	}
	// USD 0.04 at 83.1250 = 332.5 paise -> 333 (half up)
	if got := Convert(4, 2, 831250, 1); got != 333 {
		t.Errorf("half up: got %d", got)
	}
	// JPY 15,00,000 quoted at Rs 55.2300 per 100 yen = Rs 8,28,450.00
	if got := Convert(1500000, 0, 552300, 100); got != 82845000 {
		t.Errorf("JPY per 100: got %d", got)
	}
	// KWD 1.250 at Rs 270.5000 = Rs 338.125 -> Rs 338.13
	if got := Convert(1250, 3, 2705000, 1); got != 33813 {
		t.Errorf("KWD: got %d", got)
	}
	// A large amount does not overflow: USD 99,99,99,99,999.99 at Rs 99.9999
	if got := Convert(999999999999, 2, 999999, 1); got != 99999899999900 {
		t.Errorf("large: got %d", got)
	}
}

func TestShareAndFormat(t *testing.T) {
	if got := Share(100, 1, 3); got != 33 {
		t.Errorf("share %d", got)
	}
	if got := Share(100, 1, 2); got != 50 {
		t.Errorf("share %d", got)
	}
	cases := map[string]string{
		Rupees(103750000):            "Rs 10,37,500.00",
		Rupees(-12345):               "Rs -123.45",
		Rupees(5):                    "Rs 0.05",
		Money(1250000, "USD"):        "USD 12,500.00",
		Money(1500000, "JPY"):        "JPY 1,500,000",
		Money(1250, "KWD"):           "KWD 1.250",
		RateText(552300, 100, "JPY"): "Rs 55.2300 per 100 JPY",
	}
	for got, want := range cases {
		if got != want {
			t.Errorf("got %q want %q", got, want)
		}
	}
}

func TestDates(t *testing.T) {
	cases := [][3]string{
		{"2026-05-31", "9", "2027-02-28"}, // clamped to a shorter month
		{"2027-05-31", "9", "2028-02-29"}, // leap year
		{"2026-10-15", "9", "2027-07-15"},
		{"2026-10-15", "12", "2027-10-15"},
		{"2026-01-31", "1", "2026-02-28"},
	}
	for _, c := range cases {
		n := map[string]int{"9": 9, "12": 12, "1": 1}[c[1]]
		if got := FormatDate(AddMonths(mustDate(c[0]), n)); got != c[2] {
			t.Errorf("%s + %s months = %s, want %s", c[0], c[1], got, c[2])
		}
	}
	s, e, err := ParseFY("2026-27")
	if err != nil || FormatDate(s) != "2026-04-01" || FormatDate(e) != "2027-03-31" {
		t.Errorf("FY: %v %v %v", s, e, err)
	}
	for _, bad := range []string{"2026-28", "2026", "26-27", "2026-2027"} {
		if _, _, err := ParseFY(bad); err == nil {
			t.Errorf("FY %q accepted", bad)
		}
	}
	if _, err := ParseDate("2026-02-30"); err == nil {
		t.Error("30 February accepted")
	}
	if Norm("INV-001 /a") != "INV001A" || Norm("inv 001a") != "INV001A" {
		t.Error("Norm")
	}
}
