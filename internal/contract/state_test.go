package contract_test

import (
	"testing"

	"github.com/ronei-kunkel/assay/internal/contract"
)

// approved returns a contract that has been attested and signed, with a digest
// bound to its current semantic content.
func approved() *contract.Contract {
	c := base()
	c.State = contract.StateApproved
	c.Approval = &contract.Approval{
		AI: &contract.AIAttestation{
			Actor: "ai/model@rev",
			At:    "2026-01-01T00:00:00Z",
		},
		Human: &contract.HumanApproval{
			Actor:    "ronei",
			At:       "2026-01-01T00:00:05Z",
			Affirmed: []string{"I1"},
		},
	}
	c.Approval.Human.Digest = contract.SemanticDigest(c)
	return c
}

// assay:obligation M2-O4
func TestAdvanceRequiresApproval(t *testing.T) {
	c := base()
	c.State = contract.StateInReview
	c.Approval = &contract.Approval{AI: &contract.AIAttestation{Actor: "ai", At: "2026-01-01T00:00:00Z"}}

	if err := contract.Advance(c, contract.StateApproved); err == nil {
		t.Fatal("advanced to approved without a human signature")
	}
	if c.State != contract.StateInReview {
		t.Fatalf("a refused transition must not change state, got %s", c.State)
	}

	// A stale signature is not a signature.
	c.Approval.Human = &contract.HumanApproval{Actor: "h", At: "2026-01-01T00:00:01Z", Affirmed: []string{"I1"}, Digest: "sha256:dead"}
	if err := contract.Advance(c, contract.StateApproved); err == nil {
		t.Fatal("advanced with a stale digest")
	}
}

// assay:obligation M2-O5
func TestReopenRevokesApproval(t *testing.T) {
	c := approved()
	if err := contract.Advance(c, contract.StateInReview); err != nil {
		t.Fatalf("reopen: %v", err)
	}
	if c.Approval == nil || c.Approval.Human != nil {
		t.Fatal("reopening must revoke the human signature")
	}
	if c.Approval.AI == nil {
		t.Fatal("reopening must keep the machine attestation")
	}
	if c.ApprovalIsCurrent() {
		t.Fatal("a reopened contract must not report a current approval")
	}
}

// assay:obligation M2-O6
func TestAdvanceToVerifiedRequiresEvidence(t *testing.T) {
	c := approved()
	if err := contract.Advance(c, contract.StateImplementing); err != nil {
		t.Fatalf("implementing: %v", err)
	}
	if err := contract.Advance(c, contract.StateVerified); err == nil {
		t.Fatal("reached verified with no evidence bundle")
	}
	c.Verification.Evidence = &contract.Evidence{Digest: "sha256:" + "0"}
	if err := contract.Advance(c, contract.StateVerified); err == nil {
		t.Fatal("reached verified with evidence but no passing verdict")
	}
	c.Verification.Verdict = contract.VerdictPass
	if err := contract.Advance(c, contract.StateVerified); err != nil {
		t.Fatalf("verified with evidence and a passing verdict: %v", err)
	}
}

func TestTransitionGraph(t *testing.T) {
	allowed := [][2]contract.State{
		{contract.StateDraft, contract.StateInReview},
		{contract.StateInReview, contract.StateApproved},
		{contract.StateApproved, contract.StateImplementing},
		{contract.StateImplementing, contract.StateVerified},
		{contract.StateVerified, contract.StateReconciled},
		{contract.StateReconciled, contract.StateMerged},
		{contract.StateApproved, contract.StateInReview},
	}
	for _, p := range allowed {
		if !contract.CanTransition(p[0], p[1]) {
			t.Fatalf("%s → %s must be allowed", p[0], p[1])
		}
	}

	refused := [][2]contract.State{
		{contract.StateDraft, contract.StateApproved},
		{contract.StateDraft, contract.StateMerged},
		{contract.StateInReview, contract.StateImplementing},
		{contract.StateMerged, contract.StateInReview},
		{contract.StateAbandoned, contract.StateDraft},
	}
	for _, p := range refused {
		if contract.CanTransition(p[0], p[1]) {
			t.Fatalf("%s → %s must be refused", p[0], p[1])
		}
	}
}

func TestCannotAbandonByAccident(t *testing.T) {
	c := base()
	if err := contract.Advance(c, contract.StateMerged); err == nil {
		t.Fatal("merged from draft")
	}
	if err := contract.Advance(c, contract.StateDraft); err == nil {
		t.Fatal("re-entered the current state")
	}
}
