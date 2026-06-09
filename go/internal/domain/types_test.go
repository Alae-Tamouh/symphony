package domain

import "testing"

func TestAttemptKey(t *testing.T) {
	if !(AttemptKey{"x", 1, 0}).Valid() || (AttemptKey{}).Valid() {
		t.Fatal("validation")
	}
}
