package matching

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestExamples(t *testing.T) {
	acme := uuid.New()
	inv1042 := invoice(acme, "Acme Consulting", "INV-1042", date(2026, 3, 1), date(2026, 3, 15), 1_500_000)
	helios := invoice(uuid.New(), "Helios Studio", "INV-20", date(2026, 3, 1), date(2026, 3, 15), 800_000)
	north := invoice(uuid.New(), "Northwind Labs", "INV-21", date(2026, 3, 1), date(2026, 3, 15), 800_000)
	inv88 := invoice(acme, "Acme Consulting", "INV-88", date(2026, 3, 1), date(2026, 4, 1), 5_000_000)
	inv10 := invoice(acme, "Acme Consulting", "INV-10", date(2026, 3, 1), date(2026, 3, 20), 1_000_000)
	inv11 := invoice(acme, "Acme Consulting", "INV-11", date(2026, 3, 1), date(2026, 3, 20), 1_500_000)
	inv7 := invoice(acme, "Acme Consulting", "INV-7", date(2026, 3, 1), date(2026, 3, 20), 1_000_000)
	usd := inv1042
	usd.ID = uuid.New()
	usd.Currency = "USD"

	exact := Decide(payment("credit", "INR", 1_500_000, date(2026, 3, 18), "UPI/ACME CONSULTING/INV-1042/UTR99881", ""), Books{Invoices: []Invoice{inv1042}})
	if exact.Action != "ready_to_confirm" || exact.Score != 850 || exact.Candidates[0].ProposedAmount != 1_500_000 {
		t.Fatalf("exact = %+v signals %+v", exact, exact.Candidates[0].Signals)
	}

	ambiguous := Decide(payment("credit", "INR", 800_000, date(2026, 3, 18), "NEFT CREDIT", ""), Books{Invoices: []Invoice{helios, north}})
	if ambiguous.Action != "review" || len(ambiguous.Candidates) != 2 || ambiguous.Evidence["preselected"] != false {
		t.Fatalf("ambiguous = %+v", ambiguous)
	}
	if ambiguous.Candidates[0].Score != ambiguous.Candidates[1].Score {
		t.Fatal("amount tie should keep equal scores")
	}

	partial := Decide(payment("credit", "INR", 2_000_000, date(2026, 3, 18), "ACME PART PAYMENT INV-88", ""), Books{Invoices: []Invoice{inv88}})
	if partial.Action != "review" || partial.Evidence["kind"] != "partial" || partial.Candidates[0].ProposedAmount != 2_000_000 {
		t.Fatalf("partial = %+v", partial)
	}

	combined := Decide(payment("credit", "INR", 2_500_000, date(2026, 3, 18), "INV-10 INV-11", ""), Books{Invoices: []Invoice{inv10, inv11}})
	if combined.Action != "review" || combined.Evidence["kind"] != "split" || len(combined.Candidates) != 2 {
		t.Fatalf("split = %+v", combined)
	}
	if combined.Candidates[0].ProposedAmount != 1_000_000 || combined.Candidates[1].ProposedAmount != 1_500_000 {
		t.Fatalf("split amounts = %+v", combined.Candidates)
	}
	tooBig := Decide(payment("credit", "INR", 2_500_000, date(2026, 3, 18), "INV-10 INV-11", ""), Books{Invoices: []Invoice{
		func() Invoice { item := inv10; item.Outstanding = 1_500_000; return item }(),
		func() Invoice { item := inv11; item.Outstanding = 1_500_000; return item }(),
	}})
	if tooBig.Candidates[0].ProposedAmount != 0 || tooBig.Evidence["kind"] != "split" {
		t.Fatalf("oversized split = %+v", tooBig)
	}

	over := Decide(payment("credit", "INR", 1_200_000, date(2026, 3, 18), "INV-7", ""), Books{Invoices: []Invoice{inv7}})
	if over.Action != "review" || over.Evidence["kind"] != "overpayment" || over.Candidates[0].ProposedAmount != 1_000_000 {
		t.Fatalf("overpayment = %+v", over)
	}

	creditID := uuid.New()
	reversal := Decide(payment("debit", "INR", 500_000, date(2026, 3, 20), "REV UTR X", ""), Books{Credits: []PriorCredit{{
		ID: creditID, Amount: 500_000, Reference: "X",
	}}})
	if reversal.Action != "review" || reversal.ReversalOf == nil || *reversal.ReversalOf != creditID {
		t.Fatalf("reversal = %+v", reversal)
	}
	if len(reversal.Candidates) != 0 {
		t.Fatal("a reversal is not an invoice match")
	}

	wrong := Decide(payment("credit", "INR", 1_500_000, date(2026, 3, 18), "INV-1042", ""), Books{Invoices: []Invoice{usd}})
	if wrong.Action != "no_match" || wrong.Evidence["reason"] != "no compatible invoice" {
		t.Fatalf("currency = %+v", wrong)
	}

	if len(Tokens("UPI 12")) != 0 {
		t.Fatal("a bare small integer is not an invoice reference")
	}
}

func invoice(customer uuid.UUID, name, number string, issued, due time.Time, outstanding int64) Invoice {
	return Invoice{
		ID: uuid.New(), Number: number, CustomerID: customer, CustomerName: name,
		Currency: "INR", IssueDate: issued, DueDate: due, Outstanding: outstanding,
	}
}

func payment(direction, currency string, amount int64, posted time.Time, description, reference string) Payment {
	return Payment{ID: uuid.New(), Direction: direction, Currency: currency, Unallocated: amount, PostedOn: posted, Description: description, Reference: reference}
}

func date(year int, month time.Month, day int) time.Time {
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}
