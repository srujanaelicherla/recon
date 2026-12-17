// Package money is integer minor-unit arithmetic. It does not use floating point.
package money

import (
	"errors"
	"math"
	"math/bits"
)

const QuantityScale uint64 = 1_000_000

var (
	ErrOverflow = errors.New("amount overflow")
	ErrRange    = errors.New("amount out of range")
)

// DivRoundHalfAwayFromZero divides a non-negative numerator by a positive
// denominator and rounds halves away from zero.
func DivRoundHalfAwayFromZero(numerator, denominator uint64) (uint64, error) {
	if denominator == 0 {
		return 0, ErrRange
	}
	q, r := bits.Div64(0, numerator, denominator)
	if roundsUp(r, denominator) {
		if q == math.MaxUint64 {
			return 0, ErrOverflow
		}
		q++
	}
	return q, nil
}

// MulDivRound computes round(a * b / denominator) with a 128-bit intermediate.
func MulDivRound(a, b, denominator uint64) (int64, error) {
	if denominator == 0 {
		return 0, ErrRange
	}
	hi, lo := bits.Mul64(a, b)
	if hi >= denominator {
		return 0, ErrOverflow
	}
	q, r := bits.Div64(hi, lo, denominator)
	if roundsUp(r, denominator) {
		if q == math.MaxUint64 {
			return 0, ErrOverflow
		}
		q++
	}
	if q > math.MaxInt64 {
		return 0, ErrOverflow
	}
	return int64(q), nil
}

func roundsUp(remainder, denominator uint64) bool {
	if remainder == 0 {
		return false
	}
	if remainder > math.MaxUint64/2 {
		return true
	}
	return remainder*2 >= denominator
}

type LineInput struct {
	QuantityMicros int64
	UnitAmount     int64
	Discount       int64
	TaxRateBps     int
}

type Line struct {
	Extension int64
	Discount  int64
	Tax       int64
	Total     int64
}

type Document struct {
	Subtotal int64
	Discount int64
	Tax      int64
	Total    int64
	Lines    []Line
}

// Price computes one line and the document totals from positive quantities and
// non-negative amounts. Tax is rounded on the extension, then the line discount
// is subtracted. Each line total must be at least 1 minor unit.
func Price(lines []LineInput) (Document, error) {
	if len(lines) == 0 || len(lines) > 50 {
		return Document{}, ErrRange
	}
	var doc Document
	for _, in := range lines {
		line, err := priceLine(in)
		if err != nil {
			return Document{}, err
		}
		doc.Lines = append(doc.Lines, line)
		doc.Subtotal, err = add(doc.Subtotal, line.Extension)
		if err != nil {
			return Document{}, err
		}
		doc.Discount, err = add(doc.Discount, line.Discount)
		if err != nil {
			return Document{}, err
		}
		doc.Tax, err = add(doc.Tax, line.Tax)
		if err != nil {
			return Document{}, err
		}
		doc.Total, err = add(doc.Total, line.Total)
		if err != nil {
			return Document{}, err
		}
	}
	if doc.Total < 1 {
		return Document{}, ErrRange
	}
	return doc, nil
}

func priceLine(in LineInput) (Line, error) {
	if in.QuantityMicros < 1 || in.UnitAmount < 0 || in.Discount < 0 || in.TaxRateBps < 0 || in.TaxRateBps > 10_000 {
		return Line{}, ErrRange
	}
	extension, err := MulDivRound(uint64(in.QuantityMicros), uint64(in.UnitAmount), QuantityScale)
	if err != nil {
		return Line{}, err
	}
	tax, err := MulDivRound(uint64(extension), uint64(in.TaxRateBps), 10_000)
	if err != nil {
		return Line{}, err
	}
	gross, err := add(extension, tax)
	if err != nil {
		return Line{}, err
	}
	if in.Discount > gross {
		return Line{}, ErrRange
	}
	total := gross - in.Discount
	if total < 1 {
		return Line{}, ErrRange
	}
	return Line{Extension: extension, Discount: in.Discount, Tax: tax, Total: total}, nil
}

func add(a, b int64) (int64, error) {
	if b > 0 && a > math.MaxInt64-b {
		return 0, ErrOverflow
	}
	if b < 0 && a < math.MinInt64-b {
		return 0, ErrOverflow
	}
	return a + b, nil
}
