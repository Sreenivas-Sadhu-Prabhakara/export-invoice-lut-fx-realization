package ledger

import (
	"errors"
	"fmt"
	"math/big"
	"strings"
)

// currencies lists the invoice currencies this tool accepts, with the number of
// minor-unit digits each one has (ISO 4217). A currency not listed is refused
// rather than guessed: a wrong exponent would misstate every amount a hundredfold.
var currencies = map[string]int{
	"INR": 2, "USD": 2, "EUR": 2, "GBP": 2, "AED": 2, "AUD": 2, "CAD": 2, "CHF": 2,
	"CNY": 2, "DKK": 2, "HKD": 2, "MYR": 2, "NOK": 2, "NZD": 2, "QAR": 2, "SAR": 2,
	"SEK": 2, "SGD": 2, "THB": 2, "ZAR": 2, "JPY": 0, "KRW": 0, "BHD": 3, "KWD": 3, "OMR": 3,
}

// Currencies returns the accepted codes, sorted.
func Currencies() []string {
	out := make([]string, 0, len(currencies))
	for c := range currencies {
		out = append(out, c)
	}
	sortStrings(out)
	return out
}

// Exponent is the number of minor-unit digits of a currency.
func Exponent(code string) (int, error) {
	exp, ok := currencies[code]
	if !ok {
		return 0, fmt.Errorf("%q is not a currency this tool knows; pick one from the list", code)
	}
	return exp, nil
}

// RatePlaces is how many decimals a logged exchange rate keeps (INR per unit).
const RatePlaces = 4

// maxIntDigits keeps every parsed amount far inside int64 once scaled.
const maxIntDigits = 13

// ParseDecimal reads a typed positive number into an integer scaled by
// 10^places. A comma is accepted only as a well-formed thousands separator,
// Indian (1,00,000) or international (100,000) grouping; "1,5" or "80,50" is
// refused with the text that was typed, never read as 15 or 8050.
func ParseDecimal(typed string, places int) (int64, error) {
	s := strings.TrimSpace(typed)
	if s == "" {
		return 0, errors.New("an amount is needed")
	}
	if strings.HasPrefix(s, "-") {
		return 0, fmt.Errorf("%q is negative; amounts here are always positive", typed)
	}
	whole, frac, hasPoint := strings.Cut(s, ".")
	if hasPoint && frac == "" {
		return 0, fmt.Errorf("%q ends with a point; type the decimals or remove the point", typed)
	}
	if strings.Contains(frac, ",") || strings.Contains(frac, ".") {
		return 0, fmt.Errorf("%q has a comma or a second point after the decimal point", typed)
	}
	if strings.Contains(whole, ",") {
		if !wellGrouped(whole) {
			return 0, fmt.Errorf("%q: a comma is read only as a thousands separator (1,00,000 or 100,000); use a point for decimals", typed)
		}
		whole = strings.ReplaceAll(whole, ",", "")
	}
	if whole == "" {
		whole = "0"
	}
	if !allDigits(whole) || !allDigits(frac) {
		return 0, fmt.Errorf("%q is not a number", typed)
	}
	if len(frac) > places {
		if places == 0 {
			return 0, fmt.Errorf("%q has decimals, but this currency has no minor unit", typed)
		}
		return 0, fmt.Errorf("%q has %d decimals; this field keeps %d", typed, len(frac), places)
	}
	whole = strings.TrimLeft(whole, "0")
	if len(whole) > maxIntDigits {
		return 0, fmt.Errorf("%q is too large for this tool", typed)
	}
	frac += strings.Repeat("0", places-len(frac))
	var v int64
	for _, r := range whole + frac {
		v = v*10 + int64(r-'0')
	}
	if v == 0 {
		return 0, fmt.Errorf("%q is zero; an amount here must be more than nothing", typed)
	}
	return v, nil
}

func allDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// wellGrouped accepts 1,234,567 (groups of three) or 12,34,567 (Indian: a last
// group of three, groups of two before it).
func wellGrouped(s string) bool {
	groups := strings.Split(s, ",")
	for _, g := range groups {
		if g == "" || !allDigits(g) {
			return false
		}
	}
	first, rest := groups[0], groups[1:]
	international := len(first) <= 3
	for _, g := range rest {
		international = international && len(g) == 3
	}
	if international {
		return true
	}
	last := rest[len(rest)-1]
	if len(first) > 2 || len(last) != 3 {
		return false
	}
	for _, g := range rest[:len(rest)-1] {
		if len(g) != 2 {
			return false
		}
	}
	return true
}

// Convert turns an amount in minor units of a currency into paise at a rate of
// rate4/10^4 rupees for `per` units, rounding half up (half away from zero; all
// amounts are positive). Exact integer arithmetic: no binary floats.
func Convert(minor int64, exp int, rate4 int64, per int64) int64 {
	num := new(big.Int).Mul(big.NewInt(minor), big.NewInt(rate4))
	num.Mul(num, big.NewInt(100))
	den := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(exp)), nil)
	den.Mul(den, big.NewInt(per*10000))
	return divHalfUp(num, den)
}

// Share is round-half-up(total × part / whole), for splitting one receipt's
// rupees across the invoices it settles.
func Share(total, part, whole int64) int64 {
	num := new(big.Int).Mul(big.NewInt(total), big.NewInt(part))
	return divHalfUp(num, big.NewInt(whole))
}

func divHalfUp(num, den *big.Int) int64 {
	twice := new(big.Int).Mul(num, big.NewInt(2))
	twice.Add(twice, den)
	return twice.Quo(twice, new(big.Int).Mul(den, big.NewInt(2))).Int64()
}

// FormatMinor writes minor units as a plain decimal with grouping: Indian
// grouping for INR, international for everything else.
func FormatMinor(v int64, exp int, indian bool) string {
	neg := v < 0
	if neg {
		v = -v
	}
	digits := fmt.Sprintf("%0*d", exp+1, v)
	whole, frac := digits[:len(digits)-exp], digits[len(digits)-exp:]
	out := group(whole, indian)
	if exp > 0 {
		out += "." + frac
	}
	if neg {
		out = "-" + out
	}
	return out
}

func group(whole string, indian bool) string {
	if len(whole) <= 3 {
		return whole
	}
	head, tail := whole[:len(whole)-3], whole[len(whole)-3:]
	step := 3
	if indian {
		step = 2
	}
	var parts []string
	for len(head) > step {
		parts = append([]string{head[len(head)-step:]}, parts...)
		head = head[:len(head)-step]
	}
	parts = append([]string{head}, parts...)
	return strings.Join(append(parts, tail), ",")
}

// Money formats an amount with its currency code, e.g. "USD 12,500.00".
func Money(v int64, code string) string {
	exp, err := Exponent(code)
	if err != nil {
		return fmt.Sprintf("%d (unknown currency %s)", v, code)
	}
	return code + " " + FormatMinor(v, exp, code == "INR")
}

// Rupees formats paise, e.g. "Rs 10,37,500.00".
func Rupees(paise int64) string { return "Rs " + FormatMinor(paise, 2, true) }

// RateText formats a logged rate, e.g. "Rs 83.0000 per 1 USD".
func RateText(rate4, per int64, code string) string {
	return fmt.Sprintf("Rs %s per %d %s", FormatMinor(rate4, RatePlaces, false), per, code)
}
