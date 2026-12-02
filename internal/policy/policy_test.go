package policy_test

import (
	"testing"

	"github.com/ronei-kunkel/assay/internal/contract"
	"github.com/ronei-kunkel/assay/internal/evidence"
	"github.com/ronei-kunkel/assay/internal/mutation"
	"github.com/ronei-kunkel/assay/internal/policy"
)

func ptr(v float64) *float64 { return &v }

// approvedContract builds a contract whose approval matches its content, so the
// policy tests fail only for the reason each test is about.
func approvedContract() *contract.Contract {
	c := &contract.Contract{
		APIVersion: contract.APIVersion,
		Kind:       contract.Kind,
		ID:         "chg-test",
		Title:      "policy test",
		State:      contract.StateApproved,
		Risk:       contract.Risk{Tier: contract.TierHigh},
		Intent: contract.Intent{
			Problem:          "p",
			ExpectedBehavior: []string{"b"},
			NonGoals:         []string{"n"},
		},
		Invariants: []contract.Invariant{
			{ID: "I1", Criticality: contract.CriticalityMust, Statement: "s"},
		},
		Obligations: []contract.Obligation{
			{ID: "O1", Invariant: "I1", Level: contract.LevelUnit, Scenario: "sc"},
		},
		Approval: &contract.Approval{
			AI: &contract.AIAttestation{Actor: "ai", At: "2026-01-01T00:00:00Z"},
			Human: &contract.HumanApproval{
				Actor: "ronei", At: "2026-01-01T00:10:00Z", Affirmed: []string{"I1"},
			},
		},
	}
	c.Approval.Human.Digest = contract.SemanticDigest(c)
	return c
}

func passingBundle() *evidence.Bundle {
	return &evidence.Bundle{
		Contract:  evidence.ContractRef{ID: "chg-test"},
		Tests:     evidence.Tests{Passed: true},
		Coverage:  evidence.CoverageSummary{ChangedLines: 1},
		Selection: nil,
	}
}

func hasCode(findings []policy.Finding, code string) bool {
	for _, f := range findings {
		if f.Code == code {
			return true
		}
	}
	return false
}

// assay:obligation M5-O4
func TestPolicyMutationThreshold(t *testing.T) {
	c := approvedContract()
	b := passingBundle()

	// 2 killed, 1 survived, 3 invalid: the invalid ones measured nothing and
	// must not enter the score.
	b.Mutation = mutation.NewReport([]mutation.Result{
		{Outcome: mutation.Killed},
		{Outcome: mutation.Killed},
		{Outcome: mutation.Survived},
		{Outcome: mutation.Invalid},
		{Outcome: mutation.Invalid},
		{Outcome: mutation.Invalid},
	})
	if b.Mutation.Score != 2.0/3.0 {
		t.Fatalf("invalid mutants changed the score: %v", b.Mutation.Score)
	}

	req := policy.Tier{MutationMin: ptr(0.9)}
	findings := policy.Evaluate(req, b, c)
	if !hasCode(findings, "E_MUTATION_SCORE") {
		t.Fatalf("expected E_MUTATION_SCORE, got %+v", findings)
	}
	if policy.Pass(findings) {
		t.Fatal("a failing mutation score passed the policy")
	}

	req.MutationMin = ptr(0.5)
	if findings := policy.Evaluate(req, b, c); !policy.Pass(findings) {
		t.Fatalf("2/3 should pass a 50%% threshold: %+v", findings)
	}

	// A tier that requires mutation and gets none must not pass by silence.
	b.Mutation = nil
	if findings := policy.Evaluate(policy.Tier{MutationMin: ptr(0.5)}, b, c); !hasCode(findings, "E_MUTATION_MISSING") {
		t.Fatalf("missing mutation evidence passed: %+v", findings)
	}
}

// assay:obligation M5-O5
func TestPolicyCoverageThreshold(t *testing.T) {
	c := approvedContract()
	b := passingBundle()
	b.Coverage.ChangedLines = 0.5

	findings := policy.Evaluate(policy.Tier{CoverageMin: ptr(0.8)}, b, c)
	if !hasCode(findings, "E_COVERAGE") {
		t.Fatalf("expected E_COVERAGE, got %+v", findings)
	}

	b.Coverage.ChangedLines = 0.9
	if findings := policy.Evaluate(policy.Tier{CoverageMin: ptr(0.8)}, b, c); !policy.Pass(findings) {
		t.Fatalf("90%% should pass an 80%% threshold: %+v", findings)
	}
}

// assay:obligation M5-O6
func TestPolicyRequiresWaivers(t *testing.T) {
	c := approvedContract()
	b := passingBundle()
	b.Mutation = mutation.NewReport([]mutation.Result{
		{Outcome: mutation.Killed},
		{Mutant: mutation.Mutant{File: "pkg/p.go", Line: 7, Operator: "* → /"}, Outcome: mutation.Survived},
	})
	req := policy.Tier{RequireWaivers: true}

	findings := policy.Evaluate(req, b, c)
	if !hasCode(findings, "E_UNWAIVED_SURVIVOR") {
		t.Fatalf("an unwaived survivor passed: %+v", findings)
	}

	c.Waivers = []contract.Waiver{{
		ID: "W1", Location: "pkg/p.go:7", Reason: "equivalent: guarded upstream", By: "ronei",
	}}
	// Accepting a survivor is semantic content, so the signature must be
	// renewed for the contract to be considered approved again.
	c.Approval.Human.Digest = contract.SemanticDigest(c)

	if findings := policy.Evaluate(req, b, c); !policy.Pass(findings) {
		t.Fatalf("a waived survivor still blocked: %+v", findings)
	}

	// A waiver that no longer matches a survivor is visible, not silent.
	c.Waivers = append(c.Waivers, contract.Waiver{
		ID: "W2", Location: "pkg/other.go:1", Reason: "stale", By: "ronei",
	})
	c.Approval.Human.Digest = contract.SemanticDigest(c)
	if findings := policy.Evaluate(req, b, c); !hasCode(findings, "W_UNUSED_WAIVER") {
		t.Fatalf("a dead waiver was not reported: %+v", findings)
	}
}
