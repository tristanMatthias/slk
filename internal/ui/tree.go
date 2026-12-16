package ui

import (
	"slices"
	"strings"
)

// TreeRow is a node of a tree laid out as list rows, with what's needed to
// draw its guides (├─ └─ │). Flatten makes them.
type TreeRow[N any] struct {
	Node    N
	Depth   int    // 0: a root
	Stems   []bool // per ancestor below the roots: │ if it has later siblings
	Last    bool   // the last of its siblings
	HasKids bool
	Folded  bool // its children are hidden
}

// Flatten lays a tree out as rows, depth first, skipping the children of
// folded nodes.
//
//	rows := ui.Flatten(roots, func(n Node) []Node { return n.Kids }, func(n Node) bool { return folded[n.ID] })
func Flatten[N any](roots []N, kids func(N) []N, folded func(N) bool) []TreeRow[N] {
	var out []TreeRow[N]
	var add func(n N, depth int, stems []bool, last bool)
	add = func(n N, depth int, stems []bool, last bool) {
		ks := kids(n)
		f := folded != nil && folded(n)
		out = append(out, TreeRow[N]{Node: n, Depth: depth, Stems: stems, Last: last, HasKids: len(ks) > 0, Folded: f && len(ks) > 0})
		if f {
			return
		}
		inner := stems
		if depth > 0 {
			inner = append(slices.Clone(stems), !last)
		}
		for i, k := range ks {
			add(k, depth+1, inner, i == len(ks)-1)
		}
	}
	for i, r := range roots {
		add(r, 0, nil, i == len(roots)-1)
	}
	return out
}

// Guide is the row's tree guides: ancestors' stems, then its own branch.
// head is for the row's first line; the lines under it continue the stem.
// Roots have none.
func (r TreeRow[N]) Guide(head bool) Line { return TreeGuide(r.Depth, r.Stems, r.Last, head) }

// TreeGuide draws guides for a node depth deep (see TreeRow).
func TreeGuide(depth int, stems []bool, last, head bool) Line {
	if depth == 0 {
		return nil
	}
	var b strings.Builder
	for _, s := range stems {
		b.WriteString(map[bool]string{true: "│  ", false: "   "}[s])
	}
	switch {
	case head && last:
		b.WriteString("└─ ")
	case head:
		b.WriteString("├─ ")
	case last:
		b.WriteString("   ")
	default:
		b.WriteString("│  ")
	}
	return L(S(b.String(), FgS(Border)))
}

// Fold is the ▾/▸ in front of something that folds.
func Fold(folded bool) Seg {
	if folded {
		return S("▸ ", FgS(Blue).Bold(true))
	}
	return S("▾ ", FgS(Blue).Bold(true))
}

// Folds is which groups are folded, by key: a stack, a PR's comments, a
// thread. The zero value isn't usable; make one with Folds{}.
type Folds map[string]bool

// Toggle flips k and says whether it's folded now.
func (f Folds) Toggle(k string) bool { f[k] = !f[k]; return f[k] }

// All folds every key, or if all are folded already, unfolds them; it
// says which it did.
func (f Folds) All(keys []string) bool {
	fold := false
	for _, k := range keys {
		fold = fold || !f[k]
	}
	for _, k := range keys {
		f[k] = fold
	}
	return fold
}
