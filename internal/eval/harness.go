// Package eval scores matchers on a fixed synthetic set.
// The numbers describe that set only. They are not a claim about real bank statements.
package eval

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"github.com/srujanaelicherla/recon/internal/matching"
)

type Example struct {
	Payment matching.Payment
	Books   matching.Books
	Truth   string
}

type Metrics struct {
	Method                string  `json:"method"`
	Precision             float64 `json:"precision"`
	Recall                float64 `json:"recall"`
	F1                    float64 `json:"f1"`
	FalsePositiveConfirms int     `json:"false_positive_confirmations"`
	ReviewShare           float64 `json:"review_share"`
	Predictions           int     `json:"predictions"`
	Truth                 int     `json:"truth"`
}

func Dataset() [][]Example {
	acme := uuid.New()
	day := date(2026, 3, 18)
	inv1042 := invoice(acme, "Acme Consulting", "INV-1042", date(2026, 3, 1), date(2026, 3, 15), 1_500_000)
	helios := invoice(uuid.New(), "Helios Studio", "INV-20", date(2026, 3, 1), date(2026, 3, 15), 800_000)
	north := invoice(uuid.New(), "Northwind Labs", "INV-21", date(2026, 3, 1), date(2026, 3, 15), 800_000)
	inv88 := invoice(acme, "Acme Consulting", "INV-88", date(2026, 3, 1), date(2026, 4, 1), 5_000_000)
	usd := inv1042
	usd.ID = uuid.New()
	usd.Currency = "USD"
	shared := invoice(acme, "Acme Consulting", "INV-9", date(2026, 3, 1), date(2026, 3, 20), 500_000)

	return [][]Example{
		{{
			Payment: pay("credit", "INR", 1_500_000, day, "UPI/ACME CONSULTING/INV-1042/UTR99881", ""),
			Books:   matching.Books{Invoices: []matching.Invoice{inv1042}},
			Truth:   "INV-1042",
		}},
		{{
			Payment: pay("credit", "INR", 800_000, day, "NEFT CREDIT", ""),
			Books:   matching.Books{Invoices: []matching.Invoice{helios, north}},
		}},
		{{
			Payment: pay("credit", "INR", 2_000_000, day, "ACME PART PAYMENT INV-88", ""),
			Books:   matching.Books{Invoices: []matching.Invoice{inv88}},
		}},
		{{
			Payment: pay("credit", "INR", 1_500_000, day, "INV-1042", ""),
			Books:   matching.Books{Invoices: []matching.Invoice{usd}},
		}},
		{
			{
				Payment: pay("credit", "INR", 500_000, day, "UPI ACME INV-9", "A"),
				Books:   matching.Books{Invoices: []matching.Invoice{shared}},
			},
			{
				Payment: pay("credit", "INR", 500_000, day, "UPI ACME INV-9", "B"),
				Books:   matching.Books{Invoices: []matching.Invoice{shared}},
			},
		},
	}
}

func DatasetHash() string {
	raw, _ := json.Marshal(describe(Dataset()))
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func Score(method string, batches [][]Example) Metrics {
	var tp, fp, truth, review, total int
	for _, batch := range batches {
		suggestions := make([]matching.Suggestion, len(batch))
		for i, example := range batch {
			total++
			if example.Truth != "" {
				truth++
			}
			suggestions[i] = predict(method, example)
		}
		if method == "match-v1+assignment" {
			suggestions = matching.Assign(suggestions)
		}
		for i, suggestion := range suggestions {
			if suggestion.Action == "review" {
				review++
			}
			if suggestion.Action != "ready_to_confirm" || len(suggestion.Candidates) != 1 {
				continue
			}
			if suggestion.Candidates[0].Invoice.Number == batch[i].Truth && batch[i].Truth != "" {
				tp++
			} else {
				fp++
			}
		}
	}
	precision := 1.0
	if tp+fp > 0 {
		precision = float64(tp) / float64(tp+fp)
	}
	recall := 1.0
	if truth > 0 {
		recall = float64(tp) / float64(truth)
	}
	f1 := 0.0
	if precision+recall > 0 {
		f1 = 2 * precision * recall / (precision + recall)
	}
	share := 0.0
	if total > 0 {
		share = float64(review) / float64(total)
	}
	return Metrics{
		Method: method, Precision: precision, Recall: recall, F1: f1,
		FalsePositiveConfirms: fp, ReviewShare: share, Predictions: tp + fp, Truth: truth,
	}
}

func predict(method string, example Example) matching.Suggestion {
	switch method {
	case "reference-only":
		return referenceOnly(example.Payment, example.Books.Invoices)
	case "amount-date":
		return amountDate(example.Payment, example.Books.Invoices)
	default:
		return matching.Decide(example.Payment, example.Books)
	}
}

func referenceOnly(payment matching.Payment, invoices []matching.Invoice) matching.Suggestion {
	tokens := matching.Tokens(payment.Description)
	var hits []matching.Invoice
	for _, invoice := range invoices {
		if payment.Currency == invoice.Currency && payment.Unallocated == invoice.Outstanding && tokens[matching.Normalize(invoice.Number)] {
			hits = append(hits, invoice)
		}
	}
	if len(hits) == 1 {
		return confirm(hits[0], payment.Unallocated)
	}
	return matching.Suggestion{Action: "review", Evidence: map[string]any{"reason": "reference-only"}}
}

func amountDate(payment matching.Payment, invoices []matching.Invoice) matching.Suggestion {
	var hits []matching.Invoice
	for _, invoice := range invoices {
		if payment.Currency != invoice.Currency || payment.Unallocated != invoice.Outstanding {
			continue
		}
		if payment.PostedOn.Before(invoice.IssueDate) || payment.PostedOn.After(invoice.DueDate.AddDate(0, 0, 120)) {
			continue
		}
		hits = append(hits, invoice)
	}
	if len(hits) == 1 {
		return confirm(hits[0], payment.Unallocated)
	}
	return matching.Suggestion{Action: "review", Evidence: map[string]any{"reason": "amount-date"}}
}

func confirm(invoice matching.Invoice, amount int64) matching.Suggestion {
	return matching.Suggestion{
		Action: "ready_to_confirm",
		Score:  1,
		Candidates: []matching.Candidate{{
			Invoice: invoice, ProposedAmount: amount, Score: 1,
		}},
	}
}

func describe(batches [][]Example) [][]string {
	var out [][]string
	for _, batch := range batches {
		var row []string
		for _, example := range batch {
			row = append(row, example.Payment.Description+"|"+example.Truth+"|"+example.Payment.Currency)
		}
		out = append(out, row)
	}
	return out
}

func pay(direction, currency string, amount int64, posted time.Time, narration, reference string) matching.Payment {
	return matching.Payment{
		ID: uuid.New(), Direction: direction, Currency: currency, Unallocated: amount,
		PostedOn: posted, Description: narration, Reference: reference,
	}
}

func invoice(customer uuid.UUID, name, number string, issued, due time.Time, outstanding int64) matching.Invoice {
	return matching.Invoice{
		ID: uuid.New(), Number: number, CustomerID: customer, CustomerName: name,
		Currency: "INR", IssueDate: issued, DueDate: due, Outstanding: outstanding,
	}
}

func date(year int, month time.Month, day int) time.Time {
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}
