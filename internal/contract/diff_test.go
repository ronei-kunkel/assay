package contract_test

import (
	"strings"
	"testing"

	"github.com/ronei-kunkel/assay/internal/contract"
)

// assay:obligation M1-O7
func TestDiffObligationChanges(t *testing.T) {
	b := base()
	h := base()
	h.Obligations[0].Level = contract.LevelContract
	h.Invariants = append(h.Invariants, contract.Invariant{
		ID: "I2", Criticality: contract.CriticalityMust, Statement: "s2",
	})
	h.Obligations = append(h.Obligations, contract.Obligation{
		ID: "O2", Invariant: "I2", Level: contract.LevelIntegration, Scenario: "sc2",
	})

	d := contract.Compute(b, h, "HEAD")
	if d.Empty() {
		t.Fatal("delta is empty but obligations changed")
	}
	if len(d.Obligations.Changed) != 1 || d.Obligations.Changed[0].ID != "O1" {
		t.Fatalf("expected O1 changed, got %+v", d.Obligations.Changed)
	}
	if len(d.Obligations.Changed[0].Fields) != 1 || d.Obligations.Changed[0].Fields[0].Field != "level" {
		t.Fatalf("expected a level change, got %+v", d.Obligations.Changed[0].Fields)
	}
	if len(d.Invariants.Added) != 1 || d.Invariants.Added[0].ID != "I2" {
		t.Fatalf("expected I2 added, got %+v", d.Invariants.Added)
	}
	if len(d.Obligations.Added) != 1 || d.Obligations.Added[0].ID != "O2" {
		t.Fatalf("expected O2 added, got %+v", d.Obligations.Added)
	}

	md := d.Markdown()
	for _, want := range []string{"Declarative delta", "O1", "O2", "I2", "unit", "contract"} {
		if !strings.Contains(md, want) {
			t.Fatalf("markdown delta is missing %q:\n%s", want, md)
		}
	}
}

func TestDiffIdenticalIsEmpty(t *testing.T) {
	d := contract.Compute(base(), base(), "HEAD")
	if !d.Empty() {
		t.Fatalf("identical contracts produced a delta: %+v", d)
	}
	if got := strings.TrimSpace(d.Markdown()); !strings.Contains(got, "No declarative change") {
		t.Fatalf("unexpected empty-delta markdown: %q", got)
	}
}

func TestDiffNewContract(t *testing.T) {
	d := contract.Compute(&contract.Contract{}, base(), "HEAD~1")
	if d.Empty() {
		t.Fatal("a new contract must produce a delta")
	}
	if d.State != nil {
		t.Fatal("an absent base state must not be reported as a state change")
	}
	if len(d.Invariants.Added) != 1 || len(d.Obligations.Added) != 1 {
		t.Fatalf("new contract delta is incomplete: %+v", d)
	}
}

func TestDiffInvalidatesApproval(t *testing.T) {
	h := base()
	h.Approval = &contract.Approval{
		Human: &contract.HumanApproval{
			Actor:    "ronei",
			At:       "2026-01-01T00:00:00Z",
			Affirmed: []string{"I1"},
			Digest:   "sha256:" + strings.Repeat("0", 64),
		},
	}
	d := contract.Compute(base(), h, "HEAD")
	if !d.ApprovalInvalidated {
		t.Fatal("a stale approval digest must be reported")
	}
	if !strings.Contains(d.Markdown(), "Human approval invalidated") {
		t.Fatalf("markdown does not warn about the invalidated approval:\n%s", d.Markdown())
	}
}
