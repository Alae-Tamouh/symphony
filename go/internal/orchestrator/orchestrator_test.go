package orchestrator

import (
	"github.com/openai/symphony/go/internal/domain"
	"testing"
	"time"
)

func TestSortAndBackoff(t *testing.T) {
	p1, p2 := 1, 2
	xs := []domain.Issue{{ID: "2", Identifier: "B", Priority: &p2}, {ID: "1", Identifier: "A", Priority: &p1}}
	Sort(xs)
	if xs[0].ID != "1" {
		t.Fatal(xs)
	}
	if Backoff(10, 50*time.Second) != 50*time.Second {
		t.Fatal()
	}
}
