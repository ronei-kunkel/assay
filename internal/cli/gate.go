package cli

import (
	"encoding/json"
	"flag"
	"fmt"
	"path/filepath"

	"github.com/ronei-kunkel/assay/internal/contract"
	"github.com/ronei-kunkel/assay/internal/evidence"
	"github.com/ronei-kunkel/assay/internal/policy"
)

type gateResult struct {
	Contract string           `json:"contract"`
	State    string           `json:"state"`
	Verdict  string           `json:"verdict"`
	Findings []policy.Finding `json:"findings,omitempty"`
}

func (a *app) cmdGate(args []string) int {
	fs := flag.NewFlagSet("gate", flag.ContinueOnError)
	fs.SetOutput(a.err)
	all := fs.Bool("all", false, "evaluate every contract in the registry")
	asJSON := fs.Bool("json", false, "emit machine-readable output")
	if err := parseArgs(fs, args); err != nil {
		return ExitUsage
	}

	if ws, wsErr := a.loadWorkspace(); wsErr == nil && ws != nil {
		return a.cmdGateWorkspace(ws, *asJSON)
	}

	paths, err := a.contractPaths(fs.Args(), *all)
	if err != nil {
		fmt.Fprintf(a.err, "assay gate: %v\n", err)
		return ExitUsage
	}

	pol, err := policy.Load(a.root)
	if err != nil {
		fmt.Fprintf(a.err, "assay gate: %v\n", err)
		return ExitFindings
	}
	fp, err := evidence.ComputeFingerprint(a.root, contractExclusions(a.root, paths)...)
	if err != nil {
		fmt.Fprintf(a.err, "assay gate: %v\n", err)
		return ExitFindings
	}

	results := make([]gateResult, 0, len(paths))
	blocked := false

	for _, p := range paths {
		c, err := contract.Load(p)
		if err != nil {
			results = append(results, gateResult{
				Contract: relTo(a.root, p),
				Verdict:  "fail",
				Findings: []policy.Finding{{Level: "error", Code: "E_DECODE", Message: err.Error()}},
			})
			blocked = true
			continue
		}

		// A contract that does not claim readiness is pending, not blocked.
		if !c.State.AtLeast(contract.StateApproved) {
			results = append(results, gateResult{Contract: c.ID, State: string(c.State), Verdict: "pending"})
			continue
		}

		req, ok := pol.For(c.Risk.Tier)
		findings := a.gateContract(p, c, req, ok, fp)
		verdict := "pass"
		if !policy.Pass(findings) {
			verdict = "fail"
			blocked = true
		}
		results = append(results, gateResult{
			Contract: c.ID, State: string(c.State), Verdict: verdict, Findings: findings,
		})
	}

	if *asJSON {
		data, _ := json.MarshalIndent(struct {
			OK      bool         `json:"ok"`
			Results []gateResult `json:"results"`
		}{!blocked, results}, "", "  ")
		fmt.Fprintln(a.out, string(data))
	} else {
		a.printGate(results)
	}

	if blocked {
		return ExitFindings
	}
	return ExitOK
}

func (a *app) gateContract(path string, c *contract.Contract, req policy.Tier, policyFound bool, fp evidence.Fingerprint) []policy.Finding {
	if !policyFound {
		return []policy.Finding{{
			Level: "error", Code: "E_NO_POLICY",
			Message: fmt.Sprintf("policy has no tier %q", c.Risk.Tier),
		}}
	}

	bundlePath := evidence.DefaultPath(a.root, c.ID)
	if c.Verification.Evidence != nil && c.Verification.Evidence.Bundle != "" {
		bundlePath = filepath.Join(a.root, c.Verification.Evidence.Bundle)
	}

	b, err := evidence.Load(bundlePath)
	if err != nil {
		return []policy.Finding{{
			Level: "error", Code: "E_NO_EVIDENCE",
			Message: "no readable evidence bundle at " + relTo(a.root, bundlePath),
		}}
	}

	// Integrity first. Judging a bundle that cannot be trusted would be worse
	// than not judging it at all.
	var integrity []policy.Finding
	add := func(code, format string, args ...any) {
		integrity = append(integrity, policy.Finding{Level: "error", Code: code, Message: fmt.Sprintf(format, args...)})
	}
	if err := b.Verify(); err != nil {
		add("E_BUNDLE_TAMPERED", "%v", err)
	}
	if b.Contract.ID != c.ID {
		add("E_BUNDLE_CONTRACT", "bundle is for %q, not %q", b.Contract.ID, c.ID)
	}
	if b.Contract.SemanticDigest != contract.SemanticDigest(c) {
		add("E_CONTRACT_CHANGED", "the contract's semantic content changed after this evidence was produced")
	}
	if !b.Fingerprint.Equal(fp) {
		add("E_EVIDENCE_STALE", "the working tree changed after this evidence was produced")
	}
	if len(integrity) > 0 {
		return integrity
	}

	return policy.Evaluate(req, b, c)
}

func (a *app) printGate(results []gateResult) {
	fmt.Fprintf(a.out, "gate · %d contract(s)\n\n", len(results))
	for _, r := range results {
		mark := "PASS"
		switch r.Verdict {
		case "fail":
			mark = "BLOCK"
		case "pending":
			mark = "pending"
		}
		if r.State == "" {
			fmt.Fprintf(a.out, "  %-46s %s\n", r.Contract, mark)
		} else {
			fmt.Fprintf(a.out, "  %-46s %-10s %s\n", r.Contract, r.State, mark)
		}
		for _, f := range r.Findings {
			fmt.Fprintf(a.out, "      %-7s %-26s %s\n", f.Level, f.Code, f.Message)
		}
	}
}

// contractExclusions keeps the contract files out of the tree fingerprint: a
// verification run rewrites them mechanically, which would otherwise make every
// fresh bundle stale the moment it is recorded.
func contractExclusions(root string, paths []string) []string {
	out := make([]string, 0, len(paths))
	for _, p := range paths {
		out = append(out, relTo(root, p))
	}
	return out
}
