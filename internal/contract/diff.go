package contract

import (
	"fmt"
	"sort"
	"strings"
)

// FieldChange records a scalar field that moved from one value to another.
type FieldChange struct {
	Field string `json:"field"`
	From  string `json:"from"`
	To    string `json:"to"`
}

// ListDelta records the difference between two ordered string lists.
type ListDelta struct {
	Added   []string `json:"added,omitempty"`
	Removed []string `json:"removed,omitempty"`
}

// Empty reports whether nothing changed.
func (l ListDelta) Empty() bool { return len(l.Added) == 0 && len(l.Removed) == 0 }

// ElementChange records a field-level change inside an addressed element.
type ElementChange struct {
	ID      string        `json:"id"`
	Fields  []FieldChange `json:"fields,omitempty"`
	Summary string        `json:"summary,omitempty"`
}

// InvariantDelta is the declarative difference in the semantic core.
type InvariantDelta struct {
	Added   []Invariant     `json:"added,omitempty"`
	Removed []Invariant     `json:"removed,omitempty"`
	Changed []ElementChange `json:"changed,omitempty"`
}

// ObligationDelta is the declarative difference in mechanical evidence scope.
type ObligationDelta struct {
	Added   []Obligation    `json:"added,omitempty"`
	Removed []Obligation    `json:"removed,omitempty"`
	Changed []ElementChange `json:"changed,omitempty"`
}

// SurfaceDelta is the difference for one surface group.
type SurfaceDelta struct {
	Group   string   `json:"group"`
	Added   []string `json:"added,omitempty"`
	Removed []string `json:"removed,omitempty"`
}

// DecisionDelta is the human-judgment difference.
type DecisionDelta struct {
	Added      []Decision `json:"added,omitempty"`
	Removed    []Decision `json:"removed,omitempty"`
	Answered   []Decision `json:"answered,omitempty"`
	Unanswered []Decision `json:"unanswered,omitempty"`
}

// IntentDelta is the difference in stated purpose.
type IntentDelta struct {
	Problem          *FieldChange `json:"problem,omitempty"`
	ExpectedBehavior ListDelta    `json:"expected_behavior"`
	NonGoals         ListDelta    `json:"non_goals"`
}

// Empty reports whether the intent is unchanged.
func (i IntentDelta) Empty() bool {
	return i.Problem == nil && i.ExpectedBehavior.Empty() && i.NonGoals.Empty()
}

// Delta is the full declarative difference between two contracts. It is
// computed from artifacts only — never from a diff of the implementation.
type Delta struct {
	BaseLabel string `json:"base"`
	ID        string `json:"id"`

	Title *FieldChange `json:"title,omitempty"`
	State *FieldChange `json:"state,omitempty"`
	Tier  *FieldChange `json:"tier,omitempty"`

	Intent      IntentDelta     `json:"intent"`
	Invariants  InvariantDelta  `json:"invariants"`
	Obligations ObligationDelta `json:"obligations"`
	Surfaces    []SurfaceDelta  `json:"surfaces,omitempty"`
	Decisions   DecisionDelta   `json:"decisions,omitempty"`

	// ApprovalInvalidated is set when the head contract carries a human
	// approval that no longer matches its semantic content.
	ApprovalInvalidated bool   `json:"approval_invalidated,omitempty"`
	ApprovalReason      string `json:"approval_reason,omitempty"`
}

// Empty reports whether base and head are declaratively identical.
func (d *Delta) Empty() bool {
	return d.Title == nil && d.State == nil && d.Tier == nil &&
		d.Intent.Empty() && d.InvariantEmpty() && d.ObligationEmpty() &&
		len(d.Surfaces) == 0 && d.decisionEmpty() && !d.ApprovalInvalidated
}

// InvariantEmpty reports whether no invariant changed.
func (d *Delta) InvariantEmpty() bool {
	return len(d.Invariants.Added) == 0 && len(d.Invariants.Removed) == 0 && len(d.Invariants.Changed) == 0
}

// ObligationEmpty reports whether no obligation changed.
func (d *Delta) ObligationEmpty() bool {
	return len(d.Obligations.Added) == 0 && len(d.Obligations.Removed) == 0 && len(d.Obligations.Changed) == 0
}

func (d *Delta) decisionEmpty() bool {
	return len(d.Decisions.Added) == 0 && len(d.Decisions.Removed) == 0 &&
		len(d.Decisions.Answered) == 0 && len(d.Decisions.Unanswered) == 0
}

// Compute returns the declarative difference between base and head.
func Compute(base, head *Contract, baseLabel string) *Delta {
	d := &Delta{BaseLabel: baseLabel, ID: head.ID}

	if base.Title != "" && base.Title != head.Title {
		d.Title = &FieldChange{Field: "title", From: base.Title, To: head.Title}
	}
	if base.Risk.Tier != "" && base.Risk.Tier != head.Risk.Tier {
		d.Tier = &FieldChange{Field: "risk.tier", From: string(base.Risk.Tier), To: string(head.Risk.Tier)}
	}
	if base.State != "" && base.State != head.State {
		d.State = &FieldChange{Field: "state", From: string(base.State), To: string(head.State)}
	}

	if base.Intent.Problem != head.Intent.Problem {
		d.Intent.Problem = &FieldChange{Field: "intent.problem", From: base.Intent.Problem, To: head.Intent.Problem}
	}
	if a, r := diffStrings(base.Intent.ExpectedBehavior, head.Intent.ExpectedBehavior); len(a)+len(r) > 0 {
		d.Intent.ExpectedBehavior = ListDelta{Added: a, Removed: r}
	}
	if a, r := diffStrings(base.Intent.NonGoals, head.Intent.NonGoals); len(a)+len(r) > 0 {
		d.Intent.NonGoals = ListDelta{Added: a, Removed: r}
	}

	d.Invariants = diffInvariants(base.Invariants, head.Invariants)
	d.Obligations = diffObligations(base.Obligations, head.Obligations)
	d.Surfaces = diffSurfaces(base.Surfaces, head.Surfaces)
	d.Decisions = diffDecisions(base.Decisions, head.Decisions)

	if head.Approval != nil && head.Approval.Human != nil && head.Approval.Human.Digest != "" &&
		head.Approval.Human.Digest != SemanticDigest(head) {
		d.ApprovalInvalidated = true
		if base.ApprovalIsCurrent() && SemanticDigest(base) != SemanticDigest(head) {
			d.ApprovalReason = "approved semantic content changed after approval"
		} else {
			d.ApprovalReason = "approval digest does not match current semantic content"
		}
	}

	return d
}

// Markdown renders the delta as the review surface. This output is designed to
// be pasted into a pull request body: it is what a reviewer reads instead of
// reading the implementation.
func (d *Delta) Markdown() string {
	var b strings.Builder

	fmt.Fprintf(&b, "## Declarative delta — `%s`\n\n", d.ID)
	if d.BaseLabel != "" {
		fmt.Fprintf(&b, "<sub>base: `%s`</sub>\n\n", d.BaseLabel)
	}

	if d.Empty() {
		b.WriteString("_No declarative change._\n")
		return b.String()
	}

	if d.ApprovalInvalidated {
		fmt.Fprintf(&b, "> ⚠️ **Human approval invalidated** — %s.\n\n", d.ApprovalReason)
	}

	var summary []string
	if n := len(d.Invariants.Added) + len(d.Invariants.Removed) + len(d.Invariants.Changed); n > 0 {
		summary = append(summary, fmt.Sprintf("%d invariant(s) changed", n))
	}
	if n := len(d.Obligations.Added) + len(d.Obligations.Removed) + len(d.Obligations.Changed); n > 0 {
		summary = append(summary, fmt.Sprintf("%d obligation(s) changed", n))
	}
	if d.Tier != nil {
		summary = append(summary, fmt.Sprintf("risk `%s` → `%s`", d.Tier.From, d.Tier.To))
	}
	if d.State != nil {
		summary = append(summary, fmt.Sprintf("state `%s` → `%s`", d.State.From, d.State.To))
	}
	if len(summary) > 0 {
		b.WriteString("**What moved:** " + strings.Join(summary, " · ") + "\n\n")
	}

	if d.Tier != nil || d.State != nil || d.Title != nil {
		b.WriteString("### Contract\n\n")
		writeField(&b, d.State)
		writeField(&b, d.Tier)
		writeField(&b, d.Title)
		b.WriteString("\n")
	}

	if !d.Intent.Empty() {
		b.WriteString("### Intent\n\n")
		if d.Intent.Problem != nil {
			fmt.Fprintf(&b, "- problem: %s\n  → %s\n", quote(d.Intent.Problem.From), quote(d.Intent.Problem.To))
		}
		writeList(&b, "expected behaviour", d.Intent.ExpectedBehavior)
		writeList(&b, "non-goal", d.Intent.NonGoals)
		b.WriteString("\n")
	}

	if !d.InvariantEmpty() {
		b.WriteString("### Invariants\n\n")
		for _, inv := range d.Invariants.Added {
			fmt.Fprintf(&b, "- `+` **%s** (%s) — %s\n", inv.ID, inv.Criticality, quote(inv.Statement))
		}
		for _, inv := range d.Invariants.Removed {
			fmt.Fprintf(&b, "- `-` **%s** (%s) — %s\n", inv.ID, inv.Criticality, quote(inv.Statement))
		}
		for _, ch := range d.Invariants.Changed {
			fmt.Fprintf(&b, "- `~` **%s**\n", ch.ID)
			for _, f := range ch.Fields {
				fmt.Fprintf(&b, "  - %s: %s → %s\n", f.Field, quote(f.From), quote(f.To))
			}
		}
		b.WriteString("\n")
	}

	if !d.ObligationEmpty() {
		b.WriteString("### Obligations\n\n")
		for _, ob := range d.Obligations.Added {
			fmt.Fprintf(&b, "- `+` **%s** → %s · %s — %s\n", ob.ID, ob.Invariant, ob.Level, quote(ob.Scenario))
		}
		for _, ob := range d.Obligations.Removed {
			fmt.Fprintf(&b, "- `-` **%s** → %s · %s — %s\n", ob.ID, ob.Invariant, ob.Level, quote(ob.Scenario))
		}
		for _, ch := range d.Obligations.Changed {
			fmt.Fprintf(&b, "- `~` **%s**\n", ch.ID)
			for _, f := range ch.Fields {
				fmt.Fprintf(&b, "  - %s: %s → %s\n", f.Field, quote(f.From), quote(f.To))
			}
		}
		b.WriteString("\n")
	}

	if len(d.Surfaces) > 0 {
		b.WriteString("### Surfaces\n\n")
		for _, s := range d.Surfaces {
			if len(s.Added) == 0 && len(s.Removed) == 0 {
				continue
			}
			for _, v := range s.Added {
				fmt.Fprintf(&b, "- `+` %s: `%s`\n", s.Group, v)
			}
			for _, v := range s.Removed {
				fmt.Fprintf(&b, "- `-` %s: `%s`\n", s.Group, v)
			}
		}
		b.WriteString("\n")
	}

	if !d.decisionEmpty() {
		b.WriteString("### Human decisions\n\n")
		for _, dec := range d.Decisions.Added {
			fmt.Fprintf(&b, "- `+` **%s** %s\n", dec.ID, quote(dec.Question))
			if dec.Chosen != "" {
				fmt.Fprintf(&b, "  - decided: `%s`\n", dec.Chosen)
			}
		}
		for _, dec := range d.Decisions.Answered {
			fmt.Fprintf(&b, "- `✓` **%s** %s → `%s`\n", dec.ID, quote(dec.Question), dec.Chosen)
		}
		for _, dec := range d.Decisions.Unanswered {
			fmt.Fprintf(&b, "- `?` **%s** %s — **unanswered**\n", dec.ID, quote(dec.Question))
		}
		for _, dec := range d.Decisions.Removed {
			fmt.Fprintf(&b, "- `-` **%s** %s\n", dec.ID, quote(dec.Question))
		}
		b.WriteString("\n")
	}

	return b.String()
}

func writeField(b *strings.Builder, f *FieldChange) {
	if f == nil {
		return
	}
	fmt.Fprintf(b, "- %s: `%s` → `%s`\n", f.Field, f.From, f.To)
}

func writeList(b *strings.Builder, label string, l ListDelta) {
	for _, v := range l.Added {
		fmt.Fprintf(b, "- `+` %s: %s\n", label, quote(v))
	}
	for _, v := range l.Removed {
		fmt.Fprintf(b, "- `-` %s: %s\n", label, quote(v))
	}
}

func quote(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "_(empty)_"
	}
	return "\"" + s + "\""
}

func diffStrings(base, head []string) (added, removed []string) {
	baseSet := map[string]bool{}
	for _, v := range base {
		baseSet[strings.TrimSpace(v)] = true
	}
	headSet := map[string]bool{}
	for _, v := range head {
		v = strings.TrimSpace(v)
		headSet[v] = true
		if !baseSet[v] {
			added = append(added, v)
		}
	}
	for _, v := range base {
		v = strings.TrimSpace(v)
		if !headSet[v] {
			removed = append(removed, v)
		}
	}
	return dedupe(added), dedupe(removed)
}

func dedupe(in []string) []string {
	seen := map[string]bool{}
	out := in[:0:0]
	for _, v := range in {
		if seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}

func diffInvariants(base, head []Invariant) InvariantDelta {
	var d InvariantDelta
	baseByID := map[string]Invariant{}
	for _, v := range base {
		baseByID[v.ID] = v
	}
	headByID := map[string]Invariant{}
	for _, v := range head {
		headByID[v.ID] = v
	}

	for _, h := range head {
		b, ok := baseByID[h.ID]
		if !ok {
			d.Added = append(d.Added, h)
			continue
		}
		var fields []FieldChange
		if b.Statement != h.Statement {
			fields = append(fields, FieldChange{Field: "statement", From: b.Statement, To: h.Statement})
		}
		if b.Criticality != h.Criticality {
			fields = append(fields, FieldChange{Field: "criticality", From: string(b.Criticality), To: string(h.Criticality)})
		}
		if b.Rationale != h.Rationale {
			fields = append(fields, FieldChange{Field: "rationale", From: b.Rationale, To: h.Rationale})
		}
		if len(fields) > 0 {
			d.Changed = append(d.Changed, ElementChange{ID: h.ID, Fields: fields})
		}
	}
	for _, b := range base {
		if _, ok := headByID[b.ID]; !ok {
			d.Removed = append(d.Removed, b)
		}
	}
	sort.Slice(d.Added, func(i, j int) bool { return d.Added[i].ID < d.Added[j].ID })
	sort.Slice(d.Removed, func(i, j int) bool { return d.Removed[i].ID < d.Removed[j].ID })
	sort.Slice(d.Changed, func(i, j int) bool { return d.Changed[i].ID < d.Changed[j].ID })
	return d
}

func diffObligations(base, head []Obligation) ObligationDelta {
	var d ObligationDelta
	baseByID := map[string]Obligation{}
	for _, v := range base {
		baseByID[v.ID] = v
	}
	headByID := map[string]Obligation{}
	for _, v := range head {
		headByID[v.ID] = v
	}

	for _, h := range head {
		b, ok := baseByID[h.ID]
		if !ok {
			d.Added = append(d.Added, h)
			continue
		}
		var fields []FieldChange
		if b.Invariant != h.Invariant {
			fields = append(fields, FieldChange{Field: "invariant", From: b.Invariant, To: h.Invariant})
		}
		if b.Level != h.Level {
			fields = append(fields, FieldChange{Field: "level", From: string(b.Level), To: string(h.Level)})
		}
		if b.Scenario != h.Scenario {
			fields = append(fields, FieldChange{Field: "scenario", From: b.Scenario, To: h.Scenario})
		}
		if len(fields) > 0 {
			d.Changed = append(d.Changed, ElementChange{ID: h.ID, Fields: fields})
		}
	}
	for _, b := range base {
		if _, ok := headByID[b.ID]; !ok {
			d.Removed = append(d.Removed, b)
		}
	}
	sort.Slice(d.Added, func(i, j int) bool { return d.Added[i].ID < d.Added[j].ID })
	sort.Slice(d.Removed, func(i, j int) bool { return d.Removed[i].ID < d.Removed[j].ID })
	sort.Slice(d.Changed, func(i, j int) bool { return d.Changed[i].ID < d.Changed[j].ID })
	return d
}

func diffSurfaces(base, head Surfaces) []SurfaceDelta {
	groups := []struct {
		name string
		a, b []string
	}{
		{"components", base.Components, head.Components},
		{"apis", base.APIs, head.APIs},
		{"data", base.Data, head.Data},
		{"config", base.Config, head.Config},
		{"dependencies", base.Dependencies, head.Dependencies},
	}
	var out []SurfaceDelta
	for _, g := range groups {
		a, r := diffStrings(g.a, g.b)
		if len(a)+len(r) == 0 {
			continue
		}
		out = append(out, SurfaceDelta{Group: g.name, Added: a, Removed: r})
	}
	return out
}

func diffDecisions(base, head []Decision) DecisionDelta {
	var d DecisionDelta
	baseByID := map[string]Decision{}
	for _, v := range base {
		baseByID[v.ID] = v
	}
	headByID := map[string]Decision{}
	for _, v := range head {
		headByID[v.ID] = v
	}

	for _, h := range head {
		b, ok := baseByID[h.ID]
		if !ok {
			d.Added = append(d.Added, h)
			if h.Chosen == "" {
				d.Unanswered = append(d.Unanswered, h)
			}
			continue
		}
		if b.Chosen == "" && h.Chosen != "" {
			d.Answered = append(d.Answered, h)
		}
		if b.Chosen != "" && h.Chosen == "" {
			d.Unanswered = append(d.Unanswered, h)
		}
	}
	for _, b := range base {
		if _, ok := headByID[b.ID]; !ok {
			d.Removed = append(d.Removed, b)
		}
	}
	sort.Slice(d.Added, func(i, j int) bool { return d.Added[i].ID < d.Added[j].ID })
	sort.Slice(d.Removed, func(i, j int) bool { return d.Removed[i].ID < d.Removed[j].ID })
	sort.Slice(d.Answered, func(i, j int) bool { return d.Answered[i].ID < d.Answered[j].ID })
	return d
}
