package contract

import (
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Severity is how much a finding matters.
type Severity string

const (
	SeverityError   Severity = "error"
	SeverityWarning Severity = "warning"
)

// Finding is one located problem in a contract.
type Finding struct {
	Severity Severity `json:"severity"`
	Code     string   `json:"code"`
	Path     string   `json:"path"`
	Message  string   `json:"message"`
}

func (f Finding) String() string {
	return fmt.Sprintf("%-7s %-24s %s", f.Severity, f.Code, f.Text())
}

// Text renders the finding's path and message for human output.
func (f Finding) Text() string {
	if f.Path == "" {
		return f.Message
	}
	return f.Path + ": " + f.Message
}

// Report is the outcome of validating one contract.
type Report struct {
	Source   string    `json:"source"`
	ID       string    `json:"id,omitempty"`
	State    State     `json:"state,omitempty"`
	Tier     Tier      `json:"tier,omitempty"`
	Findings []Finding `json:"findings,omitempty"`
}

// Add appends a finding.
func (r *Report) Add(sev Severity, code, path, format string, args ...any) {
	r.Findings = append(r.Findings, Finding{
		Severity: sev,
		Code:     code,
		Path:     path,
		Message:  fmt.Sprintf(format, args...),
	})
}

// Errors returns only error findings.
func (r *Report) Errors() []Finding {
	var out []Finding
	for _, f := range r.Findings {
		if f.Severity == SeverityError {
			out = append(out, f)
		}
	}
	return out
}

// Warnings returns only warning findings.
func (r *Report) Warnings() []Finding {
	var out []Finding
	for _, f := range r.Findings {
		if f.Severity == SeverityWarning {
			out = append(out, f)
		}
	}
	return out
}

// OK reports whether the contract is acceptable. With strict, warnings are
// treated as failures.
func (r *Report) OK(strict bool) bool {
	if len(r.Errors()) > 0 {
		return false
	}
	return !strict || len(r.Warnings()) == 0
}

// Options configures validation.
type Options struct {
	// Registry requires the file name to match <id>.yaml, keeping the
	// accumulated contract registry navigable.
	Registry bool

	// CheckBindings enables the two-way drift check between declared
	// obligations and tests that bind to them in code.
	CheckBindings bool

	// Bindings is the result of scanning the repository for obligation
	// annotations. Only meaningful when CheckBindings is true.
	Bindings []TestBinding

	// BindingScannerAvailable records whether the repository's languages are
	// understood. When false and CheckBindings is requested, the checker warns
	// instead of silently passing.
	BindingScannerAvailable bool

	// KnownObligations is the union of obligation ids declared across the whole
	// contract registry. A test that binds to an id declared by any contract is
	// not an orphan.
	KnownObligations map[string]bool

	// ReviewSecondsPerItem and ReviewFloorSeconds configure the rubber-stamp
	// heuristic. A zero per-item value disables it.
	ReviewSecondsPerItem int
	ReviewFloorSeconds   int
}

var (
	idPattern      = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	elementPattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_.-]*$`)
	digestPattern  = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
	placeholder    = regexp.MustCompile(`\b(TODO|FIXME|TBD|XXX)\b`)
)

// ValidID reports whether id is a well-formed contract identifier.
func ValidID(id string) bool {
	return idPattern.MatchString(id)
}

// Validate checks one contract and returns every finding, not just the first.
func Validate(c *Contract, source string, opts Options) *Report {
	r := &Report{Source: source, ID: c.ID, State: c.State, Tier: c.Risk.Tier}

	r.checkIdentity(c, source, opts)
	r.checkRisk(c)
	r.checkIntent(c)
	r.checkInvariants(c)
	r.checkObligations(c)
	r.checkSurfaces(c)
	r.checkDecisions(c)
	r.checkWaivers(c)
	r.checkVerification(c)
	r.checkApproval(c, opts)
	if opts.CheckBindings {
		r.checkBindings(c, opts)
	}

	return r
}

func (r *Report) checkIdentity(c *Contract, source string, opts Options) {
	if c.APIVersion != APIVersion {
		r.Add(SeverityError, "E_API_VERSION", "apiVersion",
			"want %q, got %q", APIVersion, c.APIVersion)
	}
	if c.Kind != Kind {
		r.Add(SeverityError, "E_KIND", "kind", "want %q, got %q", Kind, c.Kind)
	}
	if strings.TrimSpace(c.ID) == "" {
		r.Add(SeverityError, "E_ID_EMPTY", "id", "id is required")
	} else if !idPattern.MatchString(c.ID) {
		r.Add(SeverityError, "E_ID_FORMAT", "id",
			"%q must be kebab-case (lowercase letters, digits and single dashes)", c.ID)
	}
	if strings.TrimSpace(c.Title) == "" {
		r.Add(SeverityError, "E_TITLE_EMPTY", "title", "title is required")
	}
	if !c.State.Valid() {
		r.Add(SeverityError, "E_STATE", "state",
			"%q is not a known state (draft, in_review, approved, implementing, verified, reconciled, merged, abandoned)", c.State)
	}
	if opts.Registry && c.ID != "" && idPattern.MatchString(c.ID) && source != "" {
		want := c.ID + ".yaml"
		if base := filepath.Base(source); base != want {
			r.Add(SeverityError, "E_FILENAME", "",
				"registry file must be named %q, found %q", want, base)
		}
	}
}

func (r *Report) checkRisk(c *Contract) {
	if !c.Risk.Tier.Valid() {
		r.Add(SeverityError, "E_TIER", "risk.tier",
			"%q is not a known tier (low, medium, high)", c.Risk.Tier)
	}
	for i, d := range c.Risk.Dimensions {
		if strings.TrimSpace(d) == "" {
			r.Add(SeverityError, "E_DIMENSION_EMPTY", fmt.Sprintf("risk.dimensions[%d]", i), "dimension is empty")
		}
	}
	if c.Risk.Tier == TierHigh && !containsFold(c.Risk.Dimensions, "security") &&
		!containsFold(c.Risk.Dimensions, "money") && !containsFold(c.Risk.Dimensions, "pii") {
		r.Add(SeverityWarning, "W_HIGH_TIER_DIMENSIONS", "risk.dimensions",
			"high tier without a named dimension (security, money, pii); reviewers need to know why")
	}
}

func (r *Report) checkIntent(c *Contract) {
	if strings.TrimSpace(c.Intent.Problem) == "" {
		r.Add(SeverityError, "E_PROBLEM_EMPTY", "intent.problem",
			"state the problem this change solves; this is the primary thing a reviewer reads")
	} else if placeholder.MatchString(c.Intent.Problem) {
		r.Add(SeverityError, "E_PLACEHOLDER", "intent.problem",
			"placeholder text is not a problem statement")
	}
	if len(c.Intent.ExpectedBehavior) == 0 {
		r.Add(SeverityError, "E_BEHAVIOR_EMPTY", "intent.expected_behavior",
			"at least one observable expected behaviour is required")
	}
	for i, b := range c.Intent.ExpectedBehavior {
		checkText(r, "intent.expected_behavior", i, b)
	}
	for i, ng := range c.Intent.NonGoals {
		checkText(r, "intent.non_goals", i, ng)
	}
	if len(c.Intent.NonGoals) == 0 && c.Risk.Tier != TierLow {
		r.Add(SeverityWarning, "W_NO_NON_GOALS", "intent.non_goals",
			"non-goals are empty; reviewers cannot tell scope creep from intent")
	}
}

func (r *Report) checkInvariants(c *Contract) {
	if len(c.Invariants) == 0 {
		r.Add(SeverityError, "E_INVARIANTS_EMPTY", "invariants",
			"a change with no invariant has nothing to review; declare at least one")
		return
	}

	seen := map[string]int{}
	for i := range c.Invariants {
		inv := &c.Invariants[i]
		p := fmt.Sprintf("invariants[%d]", i)

		if strings.TrimSpace(inv.ID) == "" {
			r.Add(SeverityError, "E_INVARIANT_ID_EMPTY", p+".id", "id is required")
		} else {
			if !elementPattern.MatchString(inv.ID) {
				r.Add(SeverityError, "E_INVARIANT_ID_FORMAT", p+".id",
					"%q must match %s", inv.ID, elementPattern)
			}
			if prev, dup := seen[inv.ID]; dup {
				r.Add(SeverityError, "E_INVARIANT_ID_DUP", p+".id",
					"duplicate id %q (first at invariants[%d])", inv.ID, prev)
			} else {
				seen[inv.ID] = i
			}
		}

		if !inv.Criticality.Valid() {
			r.Add(SeverityError, "E_CRITICALITY", p+".criticality",
				"%q must be must|should", inv.Criticality)
		}
		if strings.TrimSpace(inv.Statement) == "" {
			r.Add(SeverityError, "E_INVARIANT_STATEMENT_EMPTY", p+".statement",
				"state the invariant as a proposition that is either true or false")
		} else if placeholder.MatchString(inv.Statement) {
			r.Add(SeverityError, "E_PLACEHOLDER", p+".statement",
				"placeholder text is not an invariant")
		}

		if n := len(c.ObligationsOf(inv.ID)); n == 0 && inv.ID != "" {
			if inv.Criticality == CriticalityMust {
				r.Add(SeverityError, "E_MUST_WITHOUT_OBLIGATION", p,
					"invariant %q is criticality must but no obligation demonstrates it", inv.ID)
			} else {
				r.Add(SeverityWarning, "W_INVARIANT_WITHOUT_OBLIGATION", p,
					"invariant %q has no obligation; it cannot be verified", inv.ID)
			}
		}
	}
}

func (r *Report) checkObligations(c *Contract) {
	if len(c.Obligations) == 0 {
		r.Add(SeverityError, "E_OBLIGATIONS_EMPTY", "obligations",
			"no obligation means no evidence; declare how each invariant is demonstrated")
		return
	}

	seen := map[string]int{}
	for i := range c.Obligations {
		ob := &c.Obligations[i]
		p := fmt.Sprintf("obligations[%d]", i)

		if strings.TrimSpace(ob.ID) == "" {
			r.Add(SeverityError, "E_OBLIGATION_ID_EMPTY", p+".id", "id is required")
		} else {
			if !elementPattern.MatchString(ob.ID) {
				r.Add(SeverityError, "E_OBLIGATION_ID_FORMAT", p+".id",
					"%q must match %s", ob.ID, elementPattern)
			}
			if prev, dup := seen[ob.ID]; dup {
				r.Add(SeverityError, "E_OBLIGATION_ID_DUP", p+".id",
					"duplicate id %q (first at obligations[%d])", ob.ID, prev)
			} else {
				seen[ob.ID] = i
			}
		}

		if strings.TrimSpace(ob.Invariant) == "" {
			r.Add(SeverityError, "E_OBLIGATION_INVARIANT_EMPTY", p+".invariant",
				"every obligation must demonstrate an invariant")
		} else if _, ok := c.InvariantByID(ob.Invariant); !ok {
			r.Add(SeverityError, "E_OBLIGATION_INVARIANT_UNKNOWN", p+".invariant",
				"references unknown invariant %q", ob.Invariant)
		}

		if !ob.Level.Valid() {
			r.Add(SeverityError, "E_LEVEL", p+".level",
				"%q must be unit|integration|contract|e2e|security|performance|manual", ob.Level)
		}

		if strings.TrimSpace(ob.Scenario) == "" {
			r.Add(SeverityError, "E_SCENARIO_EMPTY", p+".scenario",
				"a scenario must be concrete enough to become a test")
		} else if placeholder.MatchString(ob.Scenario) {
			r.Add(SeverityError, "E_PLACEHOLDER", p+".scenario",
				"placeholder text is not a scenario")
		}
	}

	if c.Risk.Tier == TierHigh {
		hasSecurity := false
		for _, ob := range c.Obligations {
			if ob.Level == LevelSecurity {
				hasSecurity = true
				break
			}
		}
		if !hasSecurity {
			r.Add(SeverityWarning, "W_HIGH_TIER_NO_SECURITY_OBLIGATION", "obligations",
				"high tier without any security-level obligation")
		}
	}
}

func (r *Report) checkSurfaces(c *Contract) {
	groups := []struct {
		name string
		list []string
	}{
		{"components", c.Surfaces.Components},
		{"apis", c.Surfaces.APIs},
		{"data", c.Surfaces.Data},
		{"config", c.Surfaces.Config},
		{"dependencies", c.Surfaces.Dependencies},
	}
	for _, g := range groups {
		seen := map[string]bool{}
		for i, v := range g.list {
			p := fmt.Sprintf("surfaces.%s[%d]", g.name, i)
			if strings.TrimSpace(v) == "" {
				r.Add(SeverityError, "E_SURFACE_EMPTY", p, "surface entry is empty")
				continue
			}
			if seen[v] {
				r.Add(SeverityError, "E_SURFACE_DUP", p, "duplicate surface entry %q", v)
			}
			seen[v] = true
		}
	}
	if c.Surfaces.Empty() && c.Risk.Tier == TierHigh {
		r.Add(SeverityWarning, "W_NO_SURFACES", "surfaces",
			"high tier with no declared surface; reviewers cannot scope the blast radius")
	}
}

func (r *Report) checkDecisions(c *Contract) {
	seen := map[string]int{}
	for i := range c.Decisions {
		d := &c.Decisions[i]
		p := fmt.Sprintf("decisions[%d]", i)

		if strings.TrimSpace(d.ID) == "" {
			r.Add(SeverityError, "E_DECISION_ID_EMPTY", p+".id", "id is required")
		} else {
			if prev, dup := seen[d.ID]; dup {
				r.Add(SeverityError, "E_DECISION_ID_DUP", p+".id",
					"duplicate id %q (first at decisions[%d])", d.ID, prev)
			} else {
				seen[d.ID] = i
			}
		}
		if strings.TrimSpace(d.Question) == "" {
			r.Add(SeverityError, "E_DECISION_QUESTION_EMPTY", p+".question", "question is required")
		}

		if d.Chosen == "" {
			switch {
			case c.State.AtLeast(StateApproved):
				r.Add(SeverityError, "E_DECISION_UNANSWERED", p+".chosen",
					"decision %q is unanswered; a contract cannot be approved with open decisions", d.ID)
			case c.State.AtLeast(StateInReview):
				r.Add(SeverityWarning, "W_DECISION_UNANSWERED", p+".chosen",
					"decision %q must be answered before approval", d.ID)
			}
			continue
		}

		if len(d.Options) > 0 && !containsFold(d.Options, d.Chosen) {
			r.Add(SeverityError, "E_DECISION_CHOICE", p+".chosen",
				"%q is not one of the declared options %v", d.Chosen, d.Options)
		}
	}
}

func (r *Report) checkVerification(c *Contract) {
	if c.Verification.Policy != "" && !c.Verification.Policy.Valid() {
		r.Add(SeverityError, "E_POLICY", "verification.policy",
			"%q must be low|medium|high", c.Verification.Policy)
	}
	if c.Verification.Policy != "" && c.Risk.Tier.Valid() && c.Verification.Policy != c.Risk.Tier {
		r.Add(SeverityWarning, "W_POLICY_MISMATCH", "verification.policy",
			"verification policy %q does not match risk tier %q", c.Verification.Policy, c.Risk.Tier)
	}
	if c.Verification.Verdict != "" && !c.Verification.Verdict.Valid() {
		r.Add(SeverityError, "E_VERDICT", "verification.verdict",
			"%q must be pass|fail", c.Verification.Verdict)
	}
	if c.State.AtLeast(StateVerified) {
		if c.Verification.Verdict == "" {
			r.Add(SeverityError, "E_VERDICT_MISSING", "verification.verdict",
				"state %q requires a recorded verdict", c.State)
		} else if c.Verification.Verdict != VerdictPass {
			r.Add(SeverityError, "E_VERDICT_FAIL", "verification.verdict",
				"state %q cannot be claimed with a failing verdict", c.State)
		}
		if c.Verification.Evidence == nil || c.Verification.Evidence.Digest == "" {
			r.Add(SeverityError, "E_EVIDENCE_MISSING", "verification.evidence",
				"state %q requires an evidence bundle digest", c.State)
		}
	}
	if m := c.Verification.Mutation; m != nil {
		if m.Score < 0 || m.Score > 1 {
			r.Add(SeverityError, "E_MUTATION_SCORE_RANGE", "verification.mutation.score",
				"score %v must be within [0,1]", m.Score)
		}
		if m.Scope == "" {
			r.Add(SeverityWarning, "W_MUTATION_SCOPE", "verification.mutation.scope",
				"mutation evidence without a scope is not interpretable")
		}
	}
	if cov := c.Verification.Coverage; cov != nil {
		if cov.ChangedLines < 0 || cov.ChangedLines > 1 {
			r.Add(SeverityError, "E_COVERAGE_RANGE", "verification.coverage.changed_lines",
				"%v must be within [0,1]", cov.ChangedLines)
		}
	}
	for i, ch := range c.Verification.Checks {
		p := fmt.Sprintf("verification.checks[%d]", i)
		if strings.TrimSpace(ch.Name) == "" {
			r.Add(SeverityError, "E_CHECK_NAME", p+".name", "check name is required")
		}
		switch ch.Status {
		case "pass", "fail", "skipped":
		default:
			r.Add(SeverityError, "E_CHECK_STATUS", p+".status",
				"%q must be pass|fail|skipped", ch.Status)
		}
		if ch.Findings < 0 {
			r.Add(SeverityError, "E_CHECK_FINDINGS", p+".findings", "findings cannot be negative")
		}
	}
}

var waiverLocationPattern = regexp.MustCompile(`^[^:\s]+:\d+$`)

func (r *Report) checkWaivers(c *Contract) {
	seen := map[string]int{}
	for i := range c.Waivers {
		w := &c.Waivers[i]
		p := fmt.Sprintf("waivers[%d]", i)

		if strings.TrimSpace(w.ID) == "" {
			r.Add(SeverityError, "E_WAIVER_ID_EMPTY", p+".id", "id is required")
		} else {
			if !elementPattern.MatchString(w.ID) {
				r.Add(SeverityError, "E_WAIVER_ID_FORMAT", p+".id",
					"%q must match %s", w.ID, elementPattern)
			}
			if prev, dup := seen[w.ID]; dup {
				r.Add(SeverityError, "E_WAIVER_ID_DUP", p+".id",
					"duplicate id %q (first at waivers[%d])", w.ID, prev)
			} else {
				seen[w.ID] = i
			}
		}
		if !waiverLocationPattern.MatchString(w.Location) {
			r.Add(SeverityError, "E_WAIVER_LOCATION", p+".location",
				"%q must look like path/to/file.go:42", w.Location)
		}
		if strings.TrimSpace(w.Reason) == "" {
			r.Add(SeverityError, "E_WAIVER_REASON_EMPTY", p+".reason",
				"a waiver without a reason is a rubber stamp")
		} else if placeholder.MatchString(w.Reason) {
			r.Add(SeverityError, "E_PLACEHOLDER", p+".reason",
				"placeholder text is not a justification")
		}
		if strings.TrimSpace(w.By) == "" {
			r.Add(SeverityError, "E_WAIVER_BY_EMPTY", p+".by",
				"a waiver must name who accepted it")
		}
	}
}

func (r *Report) checkApproval(c *Contract, opts Options) {
	if c.State.AtLeast(StateInReview) {
		if c.Approval == nil || c.Approval.AI == nil {
			r.Add(SeverityError, "E_AI_ATTESTATION_MISSING", "approval.ai",
				"state %q requires the machine attestation of what was derived and falsified", c.State)
		}
	}

	if c.State.AtLeast(StateApproved) {
		if c.Approval == nil || c.Approval.Human == nil {
			r.Add(SeverityError, "E_HUMAN_APPROVAL_MISSING", "approval.human",
				"state %q requires a human approval bound to the semantic digest", c.State)
			return
		}

		if !digestPattern.MatchString(c.Approval.Human.Digest) {
			r.Add(SeverityError, "E_APPROVAL_DIGEST_FORMAT", "approval.human.digest",
				"digest %q must look like sha256:<64 hex>", c.Approval.Human.Digest)
		} else if want := SemanticDigest(c); c.Approval.Human.Digest != want {
			r.Add(SeverityError, "E_APPROVAL_STALE", "approval.human.digest",
				"semantic content changed after approval (approved %s, current %s); return the contract to %q and re-approve",
				short(c.Approval.Human.Digest), short(want), StateInReview)
		}

		if len(c.Approval.Human.Affirmed) == 0 {
			r.Add(SeverityError, "E_AFFIRMED_EMPTY", "approval.human.affirmed",
				"a human approval must name the invariants the person actually affirmed")
		}
		affirmed := map[string]bool{}
		for i, id := range c.Approval.Human.Affirmed {
			affirmed[id] = true
			if _, ok := c.InvariantByID(id); !ok {
				r.Add(SeverityError, "E_AFFIRMED_UNKNOWN", fmt.Sprintf("approval.human.affirmed[%d]", i),
					"affirms unknown invariant %q", id)
			}
		}
		// A must invariant nobody affirmed was never judged by a human. That is
		// the exact failure this format exists to prevent.
		for i, inv := range c.Invariants {
			if inv.Criticality == CriticalityMust && !affirmed[inv.ID] && len(c.Approval.Human.Affirmed) > 0 {
				r.Add(SeverityError, "E_MUST_NOT_AFFIRMED", fmt.Sprintf("invariants[%d]", i),
					"invariant %q is criticality must but the approval does not affirm it", inv.ID)
			}
		}

		r.checkRubberStamp(c, opts)
	}

	if c.Approval != nil && c.Approval.Human != nil && c.Approval.Human.Actor == "" {
		r.Add(SeverityError, "E_APPROVAL_ACTOR", "approval.human.actor",
			"an approval without an identity is not an approval")
	}
}

// checkRubberStamp flags an approval that followed the machine attestation too
// quickly to have involved reading. It is a heuristic built from real
// timestamps, not a self-reported timer, and can be disabled in configuration.
func (r *Report) checkRubberStamp(c *Contract, opts Options) {
	if opts.ReviewSecondsPerItem <= 0 {
		return
	}
	if c.Approval == nil || c.Approval.AI == nil || c.Approval.Human == nil {
		return
	}
	aiAt, err := time.Parse(time.RFC3339, c.Approval.AI.At)
	if err != nil {
		return
	}
	humanAt, err := time.Parse(time.RFC3339, c.Approval.Human.At)
	if err != nil {
		return
	}

	items := len(c.Invariants) + len(c.Decisions) + len(c.Intent.ExpectedBehavior)
	if items < 1 {
		items = 1
	}
	threshold := time.Duration(items*opts.ReviewSecondsPerItem) * time.Second
	if floor := time.Duration(opts.ReviewFloorSeconds) * time.Second; threshold < floor {
		threshold = floor
	}

	if elapsed := humanAt.Sub(aiAt); elapsed < threshold {
		r.Add(SeverityWarning, "W_RUBBER_STAMP", "approval.human.at",
			"approved %s after the machine attestation for %d semantic item(s); a review window shorter than %s is hard to defend",
			elapsed.Round(time.Second), items, threshold)
	}
}

func (r *Report) checkBindings(c *Contract, opts Options) {
	if !opts.BindingScannerAvailable {
		r.Add(SeverityWarning, "W_BINDINGS_UNCHECKED", "obligations",
			"no binding scanner for this repository's languages; obligation/test drift is unchecked")
		return
	}

	byObligation := map[string][]TestBinding{}
	declared := map[string]bool{}
	for _, ob := range c.Obligations {
		declared[ob.ID] = true
	}
	for _, b := range opts.Bindings {
		byObligation[b.Obligation] = append(byObligation[b.Obligation], b)
	}

	for i, ob := range c.Obligations {
		if ob.ID == "" {
			continue
		}
		if len(byObligation[ob.ID]) == 0 {
			r.Add(SeverityError, "E_OBLIGATION_UNBOUND", fmt.Sprintf("obligations[%d]", i),
				"obligation %q has no test binding it; declare a checkable scenario or remove it", ob.ID)
		}
	}

	orphans := map[string]bool{}
	for _, b := range opts.Bindings {
		if declared[b.Obligation] || opts.KnownObligations[b.Obligation] {
			continue
		}
		if !orphans[b.Obligation] {
			orphans[b.Obligation] = true
			r.Add(SeverityError, "E_BINDING_ORPHAN", "obligations",
				"test %s binds to undeclared obligation %q (%s:%d)",
				b.Test, b.Obligation, b.File, b.Line)
		}
	}

	seen := map[string]bool{}
	for _, b := range opts.Bindings {
		key := b.Obligation + "\x00" + b.Test
		if seen[key] {
			r.Add(SeverityWarning, "W_BINDING_DUP", "obligations",
				"test %s binds to obligation %q more than once", b.Test, b.Obligation)
			continue
		}
		seen[key] = true
	}
}

// SortFindings orders findings so output is stable across runs.
func (r *Report) SortFindings() {
	sort.SliceStable(r.Findings, func(i, j int) bool {
		a, b := r.Findings[i], r.Findings[j]
		if a.Severity != b.Severity {
			return a.Severity == SeverityError
		}
		if a.Path != b.Path {
			return a.Path < b.Path
		}
		return a.Code < b.Code
	})
}

func checkText(r *Report, path string, i int, s string) {
	p := fmt.Sprintf("%s[%d]", path, i)
	if strings.TrimSpace(s) == "" {
		r.Add(SeverityError, "E_TEXT_EMPTY", p, "entry is empty")
		return
	}
	if placeholder.MatchString(s) {
		r.Add(SeverityError, "E_PLACEHOLDER", p, "placeholder text %q must be replaced with a concrete statement", s)
	}
}

func containsFold(list []string, want string) bool {
	for _, v := range list {
		if strings.EqualFold(strings.TrimSpace(v), want) {
			return true
		}
	}
	return false
}

func short(digest string) string {
	if len(digest) <= 19 {
		return digest
	}
	return digest[:19] + "…"
}
