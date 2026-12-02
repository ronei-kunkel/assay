package cli

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/ronei-kunkel/assay/internal/config"
	"github.com/ronei-kunkel/assay/internal/contract"
	"github.com/ronei-kunkel/assay/internal/scaffold"
)

var errNoTargets = errors.New("no contract specified: pass paths or --all")

// contractResult is one validated contract plus any non-contract findings.
type contractResult struct {
	path        string
	report      *contract.Report
	parseErrors []string
}

// detectRegistryDuplicates flags obligation ids declared by more than one
// contract. Bindings resolve by id, so a duplicate makes resolution ambiguous.
func (a *app) detectRegistryDuplicates(results []contractResult) {
	owners := map[string][]string{}
	seen := map[string]bool{}
	bySource := map[string]*contract.Report{}

	for _, r := range results {
		bySource[r.report.Source] = r.report
		c, err := contract.Load(r.path)
		if err != nil {
			continue
		}
		for _, ob := range c.Obligations {
			if ob.ID == "" {
				continue
			}
			key := ob.ID + "\x00" + r.report.Source
			if seen[key] {
				continue
			}
			seen[key] = true
			owners[ob.ID] = append(owners[ob.ID], r.report.Source)
		}
	}

	for id, sources := range owners {
		if len(sources) < 2 {
			continue
		}
		sort.Strings(sources)
		for _, src := range sources {
			bySource[src].Add(contract.SeverityError, "E_REGISTRY_OBLIGATION_DUP", "obligations",
				"obligation id %q is declared by %d contracts: %s", id, len(sources), strings.Join(sources, ", "))
		}
	}

	for _, r := range results {
		r.report.SortFindings()
	}
}

func (a *app) cmdContractNew(args []string) int {
	fs := flag.NewFlagSet("contract new", flag.ContinueOnError)
	fs.SetOutput(a.err)
	id := fs.String("id", "", "contract id (kebab-case), e.g. chg-0001-add-retry")
	title := fs.String("title", "", "one-line title a reviewer can act on")
	tier := fs.String("tier", string(contract.TierLow), "risk tier: low|medium|high")
	problem := fs.String("problem", "", "the problem this change solves")
	force := fs.Bool("force", false, "overwrite an existing contract")
	moduleID := fs.String("module", "", "workspace module id")
	if err := parseArgs(fs, args); err != nil {
		return ExitUsage
	}

	if ws, wsErr := a.loadWorkspace(); wsErr == nil && ws != nil {
		if strings.TrimSpace(*moduleID) == "" {
			var ids []string
			for _, m := range ws.Modules {
				ids = append(ids, m.ID)
			}
			fmt.Fprintf(a.err, "assay contract new: in a workspace, pass --module <id> (%s)\n", strings.Join(ids, ", "))
			return ExitUsage
		}
		target, ok := ws.ModuleByID(*moduleID)
		if !ok {
			fmt.Fprintf(a.err, "assay contract new: no module %q\n", *moduleID)
			return ExitUsage
		}
		return a.moduleApp(ws, *target).cmdContractNew(args)
	}

	if strings.TrimSpace(*id) == "" || strings.TrimSpace(*title) == "" {
		fmt.Fprint(a.err, "assay contract new: --id and --title are required\n")
		return ExitUsage
	}
	if err := scaffold.ValidateID(*id); err != nil {
		fmt.Fprintf(a.err, "assay contract new: %v\n", err)
		return ExitUsage
	}
	if !contract.ValidID(*id) {
		fmt.Fprintf(a.err, "assay contract new: id %q must be kebab-case\n", *id)
		return ExitUsage
	}
	t := contract.Tier(*tier)
	if !t.Valid() {
		fmt.Fprintf(a.err, "assay contract new: tier %q must be low|medium|high\n", *tier)
		return ExitUsage
	}

	cfg, err := config.Load(a.root)
	if err != nil {
		fmt.Fprintf(a.err, "assay: %v\n", err)
		return ExitFindings
	}

	schemaPath := filepath.Join(a.root, contract.SchemaRelPath)
	if _, err := os.Stat(schemaPath); err != nil {
		if err := contract.WriteSchema(schemaPath); err != nil {
			fmt.Fprintf(a.err, "assay: %v\n", err)
			return ExitFindings
		}
	}

	path := filepath.Join(a.root, cfg.Contracts, *id+".yaml")
	if _, err := os.Stat(path); err == nil && !*force {
		fmt.Fprintf(a.err, "assay: %s already exists (use --force to overwrite)\n", relTo(a.root, path))
		return ExitFindings
	}

	body, err := scaffold.Render(scaffold.Params{
		ID:         *id,
		Title:      *title,
		Tier:       t,
		Problem:    *problem,
		SchemaPath: scaffold.SchemaPathFor(a.root, path),
		Author:     gitUserName(a.root),
		CreatedAt:  time.Now().UTC().Format(time.RFC3339),
	})
	if err != nil {
		fmt.Fprintf(a.err, "assay: %v\n", err)
		return ExitFindings
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		fmt.Fprintf(a.err, "assay: %v\n", err)
		return ExitFindings
	}
	if err := os.WriteFile(path, body, 0o644); err != nil {
		fmt.Fprintf(a.err, "assay: %v\n", err)
		return ExitFindings
	}

	fmt.Fprintf(a.out, "created %s\n\n", relTo(a.root, path))

	rep, parseErrs := a.validateOne(path, false)
	a.printReport(rep)
	for _, pe := range parseErrs {
		fmt.Fprintf(a.out, "  warning %s\n", pe)
	}
	if !rep.OK(false) {
		fmt.Fprintf(a.out, "\nScaffold written. Fill the TODO placeholders, then run:\n  assay contract validate %s\n", relTo(a.root, path))
		return ExitFindings
	}
	return ExitOK
}

func (a *app) cmdContractValidate(args []string) int {
	fs := flag.NewFlagSet("contract validate", flag.ContinueOnError)
	fs.SetOutput(a.err)
	all := fs.Bool("all", false, "validate every contract in the registry")
	asJSON := fs.Bool("json", false, "emit machine-readable output")
	strict := fs.Bool("strict", false, "treat warnings as failures")
	noBindings := fs.Bool("no-bindings", false, "skip the obligation/test drift check")
	if err := parseArgs(fs, args); err != nil {
		return ExitUsage
	}

	if ws, wsErr := a.loadWorkspace(); wsErr == nil && ws != nil {
		if *all && len(fs.Args()) == 0 {
			return a.cmdContractValidateWorkspace(ws, args, *asJSON)
		}
		if len(fs.Args()) == 1 {
			if sub := a.appForPath(a.absPath(fs.Args()[0])); sub != nil {
				return sub.cmdContractValidate(args)
			}
		}
	}

	paths, err := a.contractPaths(fs.Args(), *all)
	if err != nil {
		fmt.Fprintf(a.err, "assay contract validate: %v\n", err)
		return ExitUsage
	}
	if len(paths) == 0 {
		if *asJSON {
			fmt.Fprintln(a.out, `{"ok": true, "strict": false, "contracts": []}`)
			return ExitOK
		}
		fmt.Fprintf(a.out, "ok · 0 contract(s) · the registry is empty\n")
		return ExitOK
	}

	var results []contractResult

	for _, p := range paths {
		rep, parseErrs := a.validateOne(p, *noBindings)
		results = append(results, contractResult{path: p, report: rep, parseErrors: parseErrs})
	}

	// Obligation ids are global across the registry: a binding must resolve to
	// exactly one declaration, otherwise selection in M3 cannot be sound.
	a.detectRegistryDuplicates(results)

	anyBad := false
	for _, r := range results {
		if !r.report.OK(*strict) {
			anyBad = true
		}
	}

	if *asJSON {
		out := struct {
			OK          bool                `json:"ok"`
			Strict      bool                `json:"strict"`
			Contracts   []*contract.Report  `json:"contracts"`
			ParseErrors map[string][]string `json:"parse_errors,omitempty"`
		}{OK: !anyBad, Strict: *strict, Contracts: make([]*contract.Report, 0, len(results))}
		for _, r := range results {
			out.Contracts = append(out.Contracts, r.report)
			if len(r.parseErrors) > 0 {
				if out.ParseErrors == nil {
					out.ParseErrors = map[string][]string{}
				}
				out.ParseErrors[r.report.Source] = r.parseErrors
			}
		}
		data, _ := json.MarshalIndent(out, "", "  ")
		fmt.Fprintln(a.out, string(data))
		if anyBad {
			return ExitFindings
		}
		return ExitOK
	}

	var errs, warns int
	for _, r := range results {
		a.printReport(r.report)
		for _, pe := range r.parseErrors {
			fmt.Fprintf(a.out, "  warning W_BINDING_PARSE  %s\n", pe)
			warns++
		}
		errs += len(r.report.Errors())
		warns += len(r.report.Warnings())
		fmt.Fprintln(a.out)
	}

	verdict := "ok"
	if anyBad {
		verdict = "failed"
	}
	fmt.Fprintf(a.out, "%s · %d contract(s) · %d error(s) · %d warning(s)\n",
		verdict, len(results), errs, warns)
	if anyBad {
		return ExitFindings
	}
	return ExitOK
}

func (a *app) cmdContractDiff(args []string) int {
	fs := flag.NewFlagSet("contract diff", flag.ContinueOnError)
	fs.SetOutput(a.err)
	base := fs.String("base", "", "base git ref or contract file to compare against")
	all := fs.Bool("all", false, "diff every contract in the registry")
	asJSON := fs.Bool("json", false, "emit machine-readable output")
	check := fs.Bool("check", false, "fail when an existing human approval was invalidated")
	if err := parseArgs(fs, args); err != nil {
		return ExitUsage
	}
	if strings.TrimSpace(*base) == "" {
		fmt.Fprint(a.err, "assay contract diff: --base is required\n")
		return ExitUsage
	}

	if ws, wsErr := a.loadWorkspace(); wsErr == nil && ws != nil {
		if *all && len(fs.Args()) == 0 {
			return a.cmdContractDiffWorkspace(ws, args, *asJSON)
		}
		if len(fs.Args()) == 1 {
			if sub := a.appForPath(a.absPath(fs.Args()[0])); sub != nil {
				return sub.cmdContractDiff(args)
			}
		}
	}

	paths, err := a.contractPaths(fs.Args(), *all)
	if err != nil {
		fmt.Fprintf(a.err, "assay contract diff: %v\n", err)
		return ExitUsage
	}

	var deltas []*contract.Delta
	invalidated := false
	for _, p := range paths {
		head, err := contract.Load(p)
		if err != nil {
			fmt.Fprintf(a.err, "assay: %v\n", err)
			return ExitFindings
		}
		baseC, err := a.loadBase(*base, p)
		if err != nil {
			fmt.Fprintf(a.err, "assay contract diff: %v\n", err)
			return ExitFindings
		}
		label := *base
		if baseC == nil {
			label = *base + " (new contract)"
			baseC = &contract.Contract{}
		}
		d := contract.Compute(baseC, head, label)
		deltas = append(deltas, d)
		if d.ApprovalInvalidated {
			invalidated = true
		}
	}

	if *asJSON {
		data, _ := json.MarshalIndent(deltas, "", "  ")
		fmt.Fprintln(a.out, string(data))
	} else {
		for _, d := range deltas {
			fmt.Fprint(a.out, d.Markdown())
			fmt.Fprintln(a.out)
		}
	}

	if *check && invalidated {
		return ExitFindings
	}
	return ExitOK
}

// validateOne loads and validates a single contract path.
func (a *app) validateOne(path string, noBindings bool) (*contract.Report, []string) {
	cfg, err := config.Load(a.root)
	if err != nil {
		return &contract.Report{Source: path, Findings: []contract.Finding{{
			Severity: contract.SeverityError, Code: "E_CONFIG", Message: err.Error(),
		}}}, nil
	}

	c, err := contract.Load(path)
	if err != nil {
		return &contract.Report{Source: relTo(a.root, path), Findings: []contract.Finding{{
			Severity: contract.SeverityError, Code: "E_DECODE", Message: err.Error(),
		}}}, nil
	}

	opts, parseErrs := a.options(cfg, noBindings)
	opts.Registry = a.inRegistry(path, cfg)

	rep := contract.Validate(c, relTo(a.root, path), opts)
	rep.SortFindings()
	return rep, parseErrs
}

// validateStruct validates an in-memory contract, for commands that mutate the
// contract before writing it back.
func (a *app) validateStruct(c *contract.Contract, path string) *contract.Report {
	cfg, err := config.Load(a.root)
	if err != nil {
		return &contract.Report{Source: path, Findings: []contract.Finding{{
			Severity: contract.SeverityError, Code: "E_CONFIG", Message: err.Error(),
		}}}
	}
	opts, _ := a.options(cfg, false)
	opts.Registry = a.inRegistry(path, cfg)
	rep := contract.Validate(c, relTo(a.root, path), opts)
	rep.SortFindings()
	return rep
}

// options builds validation options from repository configuration.
func (a *app) options(cfg *config.Config, noBindings bool) (contract.Options, []string) {
	opts := contract.Options{
		ReviewSecondsPerItem: cfg.Approval.ReviewSecondsPerItem,
		ReviewFloorSeconds:   cfg.Approval.ReviewFloorSeconds,
	}
	if noBindings || !cfg.Binding.Enforce {
		return opts, nil
	}

	bindings, available, errs := a.scan()
	opts.CheckBindings = true
	opts.BindingScannerAvailable = available
	opts.Bindings = bindings
	opts.KnownObligations = a.knownObligations(cfg)
	return opts, errs
}

// scanResult memoises the repository scan across contracts in one invocation.
type scanResult struct {
	bindings  []contract.TestBinding
	available bool
	parseErrs []string
	done      bool
}

func (a *app) scan() ([]contract.TestBinding, bool, []string) {
	if a.scanned == nil {
		a.scanned = &scanResult{}
	}
	if a.scanned.done {
		return a.scanned.bindings, a.scanned.available, a.scanned.parseErrs
	}
	a.scanned.done = true

	bindings, warnings := a.adapter().Bindings(a.root)
	a.scanned.bindings = bindings
	a.scanned.parseErrs = warnings
	a.scanned.available = true
	return a.scanned.bindings, true, a.scanned.parseErrs
}

// knownObligations unions every obligation id declared in the registry.
func (a *app) knownObligations(cfg *config.Config) map[string]bool {
	if len(a.registryObligations) > 0 {
		return a.registryObligations
	}
	out := map[string]bool{}
	dir := filepath.Join(a.root, cfg.Contracts)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return out
	}
	for _, e := range entries {
		if e.IsDir() || (!strings.HasSuffix(e.Name(), ".yaml") && !strings.HasSuffix(e.Name(), ".yml")) {
			continue
		}
		c, err := contract.Load(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		for _, ob := range c.Obligations {
			out[ob.ID] = true
		}
	}
	a.registryObligations = out
	return out
}

func (a *app) inRegistry(path string, cfg *config.Config) bool {
	dir := filepath.Join(a.root, cfg.Contracts)
	return isWithin(dir, path)
}

func isWithin(dir, path string) bool {
	d, err1 := filepath.Abs(dir)
	p, err2 := filepath.Abs(path)
	if err1 != nil || err2 != nil {
		return false
	}
	rel, err := filepath.Rel(d, p)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func (a *app) contractPaths(args []string, all bool) ([]string, error) {
	cfg, err := config.Load(a.root)
	if err != nil {
		return nil, err
	}

	if all {
		dir := filepath.Join(a.root, cfg.Contracts)
		entries, err := os.ReadDir(dir)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				// A repository without a contract registry is not an error here:
				// `assay test` is what refuses to run code without a declaration.
				return nil, nil
			}
			return nil, err
		}
		var out []string
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			name := e.Name()
			if !strings.HasSuffix(name, ".yaml") && !strings.HasSuffix(name, ".yml") {
				continue
			}
			out = append(out, filepath.Join(dir, name))
		}
		return out, nil
	}

	if len(args) == 0 {
		return nil, errNoTargets
	}
	cwd, _ := os.Getwd()
	var out []string
	for _, arg := range args {
		p := arg
		if !filepath.IsAbs(p) {
			p = filepath.Join(cwd, p)
		}
		out = append(out, filepath.Clean(p))
	}
	return out, nil
}

// loadBase resolves a base contract from a git ref or a plain file. It returns
// (nil, nil) when the contract does not exist at the base, which means the
// changeset introduces it.
func (a *app) loadBase(ref, headPath string) (*contract.Contract, error) {
	if fi, err := os.Stat(ref); err == nil && !fi.IsDir() {
		return contract.Load(ref)
	}

	if out, err := exec.Command("git", "-C", a.root, "rev-parse", "--verify", "--quiet", ref).Output(); err != nil || len(out) == 0 {
		return nil, fmt.Errorf("%q is neither an existing file nor a git ref", ref)
	}

	rel, err := filepath.Rel(a.root, headPath)
	if err != nil {
		return nil, err
	}
	out, err := exec.Command("git", "-C", a.root, "show", ref+":"+filepath.ToSlash(rel)).Output()
	if err != nil {
		// Not present at base: this changeset introduces the contract.
		return nil, nil
	}
	return contract.Decode(out)
}

func (a *app) printReport(r *contract.Report) {
	fmt.Fprintf(a.out, "%s\n", r.Source)
	var meta []string
	if r.ID != "" {
		meta = append(meta, r.ID)
	}
	if r.State != "" {
		meta = append(meta, string(r.State))
	}
	if r.Tier != "" {
		meta = append(meta, "tier "+string(r.Tier))
	}
	if len(meta) > 0 {
		fmt.Fprintf(a.out, "  %s\n", strings.Join(meta, " · "))
	}
	if len(r.Findings) == 0 {
		fmt.Fprint(a.out, "  ok\n")
		return
	}
	for _, f := range r.Findings {
		fmt.Fprintf(a.out, "  %-7s %-30s %s\n", f.Severity, f.Code, f.Text())
	}
}

func gitUserName(root string) string {
	out, err := exec.Command("git", "-C", root, "config", "user.name").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func relTo(root, path string) string {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return path
	}
	return filepath.ToSlash(rel)
}
