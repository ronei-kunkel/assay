// Package contract defines the Change Contract: the declarative artifact that
// is the review surface for a changeset.
//
// The contract declares intent, invariants and test obligations. It never
// declares how the change is implemented — that is the machine's job.
package contract

const (
	// APIVersion is the only document version this binary understands.
	APIVersion = "assay.dev/v1alpha1"

	// Kind is the only document kind accepted as a change contract.
	Kind = "ChangeContract"

	// SchemaRelPath is where `assay init` writes the JSON Schema consumed by
	// editors (yaml-language-server) for autocomplete and inline validation.
	SchemaRelPath = ".assay/schema.json"

	// DefaultContractsDir is where contracts are accumulated.
	DefaultContractsDir = "changes"
)

// State is the lifecycle position of a contract. The workflow is a state
// machine: each transition is guarded by artifacts that must exist first.
type State string

const (
	StateDraft        State = "draft"
	StateInReview     State = "in_review"
	StateApproved     State = "approved"
	StateImplementing State = "implementing"
	StateVerified     State = "verified"
	StateReconciled   State = "reconciled"
	StateMerged       State = "merged"
	StateAbandoned    State = "abandoned"
)

var stateOrder = map[State]int{
	StateDraft:        0,
	StateInReview:     1,
	StateApproved:     2,
	StateImplementing: 3,
	StateVerified:     4,
	StateReconciled:   5,
	StateMerged:       6,
	StateAbandoned:    -1,
}

// Valid reports whether s is a known state.
func (s State) Valid() bool {
	_, ok := stateOrder[s]
	return ok
}

// Active reports whether the contract is currently authorising work.
func (s State) Active() bool {
	switch s {
	case StateApproved, StateImplementing, StateVerified, StateReconciled:
		return true
	}
	return false
}

// AtLeast reports whether s is at or beyond other in the lifecycle. Abandoned
// is never at least anything.
func (s State) AtLeast(other State) bool {
	if s == StateAbandoned {
		return false
	}
	o, ok := stateOrder[other]
	if !ok {
		return false
	}
	return stateOrder[s] >= o
}

// Tier is the risk classification that drives how much evidence a changeset
// must produce before it may be released.
type Tier string

const (
	TierLow    Tier = "low"
	TierMedium Tier = "medium"
	TierHigh   Tier = "high"
)

// Valid reports whether t is a known tier.
func (t Tier) Valid() bool { return t == TierLow || t == TierMedium || t == TierHigh }

// Criticality marks whether an invariant is negotiable.
type Criticality string

const (
	CriticalityMust   Criticality = "must"
	CriticalityShould Criticality = "should"
)

// Valid reports whether c is a known criticality.
func (c Criticality) Valid() bool {
	return c == CriticalityMust || c == CriticalityShould
}

// Level is the kind of evidence an obligation demands.
type Level string

const (
	LevelUnit        Level = "unit"
	LevelIntegration Level = "integration"
	LevelContract    Level = "contract"
	LevelE2E         Level = "e2e"
	LevelSecurity    Level = "security"
	LevelPerformance Level = "performance"
	LevelManual      Level = "manual"
)

// Valid reports whether l is a known level.
func (l Level) Valid() bool {
	switch l {
	case LevelUnit, LevelIntegration, LevelContract, LevelE2E,
		LevelSecurity, LevelPerformance, LevelManual:
		return true
	}
	return false
}

// Contract is the whole declarative artifact.
//
// Field classification matters and is enforced:
//
//	semantic   — intent, invariants, risk tier, decisions. Only a human may
//	             affirm these; they are covered by the approval digest.
//	mechanical — surfaces, obligations, verification. Derived by the machine
//	             and reverified; editing them never invalidates a human
//	             affirmation.
type Contract struct {
	APIVersion string `yaml:"apiVersion" json:"apiVersion"`
	Kind       string `yaml:"kind" json:"kind"`
	ID         string `yaml:"id" json:"id"`
	Title      string `yaml:"title" json:"title"`
	State      State  `yaml:"state" json:"state"`
	Meta       Meta   `yaml:"meta,omitempty" json:"meta,omitempty"`

	Risk        Risk          `yaml:"risk" json:"risk"`
	Intent      Intent        `yaml:"intent" json:"intent"`
	Surfaces    Surfaces      `yaml:"surfaces,omitempty" json:"surfaces,omitempty"`
	Invariants  []Invariant   `yaml:"invariants" json:"invariants"`
	Obligations []Obligation  `yaml:"obligations" json:"obligations"`
	Decisions   []Decision    `yaml:"decisions,omitempty" json:"decisions,omitempty"`
	Waivers     []Waiver      `yaml:"waivers,omitempty" json:"waivers,omitempty"`
	Observab    Observability `yaml:"observability,omitempty" json:"observability,omitempty"`
	Rollout     Rollout       `yaml:"rollout,omitempty" json:"rollout,omitempty"`

	Verification Verification `yaml:"verification,omitempty" json:"verification,omitempty"`
	Approval     *Approval    `yaml:"approval,omitempty" json:"approval,omitempty"`
}

// Meta carries non-semantic provenance.
type Meta struct {
	CreatedAt string `yaml:"created_at,omitempty" json:"created_at,omitempty"`
	Author    string `yaml:"author,omitempty" json:"author,omitempty"`
}

// Risk describes exposure. Dimensions are free-form but should be drawn from a
// small vocabulary: money, data-integrity, pii, availability, security.
type Risk struct {
	Tier       Tier     `yaml:"tier" json:"tier"`
	Dimensions []string `yaml:"dimensions,omitempty" json:"dimensions,omitempty"`
}

// Intent is the semantic core: what problem, what observable change, what is
// explicitly out of scope. A reviewer should be able to approve this without
// reading any code.
type Intent struct {
	Problem          string   `yaml:"problem" json:"problem"`
	ExpectedBehavior []string `yaml:"expected_behavior" json:"expected_behavior"`
	NonGoals         []string `yaml:"non_goals,omitempty" json:"non_goals,omitempty"`
}

// Surfaces are the externally observable artifacts the change touches. They
// are mechanical: derived from the impact graph and reverified, never trusted
// from declaration alone.
type Surfaces struct {
	Components   []string `yaml:"components,omitempty" json:"components,omitempty"`
	APIs         []string `yaml:"apis,omitempty" json:"apis,omitempty"`
	Data         []string `yaml:"data,omitempty" json:"data,omitempty"`
	Config       []string `yaml:"config,omitempty" json:"config,omitempty"`
	Dependencies []string `yaml:"dependencies,omitempty" json:"dependencies,omitempty"`
}

// Empty reports whether no surface is declared.
func (s Surfaces) Empty() bool {
	return len(s.Components) == 0 && len(s.APIs) == 0 && len(s.Data) == 0 &&
		len(s.Config) == 0 && len(s.Dependencies) == 0
}

// Invariant is a statement that must never stop being true. Invariants are the
// unit of human judgment: everything else derives from them.
type Invariant struct {
	ID          string      `yaml:"id" json:"id"`
	Criticality Criticality `yaml:"criticality" json:"criticality"`
	Statement   string      `yaml:"statement" json:"statement"`
	Rationale   string      `yaml:"rationale,omitempty" json:"rationale,omitempty"`
}

// Obligation is a concrete, checkable scenario that demonstrates an invariant.
// The unit of evidence is the obligation, not the test: one obligation may be
// bound to several tests at different levels.
type Obligation struct {
	ID        string   `yaml:"id" json:"id"`
	Invariant string   `yaml:"invariant" json:"invariant"`
	Level     Level    `yaml:"level" json:"level"`
	Scenario  string   `yaml:"scenario" json:"scenario"`
	Notes     string   `yaml:"notes,omitempty" json:"notes,omitempty"`
	Tags      []string `yaml:"tags,omitempty" json:"tags,omitempty"`
}

// Decision is a product question that only a human may answer. The AI raises
// it; the answer is part of the signed semantic content.
type Decision struct {
	ID          string   `yaml:"id" json:"id"`
	Question    string   `yaml:"question" json:"question"`
	Options     []string `yaml:"options,omitempty" json:"options,omitempty"`
	Chosen      string   `yaml:"chosen,omitempty" json:"chosen,omitempty"`
	RaisedBy    string   `yaml:"raised_by,omitempty" json:"raised_by,omitempty"`
	RaisedAt    string   `yaml:"raised_at,omitempty" json:"raised_at,omitempty"`
	AnsweredBy  string   `yaml:"answered_by,omitempty" json:"answered_by,omitempty"`
	AnsweredAt  string   `yaml:"answered_at,omitempty" json:"answered_at,omitempty"`
	Consequence string   `yaml:"consequence,omitempty" json:"consequence,omitempty"`
}

// Observability declares what must be visible once the change is live.
type Observability struct {
	Metrics []string `yaml:"metrics,omitempty" json:"metrics,omitempty"`
	Alerts  []string `yaml:"alerts,omitempty" json:"alerts,omitempty"`
	Logs    []string `yaml:"logs,omitempty" json:"logs,omitempty"`
}

// Rollout declares how the change reaches production and how it is undone.
type Rollout struct {
	Strategy string `yaml:"strategy,omitempty" json:"strategy,omitempty"`
	Rollback string `yaml:"rollback,omitempty" json:"rollback,omitempty"`
}

// Waiver is a human decision to accept a surviving mutant at a location. It is
// semantic content: accepting evidence you did not get is a judgement, and it
// must be signed like any other.
type Waiver struct {
	ID       string `yaml:"id" json:"id"`
	Location string `yaml:"location" json:"location"`
	Reason   string `yaml:"reason" json:"reason"`
	By       string `yaml:"by" json:"by"`
	At       string `yaml:"at,omitempty" json:"at,omitempty"`
}

// Verdict is the outcome of applying a tier policy to evidence.
type Verdict string

const (
	VerdictPass Verdict = "pass"
	VerdictFail Verdict = "fail"
)

// Valid reports whether v is a known verdict.
func (v Verdict) Valid() bool { return v == VerdictPass || v == VerdictFail }

// Check is one static check that actually ran. The name is the tool name, never
// a category: calling `go vet` a SAST would be a lie.
type Check struct {
	Name     string `yaml:"name" json:"name"`
	Status   string `yaml:"status" json:"status"`
	Findings int    `yaml:"findings,omitempty" json:"findings,omitempty"`
	Detail   string `yaml:"detail,omitempty" json:"detail,omitempty"`
}

// Verification records machine-produced evidence. Everything here is
// mechanical: filled in by `assay verify`, rechecked by `assay evidence verify`.
type Verification struct {
	Policy   Tier      `yaml:"policy,omitempty" json:"policy,omitempty"`
	Verdict  Verdict   `yaml:"verdict,omitempty" json:"verdict,omitempty"`
	Coverage *Coverage `yaml:"coverage,omitempty" json:"coverage,omitempty"`
	Mutation *Mutation `yaml:"mutation,omitempty" json:"mutation,omitempty"`
	Checks   []Check   `yaml:"checks,omitempty" json:"checks,omitempty"`
	Evidence *Evidence `yaml:"evidence,omitempty" json:"evidence,omitempty"`
}

// Coverage is the share of changed lines exercised by the selected tests.
type Coverage struct {
	ChangedLines float64 `yaml:"changed_lines" json:"changed_lines"`
	Source       string  `yaml:"source,omitempty" json:"source,omitempty"`
}

// Mutation is the measured sensitivity of the selected tests, scoped to the
// changed lines. This is the number that replaces "trust me".
type Mutation struct {
	Scope      string  `yaml:"scope" json:"scope"`
	Score      float64 `yaml:"score" json:"score"`
	Killed     int     `yaml:"killed" json:"killed"`
	Survived   int     `yaml:"survived" json:"survived"`
	Justified  int     `yaml:"justified,omitempty" json:"justified,omitempty"`
	Untested   int     `yaml:"untested,omitempty" json:"untested,omitempty"`
	Comparator string  `yaml:"comparator,omitempty" json:"comparator,omitempty"`
}

// Evidence points at an immutable bundle bound to a tree.
type Evidence struct {
	Bundle string `yaml:"bundle,omitempty" json:"bundle,omitempty"`
	Digest string `yaml:"digest,omitempty" json:"digest,omitempty"`
	Tree   string `yaml:"tree,omitempty" json:"tree,omitempty"`
	At     string `yaml:"at,omitempty" json:"at,omitempty"`
}

// Approval records the two signatures that make a contract releasable.
type Approval struct {
	AI    *AIAttestation `yaml:"ai,omitempty" json:"ai,omitempty"`
	Human *HumanApproval `yaml:"human,omitempty" json:"human,omitempty"`
}

// AIAttestation is what the machine did before asking for a human decision.
type AIAttestation struct {
	Actor       string `yaml:"actor" json:"actor"`
	At          string `yaml:"at" json:"at"`
	Attestation string `yaml:"attestation,omitempty" json:"attestation,omitempty"`
	Digest      string `yaml:"digest,omitempty" json:"digest,omitempty"`
}

// HumanApproval binds a person to the exact semantic content they affirmed.
// The digest covers the semantic projection only: editing mechanical fields
// after approval does not silently extend the human's endorsement, but editing
// intent or an invariant invalidates it.
type HumanApproval struct {
	Actor    string   `yaml:"actor" json:"actor"`
	At       string   `yaml:"at" json:"at"`
	Affirmed []string `yaml:"affirmed,omitempty" json:"affirmed,omitempty"`
	Digest   string   `yaml:"digest" json:"digest"`
}

// TestBinding is a discovered link between a declared obligation and a test in
// the repository. Bindings are produced by scanning the code (the code declares
// the link), never by the contract itself.
type TestBinding struct {
	Obligation string `yaml:"obligation" json:"obligation"`
	Test       string `yaml:"test" json:"test"`
	File       string `yaml:"file" json:"file"`
	Line       int    `yaml:"line" json:"line"`
}

// InvariantByID returns the invariant with the given id.
func (c *Contract) InvariantByID(id string) (*Invariant, bool) {
	for i := range c.Invariants {
		if c.Invariants[i].ID == id {
			return &c.Invariants[i], true
		}
	}
	return nil, false
}

// ObligationsOf returns every obligation that demonstrates the given invariant.
func (c *Contract) ObligationsOf(invariantID string) []Obligation {
	var out []Obligation
	for _, o := range c.Obligations {
		if o.Invariant == invariantID {
			out = append(out, o)
		}
	}
	return out
}
