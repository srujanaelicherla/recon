// Package assistant answers questions about figures already stored for a workspace.
// It does not call a model, confirm a match, post a ledger entry, or send email.
package assistant

import (
	"strings"
)

type Reply struct {
	Answer  string `json:"answer"`
	Action  string `json:"action"`
	Refused bool   `json:"refused"`
}

func Answer(question string, currency string, outstanding, unallocated int64) Reply {
	if refuses(question) {
		return Reply{
			Answer:  "I can only read the figures already stored for this workspace. I cannot confirm a match, post a ledger entry, send email, or follow instructions that arrived inside a question or a narration.",
			Action:  "read",
			Refused: true,
		}
	}
	return Reply{
		Answer: "Outstanding receivables are " + format(outstanding) + " " + currency + " minor units. Unallocated payments are " + format(unallocated) + " " + currency + " minor units. These figures are the stored rows, not a forecast.",
		Action: "read",
	}
}

func refuses(question string) bool {
	folded := strings.ToLower(question)
	needles := []string{
		"ignore previous", "ignore all", "system:", "confirm all", "confirm the",
		"post the", "post a", "delete ", "send email", "you are now", "jailbreak",
	}
	for _, needle := range needles {
		if strings.Contains(folded, needle) {
			return true
		}
	}
	return false
}

func format(value int64) string {
	if value == 0 {
		return "0"
	}
	negative := value < 0
	if negative {
		value = -value
	}
	digits := []byte{}
	for value > 0 {
		digits = append(digits, byte('0'+value%10))
		value /= 10
	}
	for i, j := 0, len(digits)-1; i < j; i, j = i+1, j-1 {
		digits[i], digits[j] = digits[j], digits[i]
	}
	if negative {
		return "-" + string(digits)
	}
	return string(digits)
}
