package eval

import (
	"testing"
	"time"
)

func TestSyntheticHarness(t *testing.T) {
	batches := Dataset()
	methods := []string{"reference-only", "amount-date", "match-v1", "match-v1+assignment"}
	for _, method := range methods {
		started := time.Now()
		metrics := Score(method, batches)
		elapsed := time.Since(started)
		t.Logf("%s precision=%.3f recall=%.3f f1=%.3f fp=%d review=%.3f elapsed=%s hash=%s",
			metrics.Method, metrics.Precision, metrics.Recall, metrics.F1, metrics.FalsePositiveConfirms, metrics.ReviewShare, elapsed, DatasetHash())
		if metrics.FalsePositiveConfirms < 0 {
			t.Fatal(metrics)
		}
	}
	assigned := Score("match-v1+assignment", batches)
	plain := Score("match-v1", batches)
	if assigned.FalsePositiveConfirms > plain.FalsePositiveConfirms {
		t.Fatalf("assignment added false confirms: %+v vs %+v", assigned, plain)
	}
	exact := Score("match-v1", batches[:1])
	if exact.Precision != 1 || exact.Recall != 1 || exact.FalsePositiveConfirms != 0 {
		t.Fatalf("exact case = %+v", exact)
	}
}
