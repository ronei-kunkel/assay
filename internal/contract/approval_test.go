package contract_test

import (
	"testing"

	"github.com/ronei-kunkel/assay/internal/contract"
)

// assay:obligation M2-O3
func TestDecisionAnswerInvalidatesApproval(t *testing.T) {
	c := approved()
	c.Decisions = []contract.Decision{{
		ID: "D1", Question: "does a retry after a timeout count twice?",
		Options: []string{"yes", "no"}, Chosen: "no",
	}}
	if c.ApprovalIsCurrent() {
		t.Fatal("adding an answered decision must change the semantic content")
	}
	if rep := validate(c); !hasCode(rep, "E_APPROVAL_STALE") {
		t.Fatalf("expected E_APPROVAL_STALE, got %+v", rep.Findings)
	}
}

func TestDecisionProvenanceDoesNotAffectDigest(t *testing.T) {
	c := approved()
	c.Decisions = []contract.Decision{{
		ID: "D1", Question: "q?", Options: []string{"a", "b"}, Chosen: "a",
	}}
	before := contract.SemanticDigest(c)

	c.Decisions[0].AnsweredBy = "ronei"
	c.Decisions[0].AnsweredAt = "2026-01-02T00:00:00Z"
	c.Decisions[0].RaisedBy = "ai"
	c.Decisions[0].RaisedAt = "2026-01-01T00:00:00Z"
	if after := contract.SemanticDigest(c); after != before {
		t.Fatal("provenance timestamps must not be part of the semantic digest")
	}
}

// assay:obligation M2-O8
func TestRubberStampWarning(t *testing.T) {
	opts := contract.Options{ReviewSecondsPerItem: 10, ReviewFloorSeconds: 30}

	c := approved() // attested at 00:00:00, signed at 00:00:05
	if rep := contract.Validate(c, "x", opts); !hasCode(rep, "W_RUBBER_STAMP") {
		t.Fatalf("a 5s review window was not flagged: %+v", rep.Findings)
	}

	c.Approval.Human.At = "2026-01-01T00:10:00Z"
	if rep := contract.Validate(c, "x", opts); hasCode(rep, "W_RUBBER_STAMP") {
		t.Fatalf("a 10min review window was flagged: %+v", rep.Findings)
	}

	// Disabled by configuration.
	opts.ReviewSecondsPerItem = 0
	c.Approval.Human.At = "2026-01-01T00:00:00Z"
	if rep := contract.Validate(c, "x", opts); hasCode(rep, "W_RUBBER_STAMP") {
		t.Fatal("the heuristic was not disabled by a zero threshold")
	}
}

func TestMustInvariantMustBeAffirmed(t *testing.T) {
	c := approved()
	c.Invariants = append(c.Invariants, contract.Invariant{
		ID: "I2", Criticality: contract.CriticalityMust, Statement: "s2",
	})
	c.Obligations = append(c.Obligations, contract.Obligation{
		ID: "O2", Invariant: "I2", Level: contract.LevelUnit, Scenario: "sc2",
	})
	c.Approval.Human.Digest = contract.SemanticDigest(c)

	rep := validate(c)
	if !hasCode(rep, "E_MUST_NOT_AFFIRMED") {
		t.Fatalf("expected E_MUST_NOT_AFFIRMED, got %+v", rep.Findings)
	}
}

// assay:obligation M5-O7
func TestWaiverRequiresReason(t *testing.T) {
	c := base()
	c.Waivers = []contract.Waiver{{ID: "W1", Location: "pkg/p.go:7", By: "ronei"}}
	rep := validate(c)
	if !hasCode(rep, "E_WAIVER_REASON_EMPTY") {
		t.Fatalf("a waiver without a reason was accepted: %+v", rep.Findings)
	}

	c.Waivers[0].Reason = "equivalent: guarded by an earlier check"
	if rep := validate(c); hasCode(rep, "E_WAIVER_REASON_EMPTY") {
		t.Fatalf("a justified waiver was rejected: %+v", rep.Findings)
	}

	// Waiving evidence is a judgement, so it must cost the signature.
	approved := approved()
	approved.Waivers = []contract.Waiver{{
		ID: "W1", Location: "pkg/p.go:7", Reason: "equivalent", By: "ronei",
	}}
	if approved.ApprovalIsCurrent() {
		t.Fatal("adding a waiver did not invalidate the approval")
	}
}
