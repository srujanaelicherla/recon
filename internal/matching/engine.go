// Package matching implements match-v1. Scores are ranks from 0 to 1000.
// They are not probabilities, and a suggestion does not post the ledger.
package matching

import (
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
)

const Algorithm = "match-v1"

var invoiceToken = regexp.MustCompile(`\b[A-Z]{2,12}-\d{1,6}(?:-\d{1,6})?\b`)

type Invoice struct {
	ID           uuid.UUID
	Number       string
	CustomerID   uuid.UUID
	CustomerName string
	Aliases      []string
	Currency     string
	IssueDate    time.Time
	DueDate      time.Time
	Outstanding  int64
}

type Payment struct {
	ID            uuid.UUID
	SourceAccount uuid.UUID
	Direction     string
	Currency      string
	Unallocated   int64
	PostedOn      time.Time
	Description   string
	Reference     string
}

type PriorCredit struct {
	ID          uuid.UUID
	Amount      int64
	Reference   string
	Description string
}

type Candidate struct {
	Invoice        Invoice
	Score          int
	ProposedAmount int64
	Signals        map[string]int
	Conflicts      []string
}

type Suggestion struct {
	Action     string
	Score      int
	Candidates []Candidate
	Evidence   map[string]any
	ReversalOf *uuid.UUID
}

type Books struct {
	Invoices []Invoice
	Credits  []PriorCredit
}

func Decide(payment Payment, books Books) Suggestion {
	narration := Normalize(payment.Description + " " + payment.Reference)
	if payment.Direction == "debit" {
		return reversal(payment, narration, books.Credits)
	}
	open := make([]Invoice, 0, len(books.Invoices))
	var foreign int
	for _, invoice := range books.Invoices {
		if invoice.Currency != payment.Currency {
			foreign++
			continue
		}
		if invoice.Outstanding < 1 {
			continue
		}
		open = append(open, invoice)
	}
	if len(open) == 0 {
		reason := "no compatible invoice"
		if foreign > 0 {
			reason = "no compatible invoice"
		}
		return Suggestion{Action: "no_match", Evidence: map[string]any{"reason": reason}}
	}
	tokens := Tokens(narration)
	var referenced []Invoice
	seen := map[uuid.UUID]bool{}
	for _, invoice := range open {
		if tokens[Normalize(invoice.Number)] && !seen[invoice.ID] {
			referenced = append(referenced, invoice)
			seen[invoice.ID] = true
		}
	}
	if len(referenced) >= 2 && len(referenced) <= 5 {
		return split(payment, referenced, open)
	}
	scored := scoreAll(payment, narration, open)
	if len(referenced) == 1 {
		return singleReference(payment, referenced[0], scored)
	}
	return fromScores(scored, "Neither narration names a customer nor a reference, so tied amounts stay in review.")
}

func Tokens(narration string) map[string]bool {
	out := map[string]bool{}
	for _, token := range invoiceToken.FindAllString(Normalize(narration), -1) {
		out[token] = true
	}
	return out
}

func Normalize(value string) string {
	var b strings.Builder
	space := false
	for _, r := range strings.ToUpper(value) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' {
			b.WriteRune(r)
			space = false
			continue
		}
		if !space && b.Len() > 0 {
			b.WriteByte(' ')
			space = true
		}
	}
	return strings.TrimSpace(b.String())
}

func reversal(payment Payment, narration string, credits []PriorCredit) Suggestion {
	ref := Normalize(payment.Reference)
	marker := strings.Contains(narration, "REV") || strings.Contains(narration, "REVERSAL")
	for _, credit := range credits {
		sameRef := ref != "" && Normalize(credit.Reference) == ref
		narrationRef := marker && credit.Reference != "" && strings.Contains(narration, Normalize(credit.Reference)) && credit.Amount == payment.Unallocated
		if (sameRef && credit.Amount == payment.Unallocated) || narrationRef {
			id := credit.ID
			return Suggestion{
				Action:     "review",
				Score:      800,
				ReversalOf: &id,
				Evidence: map[string]any{
					"kind":                       "reversal",
					"reversal_of_transaction_id": id.String(),
					"reason":                     "This debit matches a prior credit and is not applied to a sales invoice.",
				},
			}
		}
	}
	return Suggestion{Action: "no_match", Evidence: map[string]any{"reason": "no prior credit to reverse"}}
}

func split(payment Payment, referenced, open []Invoice) Suggestion {
	var sum int64
	for _, invoice := range referenced {
		sum += invoice.Outstanding
	}
	evidence := map[string]any{
		"kind":            "split",
		"referenced":      numbers(referenced),
		"outstanding_sum": sum,
	}
	scored := scoreAll(payment, Normalize(payment.Description), open)
	byID := map[uuid.UUID]Candidate{}
	for _, candidate := range scored {
		byID[candidate.Invoice.ID] = candidate
	}
	out := make([]Candidate, 0, len(referenced))
	proposeFull := sum <= payment.Unallocated
	if sum > payment.Unallocated {
		evidence["reason"] = "The referenced invoices sum to more than the payment. Amounts are left for you to enter."
	} else if sum < payment.Unallocated {
		evidence["reason"] = "Each referenced invoice can be paid in full. The remainder stays unallocated."
	} else {
		evidence["reason"] = "The referenced invoices sum to the payment."
	}
	var top int
	for _, invoice := range referenced {
		candidate := byID[invoice.ID]
		if candidate.Invoice.ID == uuid.Nil {
			candidate = Candidate{Invoice: invoice, Signals: map[string]int{}}
		}
		if proposeFull {
			candidate.ProposedAmount = invoice.Outstanding
		} else {
			candidate.ProposedAmount = 0
		}
		if candidate.Score > top {
			top = candidate.Score
		}
		out = append(out, candidate)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Invoice.Number < out[j].Invoice.Number })
	return Suggestion{Action: "review", Score: clamp(top), Candidates: out, Evidence: evidence}
}

func singleReference(payment Payment, invoice Invoice, scored []Candidate) Suggestion {
	var chosen *Candidate
	for i := range scored {
		if scored[i].Invoice.ID == invoice.ID {
			chosen = &scored[i]
			break
		}
	}
	if chosen == nil {
		return Suggestion{Action: "no_match", Evidence: map[string]any{"reason": "no compatible invoice"}}
	}
	if strict(payment, *chosen) && !tied(scored) {
		chosen.ProposedAmount = payment.Unallocated
		return Suggestion{
			Action:     "ready_to_confirm",
			Score:      chosen.Score,
			Candidates: []Candidate{*chosen},
			Evidence: map[string]any{
				"reason":       "One invoice number, the amount settles it, and the customer signal does not conflict.",
				"reference":    invoice.Number,
				"amount_minor": payment.Unallocated,
				"currency":     payment.Currency,
				"customer":     invoice.CustomerName,
			},
		}
	}
	if payment.Unallocated < invoice.Outstanding {
		chosen.ProposedAmount = payment.Unallocated
		return Suggestion{
			Action:     "review",
			Score:      chosen.Score,
			Candidates: []Candidate{*chosen},
			Evidence:   map[string]any{"kind": "partial", "reason": "The reference matches and the payment is smaller than the amount still owed."},
		}
	}
	if payment.Unallocated > invoice.Outstanding {
		chosen.ProposedAmount = invoice.Outstanding
		return Suggestion{
			Action:     "review",
			Score:      chosen.Score,
			Candidates: []Candidate{*chosen},
			Evidence:   map[string]any{"kind": "overpayment", "reason": "The reference matches. Only the outstanding amount is proposed; the rest stays on the payment."},
		}
	}
	return fromScores(scored, "The reference matches, and the suggestion needs a person.")
}

func fromScores(scored []Candidate, reason string) Suggestion {
	if len(scored) == 0 {
		return Suggestion{Action: "no_match", Evidence: map[string]any{"reason": "no compatible invoice"}}
	}
	if len(scored) > 5 {
		scored = scored[:5]
	}
	if tied(scored) {
		reason = "The amount is shared and the narration identifies neither invoice."
	}
	return Suggestion{Action: "review", Score: scored[0].Score, Candidates: scored, Evidence: map[string]any{"reason": reason, "preselected": false}}
}

func scoreAll(payment Payment, narration string, open []Invoice) []Candidate {
	var scored []Candidate
	for _, invoice := range open {
		signals := map[string]int{}
		var conflicts []string
		reference := Tokens(narration)[Normalize(invoice.Number)]
		if reference {
			signals["reference"] = 400
		}
		name := nameScore(narration, invoice.CustomerName)
		alias := 0
		for _, item := range invoice.Aliases {
			if aliasHits(narration, item) {
				alias = 120
			}
		}
		customer := name
		if alias > customer {
			customer = alias
			signals["alias"] = alias
		} else if name > 0 {
			signals["customer"] = name
		}
		switch {
		case payment.Unallocated == invoice.Outstanding:
			signals["amount_equal"] = 250
		case payment.Unallocated > 0 && payment.Unallocated < invoice.Outstanding:
			signals["amount_partial"] = 80
		case payment.Unallocated > invoice.Outstanding && reference:
			signals["amount_over"] = 40
		}
		if dateWindow(payment.PostedOn, invoice) {
			signals["date"] = 50
		}
		if daysBefore(payment.PostedOn, invoice.IssueDate) > 5 {
			signals["early"] = -40
		}
		for _, other := range open {
			if other.CustomerID == invoice.CustomerID {
				continue
			}
			if nameScore(narration, other.CustomerName) >= 120 {
				signals["other_customer"] = -200
				conflicts = append(conflicts, other.CustomerName)
				break
			}
		}
		total := 0
		for _, points := range signals {
			total += points
		}
		total = clamp(total)
		if total < 200 && !reference {
			continue
		}
		proposed := payment.Unallocated
		if proposed > invoice.Outstanding {
			proposed = invoice.Outstanding
		}
		scored = append(scored, Candidate{
			Invoice: invoice, Score: total, ProposedAmount: proposed, Signals: signals, Conflicts: conflicts,
		})
	}
	sort.Slice(scored, func(i, j int) bool {
		if scored[i].Score != scored[j].Score {
			return scored[i].Score > scored[j].Score
		}
		return scored[i].Invoice.Number < scored[j].Invoice.Number
	})
	return scored
}

func strict(payment Payment, candidate Candidate) bool {
	if payment.Currency != candidate.Invoice.Currency || candidate.Signals["reference"] != 400 {
		return false
	}
	if payment.Unallocated != candidate.Invoice.Outstanding {
		return false
	}
	if len(candidate.Conflicts) > 0 {
		return false
	}
	if daysBefore(payment.PostedOn, candidate.Invoice.IssueDate) > 2 {
		return false
	}
	return true
}

func tied(scored []Candidate) bool {
	return len(scored) >= 2 && scored[0].Score == scored[1].Score
}

func nameScore(narration, customer string) int {
	want := words(customer)
	if len(want) == 0 {
		return 0
	}
	have := map[string]bool{}
	for _, word := range words(narration) {
		have[word] = true
	}
	hit := 0
	for _, word := range want {
		if have[word] {
			hit++
		}
	}
	return hit * 150 / len(want)
}

func aliasHits(narration, alias string) bool {
	alias = Normalize(alias)
	if alias == "" {
		return false
	}
	return strings.Contains(narration, alias) || nameScore(narration, alias) == 150
}

func words(value string) []string {
	parts := strings.Fields(Normalize(value))
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if part == "-" {
			continue
		}
		out = append(out, part)
	}
	return out
}

func dateWindow(posted time.Time, invoice Invoice) bool {
	if posted.Before(invoice.IssueDate) {
		return false
	}
	due := invoice.DueDate
	if due.IsZero() {
		due = invoice.IssueDate
	}
	return !posted.After(due.AddDate(0, 0, 120))
}

func daysBefore(posted, issued time.Time) int {
	if !posted.Before(issued) {
		return 0
	}
	return int(issued.Sub(posted).Hours() / 24)
}

func numbers(invoices []Invoice) []string {
	out := make([]string, len(invoices))
	for i, invoice := range invoices {
		out[i] = invoice.Number
	}
	return out
}

func clamp(score int) int {
	if score < 0 {
		return 0
	}
	if score > 1000 {
		return 1000
	}
	return score
}
