// Package sow is the pure logic of the proposal and statement-of-work builder:
// money in minor units, the block library and rate card, proposal drafts, the
// frozen versions a client is sent, and the append-only, hash-chained event log
// that records issue, views and acceptance. It does no input or output of its
// own; the HTTP layer and the store in package main do that.
package sow

import (
	"fmt"
	"math/big"
	"strconv"
	"strings"
)

// Currency is the currency of a rate or a proposal. Every amount in this
// package is an int64 count of its minor unit: paise for INR, centavos for PHP.
type Currency string

const (
	INR Currency = "INR"
	PHP Currency = "PHP"
)

// ParseCurrency accepts only the two currencies the tool supports.
func ParseCurrency(raw string) (Currency, error) {
	switch c := Currency(strings.ToUpper(strings.TrimSpace(raw))); c {
	case INR, PHP:
		return c, nil
	}
	return "", fmt.Errorf("currency %q is not INR or PHP", raw)
}

// Symbol is the sign printed before an amount.
func (c Currency) Symbol() string {
	if c == PHP {
		return "₱"
	}
	return "₹"
}

// MaxAmount caps any single amount or total, in minor units: 1,000 crore rupees
// or ten billion pesos. Far above any MSME proposal; it exists so the
// arithmetic can never overflow.
const MaxAmount int64 = 1_000_000_000_000

// MaxQuantity caps a line's quantity, in hundredths: one million units.
const MaxQuantity int64 = 100_000_000

// ParseAmount reads an amount typed by a person into minor units. A point is
// the only decimal separator, with at most two digits after it. A comma is
// accepted only as a well-formed thousands separator, in Indian (1,00,000) or
// international (100,000) grouping; anything else (1,5 or 1,00,00 or 80,50) is
// refused with a message that repeats what was typed, never silently read as a
// different number.
func ParseAmount(raw, what string) (int64, error) {
	n, err := parseDecimal2(raw, what)
	if err != nil {
		return 0, err
	}
	if n > MaxAmount {
		return 0, fmt.Errorf("%s %q is larger than this tool handles", what, strings.TrimSpace(raw))
	}
	return n, nil
}

// ParseQuantity reads a quantity into hundredths of a unit (1.5 hours is 150).
// It must be more than zero.
func ParseQuantity(raw, what string) (int64, error) {
	n, err := parseDecimal2(raw, what)
	if err != nil {
		return 0, err
	}
	if n == 0 {
		return 0, fmt.Errorf("%s is zero", what)
	}
	if n > MaxQuantity {
		return 0, fmt.Errorf("%s %q is more than a million units", what, strings.TrimSpace(raw))
	}
	return n, nil
}

func parseDecimal2(raw, what string) (int64, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, fmt.Errorf("%s is empty", what)
	}
	if strings.HasPrefix(s, "-") {
		return 0, fmt.Errorf("%s %q is negative", what, s)
	}
	whole, frac, hasPoint := strings.Cut(s, ".")
	if hasPoint && (frac == "" || len(frac) > 2 || !allDigits(frac)) {
		if strings.Contains(frac, ",") {
			return 0, fmt.Errorf("%s %q: a comma after the decimal point is not a number this tool reads; use a point for decimals and a comma only between thousands", what, s)
		}
		return 0, fmt.Errorf("%s %q: give at most two digits after the decimal point", what, s)
	}
	if strings.Contains(whole, ",") {
		if !wellGrouped(whole) {
			return 0, fmt.Errorf("%s %q: a comma is accepted only between thousands, as in 1,00,000 or 100,000; for a decimal use a point, as in 1.5", what, s)
		}
		whole = strings.ReplaceAll(whole, ",", "")
	}
	if whole == "" || !allDigits(whole) {
		return 0, fmt.Errorf("%s %q is not a number: type digits only, without a currency sign", what, s)
	}
	whole = strings.TrimLeft(whole, "0")
	if len(whole) > 15 {
		return 0, fmt.Errorf("%s %q is larger than this tool handles", what, s)
	}
	units := int64(0)
	if whole != "" {
		units, _ = strconv.ParseInt(whole, 10, 64) // digits only and at most 15 of them
	}
	cents := int64(0)
	if hasPoint {
		if len(frac) == 1 {
			frac += "0"
		}
		cents, _ = strconv.ParseInt(frac, 10, 64)
	}
	return units*100 + cents, nil
}

func allDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s != ""
}

// wellGrouped reports whether a comma-separated integer is in Indian grouping
// (a last group of three, earlier groups of two, a first group of one or two)
// or international grouping (groups of three, a first group of one to three).
func wellGrouped(s string) bool {
	groups := strings.Split(s, ",")
	first, last, middle := groups[0], groups[len(groups)-1], groups[1:len(groups)-1]
	if !allDigits(first) || len(first) > 3 || !allDigits(last) || len(last) != 3 {
		return false
	}
	all := func(n int) bool {
		for _, g := range middle {
			if len(g) != n || !allDigits(g) {
				return false
			}
		}
		return true
	}
	return all(3) || (all(2) && len(first) <= 2)
}

// LineAmount is quantity times rate, rounded half up to the nearest minor
// unit. Quantity is in hundredths, rate in minor units per whole unit, so the
// exact product is qty*rate/100; big integers keep it exact before rounding.
func LineAmount(qtyHundredths, rate int64) (int64, error) {
	if qtyHundredths <= 0 || rate < 0 {
		return 0, fmt.Errorf("quantity must be above zero and rate not negative")
	}
	p := new(big.Int).Mul(big.NewInt(qtyHundredths), big.NewInt(rate))
	p.Add(p, big.NewInt(50))
	p.Quo(p, big.NewInt(100))
	if !p.IsInt64() || p.Int64() > MaxAmount {
		return 0, fmt.Errorf("that line comes to more than this tool handles")
	}
	return p.Int64(), nil
}

// FormatMoney prints minor units with the currency sign: Indian grouping for
// rupees (₹1,00,000.00), international for pesos (₱100,000.00).
func FormatMoney(c Currency, minor int64) string {
	sign := ""
	if minor < 0 {
		sign, minor = "-", -minor
	}
	return fmt.Sprintf("%s%s%s.%02d", sign, c.Symbol(), group(strconv.FormatInt(minor/100, 10), c == INR), minor%100)
}

// FormatQuantity prints hundredths without trailing zeros: 150 is "1.5".
func FormatQuantity(h int64) string {
	s := strconv.FormatInt(h/100, 10)
	if f := h % 100; f != 0 {
		s += strings.TrimRight(fmt.Sprintf(".%02d", f), "0")
	}
	return s
}

// PlainAmount prints minor units the way ParseAmount reads them back, with no
// sign and no grouping, for an edit field.
func PlainAmount(minor int64) string { return fmt.Sprintf("%d.%02d", minor/100, minor%100) }

func group(digits string, indian bool) string {
	if len(digits) <= 3 {
		return digits
	}
	head, tail := digits[:len(digits)-3], digits[len(digits)-3:]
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
	return strings.Join(parts, ",") + "," + tail
}
