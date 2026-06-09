package tracker

import (
	"github.com/openai/symphony/go/internal/domain"
	"testing"
)

func TestLabels(t *testing.T) {
	i := domain.Issue{Labels: []domain.Label{{Name: " Ready "}}}
	if !HasLabels(i, []string{"ready"}) {
		t.Fatal("label should match")
	}
}
