package matching

import "github.com/google/uuid"

const maxAssignment = 12

// Assign resolves payments that are each ready to settle the same invoice.
// Each ready suggestion has one full match, so the solver picks at most one
// payment per invoice. Equal scores stay in review. More than 12 competing
// payments stay in review. Nothing is posted.
func Assign(batch []Suggestion) []Suggestion {
	type edge struct {
		index   int
		invoice uuid.UUID
		score   int
	}
	var edges []edge
	for i, suggestion := range batch {
		if suggestion.Action != "ready_to_confirm" || suggestion.ReversalOf != nil || len(suggestion.Candidates) != 1 {
			continue
		}
		edges = append(edges, edge{i, suggestion.Candidates[0].Invoice.ID, suggestion.Score})
	}
	byInvoice := map[uuid.UUID][]edge{}
	for _, edge := range edges {
		byInvoice[edge.invoice] = append(byInvoice[edge.invoice], edge)
	}
	var competing []edge
	invoices := []uuid.UUID{}
	for invoice, group := range byInvoice {
		if len(group) < 2 {
			continue
		}
		invoices = append(invoices, invoice)
		competing = append(competing, group...)
	}
	if len(competing) == 0 {
		return batch
	}
	if len(competing) > maxAssignment || len(invoices) > maxAssignment {
		for _, edge := range competing {
			demote(&batch[edge.index], "Too many payments compete for these invoices, so none is selected.")
		}
		return batch
	}
	profit := make([][]int, len(competing))
	for i := range profit {
		profit[i] = make([]int, len(invoices))
		for j, invoice := range invoices {
			if competing[i].invoice == invoice {
				profit[i][j] = competing[i].score
			}
		}
	}
	choice := solveMax(profit)
	winners := map[int]bool{}
	for row, col := range choice {
		if col < 0 || col >= len(invoices) || profit[row][col] == 0 {
			continue
		}
		tied := false
		for other := range competing {
			if other != row && profit[other][col] == profit[row][col] {
				tied = true
			}
		}
		if tied {
			continue
		}
		winners[competing[row].index] = true
	}
	for _, edge := range competing {
		if winners[edge.index] {
			continue
		}
		demote(&batch[edge.index], "Another payment matches this invoice as well, so this one waits for a person.")
	}
	return batch
}

func demote(suggestion *Suggestion, reason string) {
	suggestion.Action = "review"
	if suggestion.Evidence == nil {
		suggestion.Evidence = map[string]any{}
	}
	suggestion.Evidence["assignment"] = "held"
	suggestion.Evidence["reason"] = reason
}

func solveMax(profit [][]int) []int {
	n := len(profit)
	if n == 0 {
		return nil
	}
	maxV := 0
	for _, row := range profit {
		for _, value := range row {
			if value > maxV {
				maxV = value
			}
		}
	}
	cost := make([][]int, n)
	for i, row := range profit {
		cost[i] = make([]int, n)
		for j := 0; j < n && j < len(row); j++ {
			cost[i][j] = maxV - row[j]
		}
		for j := len(row); j < n; j++ {
			cost[i][j] = maxV
		}
	}
	return hungarianMin(cost)
}

// hungarianMin assigns each row to one column and returns the column for each row.
func hungarianMin(a [][]int) []int {
	n := len(a)
	u := make([]int, n+1)
	v := make([]int, n+1)
	p := make([]int, n+1)
	way := make([]int, n+1)
	const big = int(1 << 30)
	for i := 1; i <= n; i++ {
		p[0] = i
		j0 := 0
		minv := make([]int, n+1)
		used := make([]bool, n+1)
		for j := range minv {
			minv[j] = big
		}
		for {
			used[j0] = true
			i0 := p[j0]
			delta := big
			j1 := 0
			for j := 1; j <= n; j++ {
				if used[j] {
					continue
				}
				cur := a[i0-1][j-1] - u[i0] - v[j]
				if cur < minv[j] {
					minv[j] = cur
					way[j] = j0
				}
				if minv[j] < delta {
					delta = minv[j]
					j1 = j
				}
			}
			for j := 0; j <= n; j++ {
				if used[j] {
					u[p[j]] += delta
					v[j] -= delta
				} else {
					minv[j] -= delta
				}
			}
			j0 = j1
			if p[j0] == 0 {
				break
			}
		}
		for {
			j1 := way[j0]
			p[j0] = p[j1]
			j0 = j1
			if j0 == 0 {
				break
			}
		}
	}
	assign := make([]int, n)
	for i := range assign {
		assign[i] = -1
	}
	for j := 1; j <= n; j++ {
		if p[j] > 0 {
			assign[p[j]-1] = j - 1
		}
	}
	return assign
}
