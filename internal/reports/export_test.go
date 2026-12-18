package reports

import "testing"

func TestSafeCellNeutralizesFormulas(t *testing.T) {
	cases := map[string]string{
		"=1+1":     "'=1+1",
		"+cmd":     "'+cmd",
		"-10":      "'-10",
		"@sum":     "'@sum",
		"  =1+1":   "'  =1+1",
		"INV-1042": "INV-1042",
		"":         "",
	}
	for in, want := range cases {
		if got := SafeCell(in); got != want {
			t.Fatalf("SafeCell(%q) = %q, want %q", in, got, want)
		}
	}
}
