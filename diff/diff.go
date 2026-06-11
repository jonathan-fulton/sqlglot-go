// Package diff is a port of Python sqlglot/diff.py: a semantic diff between
// two expression trees, computed with the Change Distiller algorithm.
package diff

import (
	"sort"

	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/generator"
)

// Edit is one step of the edit script: Insert, Remove, Move, Update or Keep.
type Edit interface{ isEdit() }

// Insert indicates that a new node has been inserted.
type Insert struct{ Expression *exp.Expression }

// Remove indicates that an existing node has been removed.
type Remove struct{ Expression *exp.Expression }

// Move indicates that an existing node's position within the tree has changed.
type Move struct{ Source, Target *exp.Expression }

// Update indicates that an existing node has been updated.
type Update struct{ Source, Target *exp.Expression }

// Keep indicates that an existing node hasn't been changed.
type Keep struct{ Source, Target *exp.Expression }

func (Insert) isEdit() {}
func (Remove) isEdit() {}
func (Move) isEdit()   {}
func (Update) isEdit() {}
func (Keep) isEdit()   {}

// Matching is a pre-matched (source, target) node pair.
type Matching struct{ Source, Target *exp.Expression }

// Options mirrors the keyword arguments of diff.diff / ChangeDistiller.
type Options struct {
	// Matchings is the list of pre-matched node pairs which is used to help
	// the algorithm's heuristics produce better results for subtrees that are
	// known by a caller to be matching. Expression references must refer to
	// the same node objects that are referenced in the source/target trees.
	Matchings []Matching
	// DeltaOnly excludes all Keep nodes from the diff.
	DeltaOnly bool
	// F and T are the ChangeDistiller similarity thresholds (default 0.6).
	F, T *float64
	// Dialect is used to generate SQL when computing node similarity.
	Dialect string
}

// Diff is a port of diff.diff: returns the list of changes between the source
// and the target expressions, as a sequence of steps needed to transform the
// source expression tree into the target one.
func Diff(source, target *exp.Expression, opts Options) ([]Edit, error) {
	// If the source and target have any shared nodes, the parent hierarchies
	// would be inaccurate, so work on copies (Python also copies when a tree
	// contains duplicate object references).
	var sourceNodes, targetNodes []*exp.Expression
	source.Walk(true, func(n *exp.Expression) bool { sourceNodes = append(sourceNodes, n); return true })
	target.Walk(true, func(n *exp.Expression) bool { targetNodes = append(targetNodes, n); return true })

	sourceIDs := make(map[*exp.Expression]bool, len(sourceNodes))
	for _, n := range sourceNodes {
		sourceIDs[n] = true
	}
	targetIDs := make(map[*exp.Expression]bool, len(targetNodes))
	for _, n := range targetNodes {
		targetIDs[n] = true
	}
	shared := false
	for n := range sourceIDs {
		if targetIDs[n] {
			shared = true
			break
		}
	}
	copy := len(sourceNodes) != len(sourceIDs) || len(targetNodes) != len(targetIDs) || shared

	sourceCopy, targetCopy := source, target
	matchings := opts.Matchings
	if copy {
		sourceCopy = source.Copy()
		targetCopy = target.Copy()

		if len(matchings) > 0 {
			sourceMapping := computeNodeMappings(sourceNodes, walkNodes(sourceCopy))
			targetMapping := computeNodeMappings(targetNodes, walkNodes(targetCopy))
			remapped := make([]Matching, 0, len(matchings))
			for _, m := range matchings {
				remapped = append(remapped, Matching{
					Source: sourceMapping[m.Source],
					Target: targetMapping[m.Target],
				})
			}
			matchings = remapped
		}
	}

	d, err := newChangeDistiller(opts)
	if err != nil {
		return nil, err
	}
	return d.diff(sourceCopy, targetCopy, matchings, opts.DeltaOnly)
}

func walkNodes(e *exp.Expression) []*exp.Expression {
	var out []*exp.Expression
	e.Walk(true, func(n *exp.Expression) bool { out = append(out, n); return true })
	return out
}

// computeNodeMappings mirrors diff.compute_node_mappings: zips the old and
// new node walks (reversed, like Python) into an old -> new mapping.
func computeNodeMappings(oldNodes, newNodes []*exp.Expression) map[*exp.Expression]*exp.Expression {
	mapping := make(map[*exp.Expression]*exp.Expression, len(oldNodes))
	for i, j := len(oldNodes)-1, len(newNodes)-1; i >= 0 && j >= 0; i, j = i-1, j-1 {
		mapping[oldNodes[i]] = newNodes[j]
	}
	return mapping
}

// UpdatableExpressionTypes mirrors UPDATABLE_EXPRESSION_TYPES: the expression
// types for which Update edits are allowed.
var UpdatableExpressionTypes = []exp.Kind{
	exp.Alias,
	exp.Boolean,
	exp.Column,
	exp.DataType,
	exp.Lambda,
	exp.Literal,
	exp.Table,
	exp.Window,
}

// ignoredLeafExpressionTypes mirrors IGNORED_LEAF_EXPRESSION_TYPES.
var ignoredLeafExpressionTypes = []exp.Kind{exp.Identifier}

// changeDistiller implements the Change Distiller algorithm described by
// Beat Fluri and Martin Pinzger in their paper
// https://ieeexplore.ieee.org/document/4339230, which in turn is based on the
// algorithm by Chawathe et al. described in
// http://ilpubs.stanford.edu:8090/115/1/1995-46.pdf.
type changeDistiller struct {
	f, t         float64
	sqlGenerator *generator.Generator
	hasher       *exp.Hasher

	source, target       *exp.Expression
	sourceIndex          []*exp.Expression // bfs order, ignored leaf types excluded
	targetIndex          []*exp.Expression
	unmatchedSourceNodes map[*exp.Expression]bool
	unmatchedTargetNodes map[*exp.Expression]bool
	bigramHistoCache     map[*exp.Expression]map[string]int
}

func newChangeDistiller(opts Options) (*changeDistiller, error) {
	g, err := generator.New(opts.Dialect, generator.Options{})
	if err != nil {
		return nil, err
	}
	g.Comments = false
	f, t := 0.6, 0.6
	if opts.F != nil {
		f = *opts.F
	}
	if opts.T != nil {
		t = *opts.T
	}
	return &changeDistiller{f: f, t: t, sqlGenerator: g}, nil
}

type matchPair struct{ source, target *exp.Expression }

func (d *changeDistiller) diff(source, target *exp.Expression, matchings []Matching, deltaOnly bool) ([]Edit, error) {
	preMatchedNodes := make(map[*exp.Expression]*exp.Expression, len(matchings))
	preMatchedTargets := make(map[*exp.Expression]bool, len(matchings))
	for _, m := range matchings {
		preMatchedNodes[m.Source] = m.Target
		preMatchedTargets[m.Target] = true
	}

	d.source = source
	d.target = target
	d.hasher = exp.NewHasher()
	d.sourceIndex = bfsFiltered(source)
	d.targetIndex = bfsFiltered(target)
	d.unmatchedSourceNodes = map[*exp.Expression]bool{}
	for _, n := range d.sourceIndex {
		if _, ok := preMatchedNodes[n]; !ok {
			d.unmatchedSourceNodes[n] = true
		}
	}
	d.unmatchedTargetNodes = map[*exp.Expression]bool{}
	for _, n := range d.targetIndex {
		if !preMatchedTargets[n] {
			d.unmatchedTargetNodes[n] = true
		}
	}
	d.bigramHistoCache = map[*exp.Expression]map[string]int{}

	matchingSet, err := d.computeMatchingSet()
	if err != nil {
		return nil, err
	}
	for s, t := range preMatchedNodes {
		matchingSet = append(matchingSet, matchPair{s, t})
	}
	return d.generateEditScript(matchingSet, deltaOnly), nil
}

func bfsFiltered(e *exp.Expression) []*exp.Expression {
	var out []*exp.Expression
	e.BFS(nil, func(n *exp.Expression) bool {
		if !n.Is(ignoredLeafExpressionTypes...) {
			out = append(out, n)
		}
		return true
	})
	return out
}

func toSet(nodes []*exp.Expression) map[*exp.Expression]bool {
	s := make(map[*exp.Expression]bool, len(nodes))
	for _, n := range nodes {
		s[n] = true
	}
	return s
}

// generateEditScript mirrors ChangeDistiller._generate_edit_script. The
// removed/inserted nodes and matchings are visited in BFS order (Python
// iterates sets/dicts there; the script is order-insensitive).
func (d *changeDistiller) generateEditScript(matchingPairs []matchPair, deltaOnly bool) []Edit {
	var editScript []Edit
	for _, n := range d.sourceIndex {
		if d.unmatchedSourceNodes[n] {
			editScript = append(editScript, Remove{Expression: n})
		}
	}
	for _, n := range d.targetIndex {
		if d.unmatchedTargetNodes[n] {
			editScript = append(editScript, Insert{Expression: n})
		}
	}

	// Python materializes dict(matching_set): identical pairs collapse.
	seen := make(map[matchPair]bool, len(matchingPairs))
	pairs := make([]matchPair, 0, len(matchingPairs))
	matchings := make(map[*exp.Expression]*exp.Expression, len(matchingPairs))
	for _, p := range matchingPairs {
		if !seen[p] {
			seen[p] = true
			pairs = append(pairs, p)
			matchings[p.source] = p.target
		}
	}

	for _, p := range pairs {
		sourceNode, targetNode := p.source, p.target

		identicalNodes := d.hasher.Equal(sourceNode, targetNode)

		if !sourceNode.Is(UpdatableExpressionTypes...) || identicalNodes {
			if identicalNodes {
				sourceParent := sourceNode.Parent()
				targetParent := targetNode.Parent()

				if (sourceParent != nil && targetParent == nil) ||
					(sourceParent == nil && targetParent != nil) ||
					(sourceParent != nil && targetParent != nil &&
						matchings[sourceParent] != targetParent) {
					editScript = append(editScript, Move{Source: sourceNode, Target: targetNode})
				}
			} else {
				editScript = append(editScript, d.generateMoveEdits(sourceNode, targetNode, matchings)...)
			}

			if !nonExpressionLeavesEqual(sourceNode, targetNode) {
				editScript = append(editScript, Update{Source: sourceNode, Target: targetNode})
			} else if !deltaOnly {
				editScript = append(editScript, Keep{Source: sourceNode, Target: targetNode})
			}
		} else {
			editScript = append(editScript, Update{Source: sourceNode, Target: targetNode})
		}
	}

	return editScript
}

// generateMoveEdits mirrors ChangeDistiller._generate_move_edits.
func (d *changeDistiller) generateMoveEdits(source, target *exp.Expression, matchings map[*exp.Expression]*exp.Expression) []Edit {
	sourceArgs := expressionOnlyArgs(source)
	targetArgs := expressionOnlyArgs(target)

	argsLCS := lcs(sourceArgs, targetArgs, func(l, r *exp.Expression) bool {
		return matchings[l] == r
	})
	inLCS := make(map[*exp.Expression]bool, len(argsLCS))
	for _, a := range argsLCS {
		inLCS[a] = true
	}

	var moveEdits []Edit
	for _, a := range sourceArgs {
		if !inLCS[a] && !d.unmatchedSourceNodes[a] {
			moveEdits = append(moveEdits, Move{Source: a, Target: matchings[a]})
		}
	}
	return moveEdits
}

// computeMatchingSet mirrors ChangeDistiller._compute_matching_set.
func (d *changeDistiller) computeMatchingSet() ([]matchPair, error) {
	leavesMatchingSet, err := d.computeLeafMatchingSet()
	if err != nil {
		return nil, err
	}
	matchingSet := append([]matchPair(nil), leavesMatchingSet...)

	var orderedUnmatchedSourceNodes []*exp.Expression
	d.source.BFS(nil, func(n *exp.Expression) bool {
		if d.unmatchedSourceNodes[n] {
			orderedUnmatchedSourceNodes = append(orderedUnmatchedSourceNodes, n)
		}
		return true
	})
	var orderedUnmatchedTargetNodes []*exp.Expression
	removedTargets := map[*exp.Expression]bool{}
	d.target.BFS(nil, func(n *exp.Expression) bool {
		if d.unmatchedTargetNodes[n] {
			orderedUnmatchedTargetNodes = append(orderedUnmatchedTargetNodes, n)
		}
		return true
	})

	for _, sourceNode := range orderedUnmatchedSourceNodes {
		for _, targetNode := range orderedUnmatchedTargetNodes {
			if removedTargets[targetNode] {
				continue
			}
			if !d.isSameType(sourceNode, targetNode) {
				continue
			}
			sourceLeafSet := toSet(getExpressionLeaves(sourceNode))
			targetLeafSet := toSet(getExpressionLeaves(targetNode))

			maxLeavesNum := len(sourceLeafSet)
			if len(targetLeafSet) > maxLeavesNum {
				maxLeavesNum = len(targetLeafSet)
			}
			var leafSimilarityScore float64
			if maxLeavesNum > 0 {
				commonLeavesNum := 0
				for _, pair := range leavesMatchingSet {
					if sourceLeafSet[pair.source] && targetLeafSet[pair.target] {
						commonLeavesNum++
					}
				}
				leafSimilarityScore = float64(commonLeavesNum) / float64(maxLeavesNum)
			}

			minLeavesNum := len(sourceLeafSet)
			if len(targetLeafSet) < minLeavesNum {
				minLeavesNum = len(targetLeafSet)
			}
			adjustedT := 0.4
			if minLeavesNum > 4 {
				adjustedT = d.t
			}

			matched := leafSimilarityScore >= 0.8
			if !matched && leafSimilarityScore >= adjustedT {
				dice, err := d.diceCoefficient(sourceNode, targetNode)
				if err != nil {
					return nil, err
				}
				matched = dice >= d.f
			}
			if matched {
				matchingSet = append(matchingSet, matchPair{sourceNode, targetNode})
				delete(d.unmatchedSourceNodes, sourceNode)
				delete(d.unmatchedTargetNodes, targetNode)
				removedTargets[targetNode] = true
				break
			}
		}
	}

	return matchingSet, nil
}

type candidateMatching struct {
	similarityScore       float64
	parentSimilarityScore int
	index                 int
	sourceLeaf            *exp.Expression
	targetLeaf            *exp.Expression
}

// computeLeafMatchingSet mirrors ChangeDistiller._compute_leaf_matching_set.
// Python pushes all candidates onto a heap before popping, so sorting by the
// same (-score, -parent_similarity, insertion index) key is equivalent.
func (d *changeDistiller) computeLeafMatchingSet() ([]matchPair, error) {
	var candidateMatchings []candidateMatching
	sourceExpressionLeaves := getExpressionLeaves(d.source)
	targetExpressionLeaves := getExpressionLeaves(d.target)
	for _, sourceLeaf := range sourceExpressionLeaves {
		for _, targetLeaf := range targetExpressionLeaves {
			if !d.isSameType(sourceLeaf, targetLeaf) {
				continue
			}
			similarityScore, err := d.diceCoefficient(sourceLeaf, targetLeaf)
			if err != nil {
				return nil, err
			}
			if similarityScore >= d.f {
				candidateMatchings = append(candidateMatchings, candidateMatching{
					similarityScore:       similarityScore,
					parentSimilarityScore: parentSimilarityScore(sourceLeaf, targetLeaf),
					index:                 len(candidateMatchings),
					sourceLeaf:            sourceLeaf,
					targetLeaf:            targetLeaf,
				})
			}
		}
	}

	sort.Slice(candidateMatchings, func(i, j int) bool {
		a, b := candidateMatchings[i], candidateMatchings[j]
		if a.similarityScore != b.similarityScore {
			return a.similarityScore > b.similarityScore
		}
		if a.parentSimilarityScore != b.parentSimilarityScore {
			return a.parentSimilarityScore > b.parentSimilarityScore
		}
		return a.index < b.index
	})

	// Pick best matchings based on the highest score.
	var matchingSet []matchPair
	for _, c := range candidateMatchings {
		if d.unmatchedSourceNodes[c.sourceLeaf] && d.unmatchedTargetNodes[c.targetLeaf] {
			matchingSet = append(matchingSet, matchPair{c.sourceLeaf, c.targetLeaf})
			delete(d.unmatchedSourceNodes, c.sourceLeaf)
			delete(d.unmatchedTargetNodes, c.targetLeaf)
		}
	}

	return matchingSet, nil
}

// diceCoefficient mirrors ChangeDistiller._dice_coefficient.
func (d *changeDistiller) diceCoefficient(source, target *exp.Expression) (float64, error) {
	sourceHisto, err := d.bigramHisto(source)
	if err != nil {
		return 0, err
	}
	targetHisto, err := d.bigramHisto(target)
	if err != nil {
		return 0, err
	}

	totalGrams := 0
	for _, c := range sourceHisto {
		totalGrams += c
	}
	for _, c := range targetHisto {
		totalGrams += c
	}
	if totalGrams == 0 {
		if d.hasher.Equal(source, target) {
			return 1.0, nil
		}
		return 0.0, nil
	}

	overlapLen := 0
	for g, sc := range sourceHisto {
		if tc, ok := targetHisto[g]; ok {
			if sc < tc {
				overlapLen += sc
			} else {
				overlapLen += tc
			}
		}
	}

	return 2 * float64(overlapLen) / float64(totalGrams), nil
}

// bigramHisto mirrors ChangeDistiller._bigram_histo.
func (d *changeDistiller) bigramHisto(expression *exp.Expression) (map[string]int, error) {
	if histo, ok := d.bigramHistoCache[expression]; ok {
		return histo, nil
	}

	expressionStr, err := d.sqlGenerator.Generate(expression, true)
	if err != nil {
		return nil, err
	}
	runes := []rune(expressionStr)
	bigramHisto := map[string]int{}
	for i := 0; i+1 < len(runes); i++ {
		bigramHisto[string(runes[i:i+2])]++
	}

	d.bigramHistoCache[expression] = bigramHisto
	return bigramHisto, nil
}

// getExpressionLeaves mirrors diff._get_expression_leaves.
func getExpressionLeaves(expression *exp.Expression) []*exp.Expression {
	var out []*exp.Expression
	var walk func(e *exp.Expression)
	walk = func(e *exp.Expression) {
		hasChildExprs := false
		e.IterExpressions(func(node *exp.Expression) bool {
			if !node.Is(ignoredLeafExpressionTypes...) {
				hasChildExprs = true
				walk(node)
			}
			return true
		})
		if !hasChildExprs {
			out = append(out, e)
		}
	}
	walk(expression)
	return out
}

// nonExpressionLeavesEqual compares the {arg: value} maps produced by
// diff._get_non_expression_leaves on both nodes.
func nonExpressionLeavesEqual(source, target *exp.Expression) bool {
	a := getNonExpressionLeaves(source)
	b := getNonExpressionLeaves(target)
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		w, ok := b[k]
		if !ok || !leafValueEqual(v, w) {
			return false
		}
	}
	return true
}

func leafValueEqual(v, w any) bool {
	vl, vIsList := v.([]any)
	wl, wIsList := w.([]any)
	if vIsList || wIsList {
		if !vIsList || !wIsList || len(vl) != len(wl) {
			return false
		}
		for i := range vl {
			if !leafValueEqual(vl[i], wl[i]) {
				return false
			}
		}
		return true
	}
	return v == w
}

// getNonExpressionLeaves mirrors diff._get_non_expression_leaves.
func getNonExpressionLeaves(expression *exp.Expression) map[string]any {
	out := map[string]any{}
	for _, arg := range expression.ArgKeys() {
		value := expression.Get(arg)
		if value == nil {
			continue
		}
		if _, ok := value.(*exp.Expression); ok {
			continue
		}
		if list, ok := value.([]any); ok && len(list) > 0 {
			if _, ok := list[0].(*exp.Expression); ok {
				continue
			}
		}
		out[arg] = value
	}
	return out
}

// isSameType mirrors diff._is_same_type. Like Python's `==`, expression arg
// values are compared structurally.
func (d *changeDistiller) isSameType(source, target *exp.Expression) bool {
	if source.Kind() == target.Kind() {
		if source.Is(exp.Join) {
			return d.argValueEqual(source.Get("side"), target.Get("side"))
		}
		if source.Is(exp.Anonymous) {
			return d.argValueEqual(source.ThisValue(), target.ThisValue())
		}
		return true
	}
	return false
}

func (d *changeDistiller) argValueEqual(a, b any) bool {
	ae, aIsExpr := a.(*exp.Expression)
	be, bIsExpr := b.(*exp.Expression)
	if aIsExpr || bIsExpr {
		return aIsExpr && bIsExpr && d.hasher.Equal(ae, be)
	}
	return a == b
}

// parentSimilarityScore mirrors diff._parent_similarity_score.
func parentSimilarityScore(source, target *exp.Expression) int {
	if source == nil || target == nil || source.Kind() != target.Kind() {
		return 0
	}
	return 1 + parentSimilarityScore(source.Parent(), target.Parent())
}

// expressionOnlyArgs mirrors diff._expression_only_args.
func expressionOnlyArgs(expression *exp.Expression) []*exp.Expression {
	var out []*exp.Expression
	expression.IterExpressions(func(arg *exp.Expression) bool {
		if !arg.Is(ignoredLeafExpressionTypes...) {
			out = append(out, arg)
		}
		return true
	})
	return out
}

// lcs mirrors diff._lcs (longest common subsequence), including its
// tie-breaking: on equal lengths the left (j-1) branch wins.
func lcs(seqA, seqB []*exp.Expression, equal func(a, b *exp.Expression) bool) []*exp.Expression {
	lenA, lenB := len(seqA), len(seqB)
	dp := make([][]int, lenA+1)
	for i := range dp {
		dp[i] = make([]int, lenB+1)
	}
	for i := 1; i <= lenA; i++ {
		for j := 1; j <= lenB; j++ {
			if equal(seqA[i-1], seqB[j-1]) {
				dp[i][j] = dp[i-1][j-1] + 1
			} else if dp[i-1][j] > dp[i][j-1] {
				dp[i][j] = dp[i-1][j]
			} else {
				dp[i][j] = dp[i][j-1]
			}
		}
	}

	var result []*exp.Expression
	i, j := lenA, lenB
	for i > 0 && j > 0 {
		if equal(seqA[i-1], seqB[j-1]) {
			result = append(result, seqA[i-1])
			i, j = i-1, j-1
		} else if dp[i-1][j] > dp[i][j-1] {
			i--
		} else {
			j--
		}
	}
	return result
}
