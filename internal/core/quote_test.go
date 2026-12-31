package core

import "testing"

func TestQuoteIniPath(t *testing.T) {
	for path, want := range map[string]string{
		`C:\Users\RUNNER~1\a (b) & c`: `'C:\Users\RUNNER~1\a (b) & c'`,
		`/home/o'neil/${x}`:           `"/home/o'neil/${x}"`,
	} {
		if got := QuoteIniPath(path); got != want {
			t.Errorf("%s: got %s, want %s", path, got, want)
		}
	}
}
