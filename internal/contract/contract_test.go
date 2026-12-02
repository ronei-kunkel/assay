package contract_test

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/ronei-kunkel/assay/internal/contract"
)

// base returns a contract that passes validation with zero findings. Tests
// mutate one field at a time so each assertion isolates a single rule.
func base() *contract.Contract {
	return &contract.Contract{
		APIVersion: contract.APIVersion,
		Kind:       contract.Kind,
		ID:         "chg-test",
		Title:      "test contract",
		State:      contract.StateDraft,
		Risk:       contract.Risk{Tier: contract.TierLow},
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
	}
}

func validate(c *contract.Contract) *contract.Report {
	return contract.Validate(c, "changes/"+c.ID+".yaml", contract.Options{})
}

func hasCode(rep *contract.Report, code string) bool {
	for _, f := range rep.Findings {
		if f.Code == code {
			return true
		}
	}
	return false
}

// assay:obligation M1-O1
func TestDecodeRejectsUnknownField(t *testing.T) {
	const doc = `apiVersion: assay.dev/v1alpha1
kind: ChangeContract
id: chg-test
title: t
state: draft
risk:
  tier: low
intent:
  problem: p
  expected_behavior: [b]
invariants:
  - id: I1
    criticality: must
    statement: s
obligations:
  - id: O1
    invariant: I1
    level: unit
    scenario: sc
bogus: 1
`
	_, err := contract.Decode([]byte(doc))
	if err == nil {
		t.Fatal("strict decode accepted an unknown field")
	}
	if !strings.Contains(err.Error(), "bogus") {
		t.Fatalf("error does not name the offending field: %v", err)
	}
}

// assay:obligation M1-O2
func TestValidateStructuralViolations(t *testing.T) {
	if rep := validate(base()); !rep.OK(true) {
		t.Fatalf("base contract is not clean: %+v", rep.Findings)
	}

	cases := []struct {
		name   string
		mutate func(*contract.Contract)
		code   string
	}{
		{"empty id", func(c *contract.Contract) { c.ID = "" }, "E_ID_EMPTY"},
		{"bad id", func(c *contract.Contract) { c.ID = "Not Kebab" }, "E_ID_FORMAT"},
		{"bad state", func(c *contract.Contract) { c.State = "made_up" }, "E_STATE"},
		{"bad tier", func(c *contract.Contract) { c.Risk.Tier = "ultra" }, "E_TIER"},
		{"no problem", func(c *contract.Contract) { c.Intent.Problem = "" }, "E_PROBLEM_EMPTY"},
		{"no behavior", func(c *contract.Contract) { c.Intent.ExpectedBehavior = nil }, "E_BEHAVIOR_EMPTY"},
		{"no invariants", func(c *contract.Contract) { c.Invariants = nil }, "E_INVARIANTS_EMPTY"},
		{"no obligations", func(c *contract.Contract) { c.Obligations = nil }, "E_OBLIGATIONS_EMPTY"},
		{"placeholder", func(c *contract.Contract) { c.Invariants[0].Statement = "TODO: later" }, "E_PLACEHOLDER"},
		{"duplicate invariant", func(c *contract.Contract) {
			c.Invariants = append(c.Invariants, c.Invariants[0])
		}, "E_INVARIANT_ID_DUP"},
		{"must without obligation", func(c *contract.Contract) {
			c.Invariants = append(c.Invariants, contract.Invariant{ID: "I2", Criticality: contract.CriticalityMust, Statement: "s2"})
		}, "E_MUST_WITHOUT_OBLIGATION"},
		{"unknown invariant ref", func(c *contract.Contract) { c.Obligations[0].Invariant = "I9" }, "E_OBLIGATION_INVARIANT_UNKNOWN"},
		{"bad level", func(c *contract.Contract) { c.Obligations[0].Level = "vibes" }, "E_LEVEL"},
		{"unanswered decision on approval", func(c *contract.Contract) {
			c.State = contract.StateApproved
			c.Decisions = []contract.Decision{{ID: "D1", Question: "q?"}}
			c.Approval = &contract.Approval{
				AI:    &contract.AIAttestation{Actor: "ai", At: "now"},
				Human: &contract.HumanApproval{Actor: "h", At: "now", Affirmed: []string{"I1"}, Digest: "sha256:" + strings.Repeat("0", 64)},
			}
		}, "E_DECISION_UNANSWERED"},
		{"missing human approval", func(c *contract.Contract) {
			c.State = contract.StateApproved
			c.Approval = &contract.Approval{AI: &contract.AIAttestation{Actor: "ai", At: "now"}}
		}, "E_HUMAN_APPROVAL_MISSING"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := base()
			tc.mutate(c)
			rep := validate(c)
			if !hasCode(rep, tc.code) {
				t.Fatalf("expected %s, got %+v", tc.code, rep.Findings)
			}
		})
	}
}

// assay:obligation M1-O3
func TestSemanticDigestScope(t *testing.T) {
	original := contract.SemanticDigest(base())

	t.Run("mechanical fields do not move the digest", func(t *testing.T) {
		c := base()
		c.Obligations[0].Scenario = "a different scenario"
		c.Obligations[0].Level = contract.LevelE2E
		c.Surfaces = contract.Surfaces{APIs: []string{"POST /x"}}
		c.Verification = contract.Verification{Policy: contract.TierHigh}
		if got := contract.SemanticDigest(c); got != original {
			t.Fatalf("digest moved after a mechanical edit: %s != %s", got, original)
		}
	})

	t.Run("reordering does not move the digest", func(t *testing.T) {
		c := base()
		c.Invariants = append(c.Invariants, contract.Invariant{ID: "I0", Criticality: contract.CriticalityShould, Statement: "s0"})
		c.Obligations = append(c.Obligations, contract.Obligation{ID: "O0", Invariant: "I0", Level: contract.LevelUnit, Scenario: "sc0"})
		c.Decisions = []contract.Decision{
			{ID: "D2", Question: "second?", Chosen: "b"},
			{ID: "D1", Question: "first?", Chosen: "a"},
		}
		shuffled := base()
		shuffled.Invariants = []contract.Invariant{c.Invariants[1], c.Invariants[0]}
		shuffled.Decisions = []contract.Decision{c.Decisions[1], c.Decisions[0]}
		if contract.SemanticDigest(c) != contract.SemanticDigest(shuffled) {
			t.Fatal("reordering changed the digest")
		}
	})

	t.Run("semantic fields move the digest", func(t *testing.T) {
		mutators := map[string]func(*contract.Contract){
			"intent":      func(c *contract.Contract) { c.Intent.Problem = "other" },
			"invariant":   func(c *contract.Contract) { c.Invariants[0].Statement = "other" },
			"criticality": func(c *contract.Contract) { c.Invariants[0].Criticality = contract.CriticalityShould },
			"tier":        func(c *contract.Contract) { c.Risk.Tier = contract.TierHigh },
			"title":       func(c *contract.Contract) { c.Title = "other" },
			"decision":    func(c *contract.Contract) { c.Decisions = []contract.Decision{{ID: "D1", Question: "q", Chosen: "a"}} },
			"non-goal":    func(c *contract.Contract) { c.Intent.NonGoals = []string{"x"} },
			"behavior":    func(c *contract.Contract) { c.Intent.ExpectedBehavior = []string{"x"} },
			"rationale":   func(c *contract.Contract) { c.Invariants[0].Rationale = "because" },
		}
		for name, mutate := range mutators {
			c := base()
			mutate(c)
			if contract.SemanticDigest(c) == original {
				t.Fatalf("%s did not move the digest", name)
			}
		}
	})
}

// assay:obligation M1-O4
func TestStaleApprovalRejected(t *testing.T) {
	approved := func() *contract.Contract {
		c := base()
		c.State = contract.StateApproved
		c.Approval = &contract.Approval{
			AI:    &contract.AIAttestation{Actor: "ai/model@rev", At: "2026-01-01T00:00:00Z"},
			Human: &contract.HumanApproval{Actor: "ronei", At: "2026-01-01T00:05:00Z", Affirmed: []string{"I1"}},
		}
		c.Approval.Human.Digest = contract.SemanticDigest(c)
		return c
	}

	c := approved()
	if rep := validate(c); !rep.OK(false) {
		t.Fatalf("freshly approved contract should pass: %+v", rep.Findings)
	}
	if !c.ApprovalIsCurrent() {
		t.Fatal("ApprovalIsCurrent disagrees with Validate")
	}

	// Editing a mechanical field must NOT invalidate the approval.
	c.Obligations[0].Scenario = "refined scenario"
	if rep := validate(c); !rep.OK(false) {
		t.Fatalf("mechanical edit invalidated approval: %+v", rep.Findings)
	}

	// Editing intent MUST invalidate it.
	c.Intent.Problem = "a different problem"
	if c.ApprovalIsCurrent() {
		t.Fatal("semantic edit did not invalidate approval")
	}
	if rep := validate(c); !hasCode(rep, "E_APPROVAL_STALE") {
		t.Fatalf("expected E_APPROVAL_STALE, got %+v", rep.Findings)
	}
}

// assay:obligation M1-O5
func TestObligationWithoutBinding(t *testing.T) {
	opts := contract.Options{
		CheckBindings:           true,
		BindingScannerAvailable: true,
		KnownObligations:        map[string]bool{"O1": true},
	}
	rep := contract.Validate(base(), "changes/chg-test.yaml", opts)
	if !hasCode(rep, "E_OBLIGATION_UNBOUND") {
		t.Fatalf("expected E_OBLIGATION_UNBOUND, got %+v", rep.Findings)
	}

	opts.Bindings = []contract.TestBinding{
		{Obligation: "O1", Test: "pkg.TestX", File: "x_test.go", Line: 1},
	}
	if rep := contract.Validate(base(), "changes/chg-test.yaml", opts); !rep.OK(false) {
		t.Fatalf("bound obligation should pass, got %+v", rep.Findings)
	}
}

// assay:obligation M1-O6
func TestOrphanBinding(t *testing.T) {
	opts := contract.Options{
		CheckBindings:           true,
		BindingScannerAvailable: true,
		KnownObligations:        map[string]bool{"O1": true},
		Bindings: []contract.TestBinding{
			{Obligation: "O1", Test: "pkg.TestX", File: "x_test.go", Line: 1},
			{Obligation: "O99", Test: "pkg.TestGhost", File: "ghost_test.go", Line: 7},
		},
	}
	rep := contract.Validate(base(), "changes/chg-test.yaml", opts)
	if !hasCode(rep, "E_BINDING_ORPHAN") {
		t.Fatalf("expected E_BINDING_ORPHAN, got %+v", rep.Findings)
	}
}

// assay:obligation M1-O9
func TestSchemaAcceptsContracts(t *testing.T) {
	compiler := jsonschema.NewCompiler()
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(contract.SchemaJSON()))
	if err != nil {
		t.Fatalf("schema is not valid JSON: %v", err)
	}
	if err := compiler.AddResource("assay://v1alpha1.json", doc); err != nil {
		t.Fatalf("add schema: %v", err)
	}
	sch, err := compiler.Compile("assay://v1alpha1.json")
	if err != nil {
		t.Fatalf("compile schema: %v", err)
	}

	data, err := json.Marshal(base())
	if err != nil {
		t.Fatal(err)
	}
	inst, err := jsonschema.UnmarshalJSON(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if err := sch.Validate(inst); err != nil {
		t.Fatalf("published schema rejects a valid contract: %v", err)
	}

	// Exercise every optional block, so schema drift is caught here rather than
	// by a user whose editor rejects a field the CLI accepts.
	full := approved()
	full.Decisions = []contract.Decision{{
		ID: "D1", Question: "q?", Options: []string{"a", "b"}, Chosen: "a",
		RaisedBy: "ai", RaisedAt: "2026-01-01T00:00:00Z",
		AnsweredBy: "ronei", AnsweredAt: "2026-01-01T00:01:00Z",
		Consequence: "adds O2",
	}}
	full.Observab = contract.Observability{Metrics: []string{"m"}, Alerts: []string{"a"}, Logs: []string{"l"}}
	full.Rollout = contract.Rollout{Strategy: "canary", Rollback: "flag off"}
	full.Waivers = []contract.Waiver{{
		ID: "W1", Location: "money/money.go:42", Reason: "equivalent: guarded upstream", By: "ronei",
		At: "2026-01-01T00:00:00Z",
	}}
	full.Verification = contract.Verification{
		Policy:   contract.TierHigh,
		Verdict:  contract.VerdictPass,
		Coverage: &contract.Coverage{ChangedLines: 0.9, Source: "go test -coverprofile"},
		Mutation: &contract.Mutation{Scope: "changed_lines", Score: 0.9, Killed: 9, Survived: 1, Justified: 1, Untested: 0, Comparator: ">="},
		Checks:   []contract.Check{{Name: "go vet", Status: "pass", Findings: 0, Detail: "ok"}},
		Evidence: &contract.Evidence{Bundle: "b.json", Digest: "sha256:0", Tree: "sha256:0", At: "2026-01-01T00:00:00Z"},
	}
	data, _ = json.Marshal(full)
	inst, _ = jsonschema.UnmarshalJSON(bytes.NewReader(data))
	if err := sch.Validate(inst); err != nil {
		t.Fatalf("published schema rejects a fully populated contract: %v", err)
	}

	// The schema must also reject the things the Go validator rejects at the
	// structural level, so editors give the same signal as the CLI.
	broken := base()
	broken.Risk.Tier = "ultra"
	data, _ = json.Marshal(broken)
	inst, _ = jsonschema.UnmarshalJSON(bytes.NewReader(data))
	if err := sch.Validate(inst); err == nil {
		t.Fatal("schema accepted an invalid tier")
	}
}
