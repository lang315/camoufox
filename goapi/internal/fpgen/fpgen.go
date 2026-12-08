// Package fpgen draws fingerprints from fpgen's Bayesian network, ported from
// fpgen 1.3.0 by daijro (github.com/scrapfly/fingerprint-generator,
// Apache-2.0), see LICENSE. Fed the same random stream and
// conditions it chooses the same lookup index for every node as Python's
// fpgen, which testdata/fpgen-vectors.json holds it to.
package fpgen

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"

	"github.com/lang315/camoufox/goapi/internal/pyrandom"
)

// beamWidth cuts off values that are far too unlikely or contaminated.
const beamWidth = 1000

// InvalidConstraints, RestrictiveConstraints and InvalidNode are fpgen's
// exceptions of the same names.
type InvalidConstraints struct{ Msg string }

func (e *InvalidConstraints) Error() string { return e.Msg }

type RestrictiveConstraints struct{ Msg string }

func (e *RestrictiveConstraints) Error() string { return e.Msg }

type InvalidNode struct{ Msg string }

func (e *InvalidNode) Error() string { return e.Msg }

// Condition limits one node, or a path inside one such as "screen.width".
type Condition struct {
	key   string
	value any
	pred  func(any) bool
}

// Is requires the node to have this value (a string, bool or int).
func Is(key string, value any) Condition { return Condition{key: key, value: value} }

// Where allows the values pred accepts. pred sees the value decoded from its
// casefolded JSON, so a string arrives lowercase.
func Where(key string, pred func(any) bool) Condition { return Condition{key: key, pred: pred} }

// Entry is one node's lookup index: a drawn one, or a pin for Trace.
type Entry struct{ Node, Index string }

// Sample is a draw in sampling order.
type Sample []Entry

// Result is one value of a traced distribution.
type Result struct {
	Index       string
	Probability float64
}

type prob struct {
	key string
	p   float64
}

// cpt is a conditional probability table: a level per parent, then the
// leaf's values in file order, which the draw depends on.
type cpt struct {
	sub  map[string]*cpt
	leaf []prob
}

func (c *cpt) child(key string) *cpt {
	if c == nil {
		return nil
	}
	return c.sub[key]
}

func (c *cpt) UnmarshalJSON(b []byte) error {
	dec := json.NewDecoder(bytes.NewReader(b))
	if _, err := dec.Token(); err != nil { // {
		return err
	}
	return c.fill(dec)
}

// fill reads the members of an object whose "{" is consumed, and its "}".
func (c *cpt) fill(dec *json.Decoder) error {
	for dec.More() {
		k, err := dec.Token()
		if err != nil {
			return err
		}
		v, err := dec.Token()
		if err != nil {
			return err
		}
		switch x := v.(type) {
		case json.Delim:
			s := &cpt{}
			if err := s.fill(dec); err != nil {
				return err
			}
			if c.sub == nil {
				c.sub = map[string]*cpt{}
			}
			c.sub[k.(string)] = s
		case float64:
			c.leaf = append(c.leaf, prob{k.(string), x})
		default:
			return fmt.Errorf("fpgen: unexpected %v in a probability table", v)
		}
	}
	_, err := dec.Token() // }
	return err
}

type node struct {
	name      string
	parents   []int
	possible  []string
	cpt       cpt
	uniform   []prob
	ancestors []bool
}

// Model is the fingerprint network with its values.
type Model struct {
	nodes   []node
	byName  map[string]int // casefolded name
	refs    []valueRef
	datPath string
}

var (
	loadMu sync.Mutex
	loaded *Model
)

// Load returns the model, reading it once per process. The first call also
// checks values.dat against its pin, and writes it when it is missing; a
// failed load is tried again on the next call, so a full disk is not remembered.
func Load() (*Model, error) {
	loadMu.Lock()
	defer loadMu.Unlock()
	if loaded == nil {
		m, err := load()
		if err != nil {
			return nil, err
		}
		loaded = m
	}
	return loaded, nil
}

func load() (*Model, error) {
	raw, err := unzstd(networkZst)
	if err != nil {
		return nil, fmt.Errorf("fpgen: network: %w", err)
	}
	var def struct {
		Nodes []struct {
			Name           string   `json:"name"`
			ParentNames    []string `json:"parentNames"`
			PossibleValues []string `json:"possibleValues"`
			Probabilities  cpt      `json:"conditionalProbabilities"`
		} `json:"nodes"`
	}
	if err := json.Unmarshal(raw, &def); err != nil {
		return nil, fmt.Errorf("fpgen: network: %w", err)
	}
	m := &Model{nodes: make([]node, len(def.Nodes)), byName: map[string]int{}}
	for i, d := range def.Nodes {
		m.byName[fold(d.Name)] = i
	}
	for i, d := range def.Nodes {
		n := &m.nodes[i]
		n.name, n.possible, n.cpt = d.Name, d.PossibleValues, d.Probabilities
		for _, p := range d.ParentNames {
			pi, ok := m.byName[fold(p)]
			if !ok || pi >= i {
				return nil, fmt.Errorf("fpgen: node %q has parent %q out of sampling order", d.Name, p)
			}
			n.parents = append(n.parents, pi)
		}
		n.ancestors = make([]bool, len(def.Nodes))
		for _, p := range n.parents {
			n.ancestors[p] = true
			for a, yes := range m.nodes[p].ancestors {
				n.ancestors[a] = n.ancestors[a] || yes
			}
		}
		for _, v := range n.possible {
			n.uniform = append(n.uniform, prob{v, 1.0 / float64(len(n.possible))})
		}
	}
	if m.refs, err = loadValueRefs(); err != nil {
		return nil, err
	}
	dir, err := dataDir()
	if err != nil {
		return nil, err
	}
	if m.datPath, err = ensureValues(dir); err != nil {
		return nil, err
	}
	return m, nil
}

// fold is str.casefold.
// shortcut: strings.ToLower is not Python's casefold for a few characters (ß, ligatures), upgrade if a model value ever has one
func fold(s string) string { return strings.ToLower(s) }

// valueSet is a set of lookup indices that keeps insertion order. A bare one
// is fpgen's validation passing a single index as a string, where "in" tests
// for a substring.
type valueSet struct {
	vals   []string
	has    map[string]struct{}
	bare   string
	isBare bool
}

func newSet() *valueSet { return &valueSet{has: map[string]struct{}{}} }

func (s *valueSet) add(v string) {
	if _, ok := s.has[v]; !ok {
		s.has[v] = struct{}{}
		s.vals = append(s.vals, v)
	}
}

func (s *valueSet) contains(v string) bool {
	if s.isBare {
		return strings.Contains(s.bare, v)
	}
	_, ok := s.has[v]
	return ok
}

func singleton(v string) *valueSet {
	s := newSet()
	s.add(v)
	return s
}

// evidence maps node index to its allowed values, in insertion order.
type evidence struct {
	order []int
	sets  map[int]*valueSet
}

func newEvidence() *evidence { return &evidence{sets: map[int]*valueSet{}} }

func (e *evidence) put(i int, s *valueSet) {
	if _, ok := e.sets[i]; !ok {
		e.order = append(e.order, i)
	}
	e.sets[i] = s
}

func (e *evidence) clone() *evidence {
	c := &evidence{order: append([]int(nil), e.order...), sets: make(map[int]*valueSet, len(e.sets))}
	for i, s := range e.sets {
		c.sets[i] = s
	}
	return c
}

func (e *evidence) without(i int) *evidence {
	c := newEvidence()
	for _, j := range e.order {
		if j != i {
			c.put(j, e.sets[j])
		}
	}
	return c
}

// pySum is sum() over floats in CPython 3.12 and later, which compensates
// (Neumaier) instead of adding left to right.
func pySum(xs []prob) float64 {
	f, c := 0.0, 0.0
	for _, e := range xs {
		x := e.p
		t := f + x
		if math.Abs(f) >= math.Abs(x) {
			c += (f - t) + x
		} else {
			c += (x - t) + f
		}
		f = t
	}
	if c != 0 && !math.IsInf(c, 0) && !math.IsNaN(c) {
		f += c
	}
	return f
}

type candidate struct {
	base  []string
	value string
	p     float64
}

// trace is BayesianNetwork.trace: the distribution of target given evidence,
// by beam search, in the order values first appear in the beam.
func (m *Model) trace(target int, ev *evidence) []prob {
	relevant := make([]bool, len(m.nodes))
	relevant[target] = true
	copyAncestors := func(i int) {
		relevant[i] = true
		for a, yes := range m.nodes[i].ancestors {
			relevant[a] = relevant[a] || yes
		}
	}
	copyAncestors(target)
	for _, i := range ev.order {
		copyAncestors(i)
	}

	type assignment struct {
		vals []string
		p    float64
	}
	beam := []assignment{{make([]string, len(m.nodes)), 1.0}}
	for i := range m.nodes {
		if !relevant[i] {
			continue
		}
		n := &m.nodes[i]
		allowed := ev.sets[i]
		var next []candidate
		for _, a := range beam {
			c := &n.cpt
			for _, pi := range n.parents {
				if c = c.child(a.vals[pi]); c == nil {
					break
				}
			}
			var leaf []prob
			if c != nil {
				leaf = c.leaf
			}
			if len(leaf) == 0 {
				leaf = n.uniform
			}
			for _, e := range leaf {
				if (allowed == nil || allowed.contains(e.key)) && e.p > 0 {
					next = append(next, candidate{a.vals, e.key, float64(a.p * e.p)})
				}
			}
		}
		if len(next) == 0 {
			return nil
		}
		if len(next) > beamWidth {
			// heapq.nlargest is a stable sort, descending, cut to the width.
			sort.SliceStable(next, func(x, y int) bool { return next[x].p > next[y].p })
			next = next[:beamWidth]
		}
		beam = make([]assignment, len(next))
		for k, c := range next {
			vals := append([]string(nil), c.base...)
			vals[i] = c.value
			beam[k] = assignment{vals, c.p}
		}
	}

	var dist []prob
	at := map[string]int{}
	total := 0.0
	for _, a := range beam {
		v := a.vals[target]
		if k, ok := at[v]; ok {
			dist[k].p += a.p
		} else {
			at[v] = len(dist)
			dist = append(dist, prob{v, a.p})
		}
		total += a.p
	}
	if total <= 0 {
		return nil
	}
	for k := range dist {
		dist[k].p /= total
	}
	return dist
}

// sampleFrom is sample_value_from_distribution.
func sampleFrom(rng *pyrandom.Random, dist []prob) (string, error) {
	anchor := rng.Random()
	cumulative := 0.0
	for _, e := range dist {
		cumulative += e.p
		if anchor < cumulative {
			return e.key, nil
		}
	}
	if len(dist) == 0 {
		return "", fmt.Errorf("fpgen: empty distribution")
	}
	return dist[0].key, nil
}

// restrict keeps the allowed values of dist and renormalizes; none left gives nil.
func restrict(dist []prob, allowed *valueSet) []prob {
	var kept []prob
	for _, e := range dist {
		if allowed.contains(e.key) {
			kept = append(kept, e)
		}
	}
	if len(kept) == 0 || pySum(kept) <= 0 {
		return nil
	}
	total := pySum(kept)
	for k := range kept {
		kept[k].p /= total
	}
	return kept
}

// consistentSample is generate_consistent_sample.
func (m *Model) consistentSample(rng *pyrandom.Random, ev *evidence) (Sample, error) {
	cur := ev.clone()
	sample := make(Sample, 0, len(m.nodes))
	for i := range m.nodes {
		n := &m.nodes[i]
		var dist []prob
		if allowed, ok := cur.sets[i]; ok {
			dist = restrict(m.trace(i, cur.without(i)), allowed)
			if dist == nil {
				// fpgen walks a Python set here, whose order differs per process;
				// possibleValues order is the one reproducible choice.
				for _, v := range n.possible {
					if allowed.contains(v) {
						dist = append(dist, prob{v, 1.0 / float64(len(allowed.vals))})
					}
				}
			}
		} else {
			dist = m.trace(i, cur)
		}
		v, err := sampleFrom(rng, dist)
		if err != nil {
			return nil, fmt.Errorf("fpgen: %s: %w", n.name, err)
		}
		sample = append(sample, Entry{n.name, v})
		cur.put(i, singleton(v))
	}
	return sample, nil
}

// certainNode is generate_certain_nodes for one target.
func (m *Model) certainNode(rng *pyrandom.Random, ev *evidence, root string) (Sample, error) {
	i := m.byName[fold(root)]
	dist := m.trace(i, ev)
	// The evidence is keyed by real names, so a casefolded root misses it.
	if allowed, ok := ev.sets[i]; ok && m.nodes[i].name == root {
		if dist = restrict(dist, allowed); dist == nil {
			return nil, &RestrictiveConstraints{fmt.Sprintf("Cannot generate fingerprint: No valid values for %s with current conditions.", root)}
		}
	}
	if len(dist) == 0 {
		return nil, &RestrictiveConstraints{fmt.Sprintf("Cannot generate fingerprint: Empty distribution for %s.", root)}
	}
	v, err := sampleFrom(rng, dist)
	if err != nil {
		return nil, err
	}
	return Sample{{root, v}}, nil
}

// targetNode is the casefolded name of the node a target names, as
// _find_roots gives it. fpgen also takes a path inside a node or a prefix of
// several nodes; nothing here asks for either, so both are refused.
func (m *Model) targetNode(target string) (string, error) {
	t := fold(target)
	if _, ok := m.byName[t]; !ok {
		return "", &InvalidNode{fmt.Sprintf(`Unknown node: "%s"`, t)}
	}
	return t, nil
}

// Generate draws a sample under the conditions, in order, as
// Generator().generate does with strict=True. A target names one node and
// draws just that; "" draws them all.
func (m *Model) Generate(rng *pyrandom.Random, conds []Condition, target string) (Sample, error) {
	ev, err := m.buildEvidence(newEvidence(), conds)
	if err != nil {
		return nil, err
	}
	if target == "" {
		return m.consistentSample(rng, ev)
	}
	root, err := m.targetNode(target)
	if err != nil {
		return nil, err
	}
	return m.certainNode(rng, ev, root)
}

// Trace is fpgen.trace: the distribution of one node under the pins and
// conditions, most likely first.
func (m *Model) Trace(target string, conds []Condition, pins []Entry) ([]Result, error) {
	ev := newEvidence()
	for _, p := range pins {
		i, ok := m.byName[fold(p.Node)]
		if !ok {
			return nil, &InvalidNode{fmt.Sprintf("%s is not a valid node", p.Node)}
		}
		ev.put(i, singleton(p.Index))
	}
	// fpgen.trace validates the evidence only when conditions come with the pins.
	if len(conds) > 0 {
		var err error
		if ev, err = m.buildEvidence(ev, conds); err != nil {
			return nil, err
		}
	}
	root, err := m.targetNode(target)
	if err != nil {
		return nil, err
	}
	dist := m.trace(m.byName[root], ev)
	if len(dist) == 0 {
		return nil, &RestrictiveConstraints{fmt.Sprintf("Restraints are too restrictive. No possible values for %s.", root)}
	}
	sort.SliceStable(dist, func(x, y int) bool { return dist[x].p > dist[y].p })
	out := make([]Result, len(dist))
	for k, e := range dist {
		out[k] = Result{e.key, e.p}
	}
	return out, nil
}

// Fingerprint is _make_output_dict: the sample's values, nested by the dots
// in node names.
func (m *Model) Fingerprint(s Sample) (map[string]any, error) {
	indices := make([]string, len(s))
	for k, e := range s {
		indices[k] = e.Index
	}
	texts, err := m.values(indices...)
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	for k, e := range s {
		v, err := decode(texts[k])
		if err != nil {
			return nil, err
		}
		parts := strings.Split(e.Node, ".")
		d := out
		for _, part := range parts[:len(parts)-1] {
			next, ok := d[part]
			if !ok {
				next = map[string]any{}
				d[part] = next
			}
			if d, ok = next.(map[string]any); !ok {
				return nil, fmt.Errorf("fpgen: %s is both a value and a prefix", e.Node)
			}
		}
		d[parts[len(parts)-1]] = v
	}
	return out, nil
}
