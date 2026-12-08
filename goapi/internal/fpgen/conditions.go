package fpgen

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// possibilities is _lookup_possibilities(casefold=True): a node's values, as
// casefolded JSON text in model order, mapped to their lookup indices. It is
// nil when name is no node.
type possibilities struct {
	texts  []string
	lookup map[string]string
}

func (m *Model) possibilities(name string) (*possibilities, error) {
	i, ok := m.byName[fold(name)]
	if !ok {
		return nil, nil
	}
	indices := m.nodes[i].possible
	texts, err := m.values(indices...)
	if err != nil {
		return nil, err
	}
	p := &possibilities{lookup: make(map[string]string, len(texts))}
	for k, text := range texts {
		text = fold(text)
		if _, dup := p.lookup[text]; !dup {
			p.texts = append(p.texts, text)
		}
		p.lookup[text] = indices[k]
	}
	return p, nil
}

// lookupRoot is _lookup_root_possibilities: the first node a dotted path
// starts with, and the path left inside it.
func (m *Model) lookupRoot(key string) (string, *possibilities, []string, error) {
	var nested []string
	for key != "" {
		dot := strings.LastIndex(key, ".")
		if dot < 0 {
			break
		}
		key, nested = key[:dot], append(nested, key[dot+1:])
		p, err := m.possibilities(key)
		if err != nil {
			return "", nil, nil, err
		}
		if p != nil {
			for a, b := 0, len(nested)-1; a < b; a, b = a+1, b-1 {
				nested[a], nested[b] = nested[b], nested[a]
			}
			return key, p, nested, nil
		}
	}
	return "", nil, nil, &InvalidNode{fmt.Sprintf("%s is not a valid node", key)}
}

// dumps is orjson.dumps for the values a condition can carry.
func dumps(v any) (string, error) {
	switch x := v.(type) {
	case string:
		var b strings.Builder
		enc := json.NewEncoder(&b)
		enc.SetEscapeHTML(false)
		if err := enc.Encode(x); err != nil {
			return "", err
		}
		return strings.TrimSuffix(b.String(), "\n"), nil
	case bool:
		return strconv.FormatBool(x), nil
	case int:
		return strconv.Itoa(x), nil
	case int64:
		return strconv.FormatInt(x, 10), nil
	}
	return "", fmt.Errorf("fpgen: a condition cannot carry a %T", v)
}

// pyEqual is Python's == on decoded JSON, where 1 == 1.0 == True.
func pyEqual(a, b any) bool {
	switch x := a.(type) {
	case nil:
		return b == nil
	case string:
		y, ok := b.(string)
		return ok && x == y
	case []any:
		y, ok := b.([]any)
		if !ok || len(x) != len(y) {
			return false
		}
		for i := range x {
			if !pyEqual(x[i], y[i]) {
				return false
			}
		}
		return true
	case map[string]any:
		y, ok := b.(map[string]any)
		if !ok || len(x) != len(y) {
			return false
		}
		for k, v := range x {
			w, ok := y[k]
			if !ok || !pyEqual(v, w) {
				return false
			}
		}
		return true
	}
	if i, j, ok := bothInts(a, b); ok {
		return i == j
	}
	f, ok1 := toFloat(a)
	g, ok2 := toFloat(b)
	return ok1 && ok2 && f == g
}

func bothInts(a, b any) (int64, int64, bool) {
	i, ok1 := a.(int64)
	j, ok2 := b.(int64)
	return i, j, ok1 && ok2
}

func toFloat(v any) (float64, bool) {
	switch x := v.(type) {
	case int64:
		return float64(x), true
	case float64:
		return x, true
	case bool:
		if x {
			return 1, true
		}
		return 0, true
	}
	return 0, false
}

// valueAt is _at_path: the value under a path of object keys.
func valueAt(v any, path []string) (any, bool) {
	for _, key := range path {
		obj, ok := v.(map[string]any)
		if !ok {
			return nil, false
		}
		if v, ok = obj[key]; !ok {
			return nil, false
		}
	}
	return v, true
}

// buildEvidence is build_evidence with strict=True. A later condition on a
// node replaces an earlier one, which is how fpgen treats "screen.width" and
// "screen.height".
func (m *Model) buildEvidence(ev *evidence, conds []Condition) (*evidence, error) {
	for _, c := range conds {
		key := fold(c.key)
		poss, err := m.possibilities(key)
		if err != nil {
			return nil, err
		}
		var nested []string
		if poss == nil {
			if key, poss, nested, err = m.lookupRoot(key); err != nil {
				return nil, err
			}
		}
		idx := m.byName[fold(key)]
		name := m.nodes[idx].name
		set := newSet()
		ev.put(idx, set)

		if c.pred != nil {
			if err := m.filter(set, poss, nested, c.pred); err != nil {
				return nil, err
			}
			if len(set.vals) == 0 {
				return nil, &InvalidConstraints{fmt.Sprintf(`The passed function yielded no possible values for "%s"%s`, name, pathSuffix(nested))}
			}
			continue
		}
		text, err := dumps(c.value)
		if err != nil {
			return nil, err
		}
		if nested != nil {
			want, err := decode(fold(text))
			if err != nil {
				return nil, err
			}
			if err := m.filter(set, poss, nested, func(got any) bool { return pyEqual(got, want) }); err != nil {
				return nil, err
			}
			if len(set.vals) == 0 {
				return nil, &InvalidConstraints{fmt.Sprintf(`%s is not a possible value for "%s"%s`, text, name, pathSuffix(nested))}
			}
			continue
		}
		index, ok := poss.lookup[fold(text)]
		if !ok {
			return nil, &InvalidConstraints{fmt.Sprintf(`%s is not a possible value for "%s"`, text, name)}
		}
		set.add(index)
	}
	return ev, m.validate(ev)
}

// pathSuffix words the path inside a node for an error message.
func pathSuffix(nested []string) string {
	if nested == nil {
		return ""
	}
	return fmt.Sprintf(` at "%s"`, strings.Join(nested, "."))
}

// filter adds the lookup index of every possible value of the node (or of
// the path inside it) that keep accepts.
func (m *Model) filter(set *valueSet, poss *possibilities, nested []string, keep func(any) bool) error {
	for _, text := range poss.texts {
		v, err := decode(text)
		if err != nil {
			return err
		}
		if nested != nil {
			var found bool
			if v, found = valueAt(v, nested); !found {
				continue
			}
		}
		if keep(v) {
			set.add(poss.lookup[text])
		}
	}
	return nil
}

// validate is BayesianNetwork.validate_evidence: each constrained node must
// be possible beside the others that are fixed to one value.
func (m *Model) validate(ev *evidence) error {
	if len(ev.order) <= 1 {
		return nil
	}
	for _, i := range ev.order {
		allowed := ev.sets[i]
		fixed := newEvidence()
		var fixedNodes, fixedIndices []string
		for _, j := range ev.order {
			if s := ev.sets[j]; j != i && len(s.vals) == 1 {
				fixed.put(j, &valueSet{bare: s.vals[0], isBare: true})
				fixedNodes = append(fixedNodes, m.nodes[j].name)
				fixedIndices = append(fixedIndices, s.vals[0])
			}
		}
		if len(fixed.order) == 0 {
			continue
		}
		dist := m.trace(i, fixed)
		if len(dist) == 0 {
			continue
		}
		possible := false
		for _, e := range dist {
			if e.p > 0 && allowed.contains(e.key) {
				possible = true
			}
		}
		if possible {
			continue
		}
		shown := allowed.vals
		if len(shown) > 5 {
			shown = shown[:5]
		}
		valueTexts, err := m.values(shown...)
		if err != nil {
			return err
		}
		valuesStr := strings.Join(valueTexts, ", ")
		if len(allowed.vals) > 5 {
			valuesStr += ", ..."
		}
		fixedTexts, err := m.values(fixedIndices...)
		if err != nil {
			return err
		}
		parts := make([]string, len(fixedNodes))
		for k, node := range fixedNodes {
			parts[k] = node + "=" + fixedTexts[k]
		}
		return &RestrictiveConstraints{fmt.Sprintf("Cannot generate fingerprint: %s=(%s) is impossible with constraint: %s", m.nodes[i].name, valuesStr, strings.Join(parts, ", "))}
	}
	return nil
}
