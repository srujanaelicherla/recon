package money

import "testing"

func TestWorkedTaxCases(t *testing.T) {
	doc, err := Price([]LineInput{{
		QuantityMicros: 1_500_000,
		UnitAmount:     10_000,
		TaxRateBps:     1800,
	}})
	if err != nil {
		t.Fatal(err)
	}
	line := doc.Lines[0]
	if line.Extension != 15_000 || line.Tax != 2_700 || line.Total != 17_700 {
		t.Fatalf("line = %+v", line)
	}
	if doc.Subtotal != 15_000 || doc.Tax != 2_700 || doc.Discount != 0 || doc.Total != 17_700 {
		t.Fatalf("document = %+v", doc)
	}

	half, err := DivRoundHalfAwayFromZero(1*5000, 10_000)
	if err != nil {
		t.Fatal(err)
	}
	if half != 1 {
		t.Fatalf("half-unit tax = %d, want 1", half)
	}
}

func TestHalfRoundsAwayFromZero(t *testing.T) {
	got, err := DivRoundHalfAwayFromZero(15, 10)
	if err != nil || got != 2 {
		t.Fatalf("got %d err %v", got, err)
	}
	got, err = DivRoundHalfAwayFromZero(14, 10)
	if err != nil || got != 1 {
		t.Fatalf("got %d err %v", got, err)
	}
}

func TestRejectsZeroLineAndOverflow(t *testing.T) {
	if _, err := Price([]LineInput{{QuantityMicros: 1, UnitAmount: 0}}); err == nil {
		t.Fatal("accepted a zero line")
	}
	if _, err := MulDivRound(^uint64(0), 2, 1); err != ErrOverflow {
		t.Fatalf("overflow err = %v", err)
	}
}
