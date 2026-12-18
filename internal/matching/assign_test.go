package matching

import (
	"testing"

	"github.com/google/uuid"
)

func TestHungarianPrefersTheHigherTotal(t *testing.T) {
	choice := solveMax([][]int{{5, 1}, {4, 3}})
	if choice[0] != 0 || choice[1] != 1 {
		t.Fatalf("assignment = %v, want [0 1]", choice)
	}
}

func TestAssignKeepsTheStrongerPayment(t *testing.T) {
	invoice := uuid.New()
	strong := ready(invoice, 900)
	weak := ready(invoice, 700)
	out := Assign([]Suggestion{weak, strong})
	if out[0].Action != "review" || out[1].Action != "ready_to_confirm" {
		t.Fatalf("actions = %s %s", out[0].Action, out[1].Action)
	}
}

func TestAssignRefusesATie(t *testing.T) {
	invoice := uuid.New()
	out := Assign([]Suggestion{ready(invoice, 800), ready(invoice, 800)})
	if out[0].Action != "review" || out[1].Action != "review" {
		t.Fatalf("tie actions = %s %s", out[0].Action, out[1].Action)
	}
}

func TestAssignCapsTheConflict(t *testing.T) {
	invoice := uuid.New()
	batch := make([]Suggestion, 13)
	for i := range batch {
		batch[i] = ready(invoice, 500+i)
	}
	out := Assign(batch)
	for i, suggestion := range out {
		if suggestion.Action != "review" {
			t.Fatalf("suggestion %d action = %s", i, suggestion.Action)
		}
	}
}

func ready(invoice uuid.UUID, score int) Suggestion {
	return Suggestion{
		Action: "ready_to_confirm",
		Score:  score,
		Candidates: []Candidate{{
			Invoice:         Invoice{ID: invoice, Number: "INV-1"},
			Score:           score,
			ProposedAmount:  100,
		}},
		Evidence: map[string]any{"reason": "unique"},
	}
}
