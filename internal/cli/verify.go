package cli

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/ronei-kunkel/assay/internal/config"
	"github.com/ronei-kunkel/assay/internal/contract"
	"github.com/ronei-kunkel/assay/internal/evidence"
	"github.com/ronei-kunkel/assay/internal/impact"
	"github.com/ronei-kunkel/assay/internal/mutation"
	"github.com/ronei-kunkel/assay/internal/policy"
	"github.com/ronei-kunkel/assay/internal/version"
	"github.com/ronei-kunkel/assay/internal/yamlstore"
)

func (a *app) cmdVerify(args []string) int {
	fs := flag.NewFlagSet("verify", flag.ContinueOnError)
	fs.SetOutput(a.err)
	base := fs.String("base", "HEAD", "git ref the working tree is compared against")
	maxMutants := fs.Int("max-mutants", 30, "cap on the number of mutants executed")
	timeout := fs.Duration("timeout", 60*time.Second, "per-mutant timeout")
	outPath := fs.String("out", "", "bundle path (default .assay/evidence/<id>.json)")
	asJSON := fs.Bool("json", false, "emit machine-readable output")
	skipMutation := fs.Bool("no-mutation", false, "skip mutation even when the tier requires it")
	if err := parseArgs(fs, args); err != nil {
		return ExitUsage
	}

	path, err := a.resolveContract(fs.Args())
	if err != nil {
		fmt.Fprintf(a.err, "assay verify: %v\n", err)
		return ExitUsage
	}
	c, err := a.loadContract(path)
	if err != nil {
		fmt.Fprintf(a.err, "assay: %v\n", err)
		return ExitFindings
	}
	if !c.State.AtLeast(contract.StateApproved) {
		fmt.Fprintf(a.err, "assay verify: contract is %s; approve it first:\n  assay contract ai-attest --actor <ai>\n  assay contract approve --actor <human> --all-must\n", c.State)
		return ExitFindings
	}

	cfg, err := config.Load(a.root)
	if err != nil {
		fmt.Fprintf(a.err, "assay verify: %v\n", err)
		return ExitFindings
	}

	pol, err := policy.Load(a.root)
	if err != nil {
		fmt.Fprintf(a.err, "assay verify: %v\n", err)
		return ExitFindings
	}
	req, ok := pol.For(c.Risk.Tier)
	if !ok {
		fmt.Fprintf(a.err, "assay verify: policy has no tier %q\n", c.Risk.Tier)
		return ExitFindings
	}

	changed, err := gitChangedFiles(a.root, *base)
	if err != nil {
		fmt.Fprintf(a.err, "assay verify: %v\n", err)
		return ExitFindings
	}
	graph, err := a.loadImpactGraph(a.root)
	if err != nil {
		fmt.Fprintf(a.err, "assay verify: %v\n", err)
		return ExitFindings
	}
	selection := impact.Select(graph, changed, impact.WithIgnore(cfg.Selection.Ignore))
	selection.Base = *base

	var packages []string
	for _, s := range selection.Selected {
		packages = append(packages, s.Package)
	}
	// No attributable code is a legitimate chore: the evidence records that
	// there was nothing to test. Code in a package with no tests is not.
	if len(packages) == 0 && len(selection.ChangedPackages) > 0 {
		fmt.Fprintf(a.err, "assay verify: E_NO_TEST_SELECTED — changed packages have no tests: %s\n",
			strings.Join(selection.ChangedPackages, ", "))
		return ExitFindings
	}

	tmp, err := os.MkdirTemp("", "assay-verify-*")
	if err != nil {
		fmt.Fprintf(a.err, "assay verify: %v\n", err)
		return ExitFindings
	}
	defer os.RemoveAll(tmp)

	profilePath := filepath.Join(tmp, "coverage.out")
	testOutput := ""
	testsPassed := true
	var profile map[string]map[int]bool
	if len(packages) > 0 {
		testOutput, testsPassed = runGoTest(a.root, packages, profilePath)
		if data, err := os.ReadFile(profilePath); err == nil {
			profile = evidence.ParseCoverage(data)
		}
	}

	lineSets, err := changedLineSets(a.root, *base, changed)
	if err != nil {
		fmt.Fprintf(a.err, "assay verify: %v\n", err)
		return ExitFindings
	}
	covered, total := evidence.ChangedCoverage(profile, graph.ModulePath, lineSets)
	coverage := evidence.CoverageSummary{
		ChangedLines: evidence.Ratio(covered, total),
		Covered:      covered,
		Total:        total,
	}

	var mutReport *mutation.Report
	if req.MutationMin != nil && !*skipMutation && testsPassed {
		mutants, sources, generated, err := collectMutants(a.root, *base, changed)
		if err != nil {
			fmt.Fprintf(a.err, "assay verify: %v\n", err)
			return ExitFindings
		}
		if *maxMutants > 0 && len(mutants) > *maxMutants {
			mutants = mutants[:*maxMutants]
		}
		if len(mutants) > 0 {
			runner := mutation.Runner{RootDir: a.root, Packages: packages, Timeout: *timeout}
			results, err := runner.Run(mutants, sources)
			if err != nil {
				fmt.Fprintf(a.err, "assay verify: %v\n", err)
				return ExitFindings
			}
			mutReport = mutation.NewReport(results)
			mutReport.Base = *base
			mutReport.Packages = packages
			mutReport.Generated = generated
			mutReport.MaxMutants = *maxMutants
			mutReport.Truncated = generated > len(mutants)
		}
	}

	var goFiles []string
	for _, abs := range changed {
		if strings.HasSuffix(abs, ".go") && strings.HasSuffix(abs, "_test.go") == false {
			if _, err := os.Stat(abs); err == nil {
				goFiles = append(goFiles, relTo(a.root, abs))
			}
		}
	}
	checks := runChecks(a.root, packages, goFiles)

	bundlePath := *outPath
	if bundlePath == "" {
		bundlePath = evidence.DefaultPath(a.root, c.ID)
	} else if !filepath.IsAbs(bundlePath) {
		cwd, _ := os.Getwd()
		bundlePath = filepath.Join(cwd, bundlePath)
	}

	fp, err := evidence.ComputeFingerprint(a.root, relTo(a.root, path), relTo(a.root, bundlePath))
	if err != nil {
		fmt.Fprintf(a.err, "assay verify: %v\n", err)
		return ExitFindings
	}
	bundle := &evidence.Bundle{
		SchemaVersion: evidence.SchemaVersion,
		Contract: evidence.ContractRef{
			ID:             c.ID,
			SemanticDigest: contract.SemanticDigest(c),
			Path:           relTo(a.root, path),
		},
		Fingerprint: fp,
		Base:        *base,
		Tool:        evidence.ToolRef{Version: version.Version, Commit: version.Commit},
		Policy:      evidence.PolicyRef{Tier: c.Risk.Tier, Digest: pol.Digest()},
		Selection:   selection,
		Tests: evidence.Tests{
			Packages: packages,
			Passed:   testsPassed,
			Output:   truncateOutput(testOutput, 4000),
		},
		Coverage:  coverage,
		Mutation:  mutReport,
		Checks:    checks,
		CreatedAt: now().Format(timeLayout),
	}
	if err := bundle.Seal(); err != nil {
		fmt.Fprintf(a.err, "assay verify: %v\n", err)
		return ExitFindings
	}

	findings := policy.Evaluate(req, bundle, c)
	verdict := contract.VerdictPass
	if !policy.Pass(findings) {
		verdict = contract.VerdictFail
	}

	if err := evidence.Write(bundlePath, bundle); err != nil {
		fmt.Fprintf(a.err, "assay verify: %v\n", err)
		return ExitFindings
	}

	a.recordVerification(c, path, bundle, bundlePath, verdict, req)

	if *asJSON {
		out := struct {
			Contract     string                   `json:"contract"`
			Verdict      contract.Verdict         `json:"verdict"`
			Bundle       string                   `json:"bundle"`
			BundleDigest string                   `json:"bundle_digest"`
			Coverage     evidence.CoverageSummary `json:"coverage"`
			Mutation     *mutation.Report         `json:"mutation,omitempty"`
			Checks       []evidence.CheckRecord   `json:"checks"`
			Findings     []policy.Finding         `json:"findings"`
		}{c.ID, verdict, relTo(a.root, bundlePath), bundle.Digest, coverage, mutReport, checks, findings}
		data, _ := json.MarshalIndent(out, "", "  ")
		fmt.Fprintln(a.out, string(data))
	} else {
		a.printVerification(c, bundle, bundlePath, verdict, findings, req)
	}

	if verdict != contract.VerdictPass {
		return ExitFindings
	}
	return ExitOK
}

// recordVerification writes the mechanical evidence summary into the contract.
// Verification fields are not part of the semantic digest, so the human
// signature stays valid.
func (a *app) recordVerification(c *contract.Contract, path string, b *evidence.Bundle, bundlePath string, verdict contract.Verdict, req policy.Tier) {
	justified := 0
	for _, s := range b.Survivors() {
		loc := fmt.Sprintf("%s:%d", s.Mutant.File, s.Mutant.Line)
		for _, w := range c.Waivers {
			if w.Location == loc {
				justified++
				break
			}
		}
	}

	v := contract.Verification{
		Policy:  c.Risk.Tier,
		Verdict: verdict,
		Coverage: &contract.Coverage{
			ChangedLines: b.Coverage.ChangedLines,
			Source:       "go test -coverprofile",
		},
		Checks: make([]contract.Check, 0, len(b.Checks)),
		Evidence: &contract.Evidence{
			Bundle: relTo(a.root, bundlePath),
			Digest: b.Digest,
			Tree:   b.Fingerprint.Tree,
			At:     b.CreatedAt,
		},
	}
	if b.Mutation != nil {
		v.Mutation = &contract.Mutation{
			Scope:     "changed_lines",
			Score:     b.Mutation.Score,
			Killed:    b.Mutation.Killed,
			Survived:  b.Mutation.Survived,
			Justified: justified,
			Untested:  b.Mutation.Invalid,
		}
	}
	for _, ch := range b.Checks {
		v.Checks = append(v.Checks, contract.Check{
			Name: ch.Name, Status: ch.Status, Findings: ch.Findings, Detail: ch.Detail,
		})
	}

	c.Verification = v
	doc, err := yamlstore.Load(path)
	if err != nil {
		fmt.Fprintf(a.err, "assay verify: %v\n", err)
		return
	}
	if err := doc.Set("verification", v); err != nil {
		fmt.Fprintf(a.err, "assay verify: %v\n", err)
		return
	}
	if err := doc.Save(); err != nil {
		fmt.Fprintf(a.err, "assay verify: %v\n", err)
	}
	_ = req
}

func (a *app) printVerification(c *contract.Contract, b *evidence.Bundle, bundlePath string, verdict contract.Verdict, findings []policy.Finding, req policy.Tier) {
	fmt.Fprintf(a.out, "verification · %s · tier %s\n\n", c.ID, c.Risk.Tier)

	testState := "pass"
	if !b.Tests.Passed {
		testState = "FAIL"
	}
	fmt.Fprintf(a.out, "  tests     %s (%d package(s))\n", testState, len(b.Tests.Packages))
	fmt.Fprintf(a.out, "  coverage  %.0f%% (%d/%d changed lines)\n", b.Coverage.ChangedLines*100, b.Coverage.Covered, b.Coverage.Total)
	if b.Mutation != nil {
		fmt.Fprintf(a.out, "  mutation  %.0f%% (%d killed, %d survived, %d timeout, %d invalid)\n",
			b.Mutation.Score*100, b.Mutation.Killed, b.Mutation.Survived, b.Mutation.Timeout, b.Mutation.Invalid)
	} else if req.MutationMin != nil {
		fmt.Fprintln(a.out, "  mutation  not measured")
	}
	if len(b.Checks) > 0 {
		var parts []string
		for _, ch := range b.Checks {
			parts = append(parts, ch.Name+" "+ch.Status)
		}
		fmt.Fprintf(a.out, "  checks    %s\n", strings.Join(parts, " · "))
	}
	if b.Selection != nil && b.Selection.Widened {
		fmt.Fprintln(a.out, "  scope     widened to the whole module")
	}

	fmt.Fprintf(a.out, "\n  verdict   %s\n", strings.ToUpper(string(verdict)))
	fmt.Fprintf(a.out, "  bundle    %s (%s)\n", relTo(a.root, bundlePath), b.Digest)

	if len(findings) > 0 {
		fmt.Fprintln(a.out)
		for _, f := range findings {
			fmt.Fprintf(a.out, "  %-7s %-24s %s\n", f.Level, f.Code, f.Message)
		}
	}

	if verdict == contract.VerdictPass {
		var next []string
		for _, s := range contract.AllowedTransitions(c.State) {
			next = append(next, string(s))
		}
		fmt.Fprintf(a.out, "\nThe contract now records this evidence. Allowed from %q: %s\n", c.State, strings.Join(next, ", "))
	}
}

func runGoTest(root string, packages []string, profilePath string) (string, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()

	args := append([]string{"test", "-count=1", "-coverprofile=" + profilePath}, packages...)
	cmd := exec.CommandContext(ctx, "go", args...)
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	return string(out), err == nil
}

// changedLineSets maps each changed source file to the substantive lines the
// changeset touched. Blank lines and full-line comments are excluded: they can
// never be executed, so counting them would punish honest code.
func changedLineSets(root, base string, changed []string) (map[string]map[int]bool, error) {
	out := map[string]map[int]bool{}
	for _, abs := range changed {
		if !strings.HasSuffix(abs, ".go") || strings.HasSuffix(abs, "_test.go") {
			continue
		}
		if _, err := os.Stat(abs); err != nil {
			continue
		}
		rel := relTo(root, abs)
		scope, err := changedScope(root, base, rel)
		if err != nil {
			return nil, err
		}
		data, err := os.ReadFile(abs)
		if err != nil {
			return nil, err
		}
		set := map[int]bool{}
		for i, line := range strings.Split(string(data), "\n") {
			n := i + 1
			if !scope.All && !scope.Lines[n] {
				continue
			}
			trimmed := strings.TrimSpace(line)
			if trimmed == "" || strings.HasPrefix(trimmed, "//") ||
				strings.HasPrefix(trimmed, "/*") || strings.HasPrefix(trimmed, "*") {
				continue
			}
			set[n] = true
		}
		out[rel] = set
	}
	return out, nil
}

func runChecks(root string, packages, goFiles []string) []evidence.CheckRecord {
	var out []evidence.CheckRecord
	if len(packages) > 0 {
		out = append(out, runCheck(root, "go vet", "go", append([]string{"vet"}, packages...)...))
	}
	if len(goFiles) > 0 {
		out = append(out, runCheck(root, "gofmt", "gofmt", append([]string{"-l"}, goFiles...)...))
	}
	return out
}

func runCheck(root, name, tool string, args ...string) evidence.CheckRecord {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	cmd := exec.CommandContext(ctx, tool, args...)
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	text := strings.TrimSpace(string(out))
	findings := 0
	for _, line := range strings.Split(text, "\n") {
		if strings.TrimSpace(line) != "" {
			findings++
		}
	}

	rec := evidence.CheckRecord{Name: name, Status: "pass", Findings: findings}
	if err != nil || findings > 0 {
		rec.Status = "fail"
		rec.Detail = truncateOutput(text, 500)
	}
	return rec
}

func truncateOutput(s string, max int) string {
	s = strings.TrimRight(s, "\n")
	if len(s) <= max {
		return s
	}
	return s[len(s)-max:]
}
