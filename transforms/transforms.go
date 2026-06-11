package transforms

import (
	"strconv"
	"strings"

	"github.com/jonathan-fulton/sqlglot-go/exp"
)

// Transform is an AST -> AST rewrite, mirroring Python's
// t.Callable[[exp.Expr], exp.Expr].
type Transform = func(*exp.Expression) *exp.Expression

// preprocess
//
// Preprocess composes AST transforms into a generator preprocessing step.
//
// Python's preprocess returns a generator-method wrapper that (1) applies the
// transforms in order, catching UnsupportedError and reporting it through
// self.unsupported, and then (2) dispatches the *resulting* expression to the
// generator (`<key>_sql` method, TRANSFORMS entry, or an error). Only the
// transform-composition part lives here; the generator coupling is left to
// the caller, which must:
//   - recover *UnsupportedError panics and route them to Generator.unsupported
//     (continuing with the partially transformed expression), and
//   - re-dispatch the returned expression through the generator, including
//     Python's infinite-loop guard when the result keeps the input's type.
func Preprocess(fns ...Transform) Transform {
	return func(expression *exp.Expression) *exp.Expression {
		for _, fn := range fns {
			expression = fn(expression)
		}
		return expression
	}
}

// unnest_generate_date_array_using_recursive_cte
func UnnestGenerateDateArrayUsingRecursiveCte(expression *exp.Expression) *exp.Expression {
	if expression.Is(exp.Select) {
		count := 0
		var recursiveCtes []*exp.Expression

		bfsLazy(expression, func(unnest *exp.Expression) {
			if !unnest.Parent().Is(exp.From, exp.Join) ||
				len(unnest.Expressions()) != 1 ||
				!unnest.Expressions()[0].Is(exp.GenerateDateArray) {
				return
			}

			generateDateArray := unnest.Expressions()[0]
			start := generateDateArray.GetExpr("start")
			end := generateDateArray.GetExpr("end")
			step := generateDateArray.GetExpr("step")

			if start == nil || end == nil || !step.Is(exp.Interval) {
				return
			}

			alias := unnest.GetExpr("alias")
			var columnName any = "date_value"
			if alias.Is(exp.TableAlias) {
				columnName = exp.ExprList(alias.GetList("columns"))[0]
			}

			start = tCast(start, exp.DTypeDATE, true)
			dateAdd := tFunc("date_add", columnName, tNumber(tName(step)), step.GetExpr("unit"))
			castDateAdd := tCast(dateAdd, exp.DTypeDATE, true)

			cteName := "_generated_dates"
			if count != 0 {
				cteName = "_generated_dates_" + strconv.Itoa(count)
			}

			baseQuery := tSelect(tAs(start, columnName))
			recursiveQuery := tWhere(
				tFrom(tSelect(castDateAdd), cteName, true),
				true,
				tBinop(exp.LTE, castDateAdd, tCast(end, exp.DTypeDATE, true)),
			)
			cteQuery := tUnion(baseQuery, recursiveQuery, false, true)

			generateDatesQuery := tFrom(tSelect(columnName), cteName, true)
			unnest.Replace(tSubquery(generateDatesQuery, cteName, true))

			recursiveCtes = append(recursiveCtes,
				tAlias_(exp.New(exp.CTE, "this", cteQuery), cteName, []any{columnName}, nil, true))
			count++
		}, exp.Unnest)

		if len(recursiveCtes) > 0 {
			withExpression := expression.GetExpr("with_")
			if withExpression == nil {
				withExpression = exp.New(exp.With)
			}
			withExpression.Set("recursive", true)
			newExprs := []any{}
			for _, cte := range recursiveCtes {
				newExprs = append(newExprs, cte)
			}
			newExprs = append(newExprs, withExpression.GetList("expressions")...)
			withExpression.Set("expressions", newExprs)
			expression.Set("with_", withExpression)
		}
	}

	return expression
}

// unnest_generate_series
func UnnestGenerateSeries(expression *exp.Expression) *exp.Expression {
	this := expression.This()
	if expression.Is(exp.Table) && this.Is(exp.GenerateSeries) {
		unnest := exp.New(exp.Unnest, "expressions", exp.NewList(this))
		if expression.Alias() != "" {
			return tAlias_(unnest, "_u", []any{expression.Alias()}, nil, false)
		}
		return unnest
	}

	return expression
}

// eliminate_distinct_on
func EliminateDistinctOn(expression *exp.Expression) *exp.Expression {
	if expression.Is(exp.Select) &&
		truthy(expression.Get("distinct")) &&
		expression.GetExpr("distinct").GetExpr("on").Is(exp.Tuple) {
		rowNumberWindowAlias := findNewName(toSet(tNamedSelects(expression)), "_row_number")

		distinct := expression.GetExpr("distinct").Pop()
		distinctColsAny := distinct.GetExpr("on").GetList("expressions")
		distinctCols := exp.ExprList(distinctColsAny)
		window := exp.New(exp.Window, "this", exp.New(exp.RowNumber), "partition_by", distinctColsAny)

		if order := expression.GetExpr("order"); order != nil {
			window.Set("order", order.Pop())
		} else {
			ordered := make([]any, 0, len(distinctCols))
			for _, c := range distinctCols {
				ordered = append(ordered, c.Copy())
			}
			window.Set("order", exp.New(exp.Order, "expressions", ordered))
		}

		tSelectAppend(expression, false, tAlias_(window, rowNumberWindowAlias, nil, nil, true))

		// We add aliases to the projections so that we can safely reference them in the outer query
		newSelects := []any{}
		takenNames := map[string]bool{rowNumberWindowAlias: true}
		selects := tSelects(expression)
		for _, sel := range selects[:len(selects)-1] {
			if tIsStar(sel) {
				newSelects = []any{exp.New(exp.Star)}
				break
			}

			if !sel.Is(exp.Alias) {
				base := tOutputName(sel)
				if base == "" {
					base = "_col"
				}
				alias := findNewName(takenNames, base)
				var quoted any
				if sel.Is(exp.Column) {
					quoted = sel.This().Get("quoted")
				}
				sel = sel.Replace(tAlias_(sel, alias, nil, quoted, true))
			}

			takenNames[tOutputName(sel)] = true
			newSelects = append(newSelects, sel.GetExpr("alias"))
		}

		return tWhere(
			tFrom(tSelect(newSelects...), tSubquery(expression, "_t", false), false),
			false,
			tBinop(exp.EQ, tColumn(rowNumberWindowAlias, nil, nil, true), 1),
		)
	}

	return expression
}

// eliminate_qualify
func EliminateQualify(expression *exp.Expression) *exp.Expression {
	if expression.Is(exp.Select) && truthy(expression.Get("qualify")) {
		taken := toSet(tNamedSelects(expression))
		for _, sel := range tSelects(expression) {
			if tAliasOrName(sel) == "" {
				alias := findNewName(taken, "_c")
				sel.Replace(tAlias_(sel, alias, nil, nil, true))
				taken[alias] = true
			}
		}

		selectAliasOrName := func(sel *exp.Expression) any {
			aliasOrName := tAliasOrName(sel)
			identifier := sel.GetExpr("alias")
			if identifier == nil {
				identifier = sel.This()
			}
			if identifier.Is(exp.Identifier) {
				return tColumn(aliasOrName, nil, identifier.Get("quoted"), true)
			}
			return aliasOrName
		}

		var outerProjections []any
		for _, sel := range tSelects(expression) {
			outerProjections = append(outerProjections, selectAliasOrName(sel))
		}
		outerSelects := tSelect(outerProjections...)

		qualifyFilters := expression.GetExpr("qualify").Pop().This()
		expressionByAlias := map[string]*exp.Expression{}
		for _, sel := range tSelects(expression) {
			if sel.Is(exp.Alias) {
				expressionByAlias[sel.Alias()] = sel.This()
			}
		}

		selectCandidates := []exp.Kind{exp.Window}
		if !tSelectIsStar(expression) {
			selectCandidates = []exp.Kind{exp.Window, exp.Column}
		}
		for _, selectCandidate := range qualifyFilters.FindAll(selectCandidates...) {
			if selectCandidate.Is(exp.Window) {
				if len(expressionByAlias) > 0 {
					bfsLazy(selectCandidate, func(column *exp.Expression) {
						if e := expressionByAlias[tName(column)]; e != nil {
							column.Replace(e)
						}
					}, exp.Column)
				}

				alias := findNewName(toSet(tNamedSelects(expression)), "_w")
				tSelectAppend(expression, false, tAlias_(selectCandidate, alias, nil, nil, true))
				column := tColumn(alias, nil, nil, true)

				if selectCandidate.Parent().Is(exp.Qualify) {
					qualifyFilters = column
				} else {
					selectCandidate.Replace(column)
				}
			} else if !toSet(tNamedSelects(expression))[tName(selectCandidate)] {
				tSelectAppend(expression, false, selectCandidate.Copy())
			}
		}

		return tWhere(
			tFrom(outerSelects, tSubquery(expression, "_t", false), false),
			false,
			qualifyFilters,
		)
	}

	return expression
}

// remove_precision_parameterized_types
func RemovePrecisionParameterizedTypes(expression *exp.Expression) *exp.Expression {
	bfsLazy(expression, func(node *exp.Expression) {
		kept := []any{}
		for _, e := range node.GetList("expressions") {
			if x, ok := e.(*exp.Expression); ok && x.Is(exp.DataTypeParam) {
				continue
			}
			kept = append(kept, e)
		}
		node.Set("expressions", kept)
	}, exp.DataType)

	return expression
}

// unqualify_unnest
func UnqualifyUnnest(expression *exp.Expression) *exp.Expression {
	if expression.Is(exp.Select) {
		unnestAliases := map[string]bool{}
		findAllInScope(expression, func(unnest *exp.Expression) {
			if unnest.Parent().Is(exp.From, exp.Join) {
				unnestAliases[unnest.Alias()] = true
			}
		}, exp.Unnest)

		if len(unnestAliases) > 0 {
			bfsLazy(expression, func(column *exp.Expression) {
				parts := columnParts(column)
				if len(parts) == 0 {
					return
				}
				leftmost := parts[0]
				if leftmost.ArgKey() != "this" && unnestAliases[leftmost.Text("this")] {
					leftmost.Pop()
				}
			}, exp.Column)
		}
	}

	return expression
}

// columnParts mirrors Column.parts: catalog, db, table, this (present only).
func columnParts(column *exp.Expression) []*exp.Expression {
	var parts []*exp.Expression
	for _, key := range []string{"catalog", "db", "table", "this"} {
		if part := column.GetExpr(key); part != nil {
			parts = append(parts, part)
		}
	}
	return parts
}

// unnest_to_explode
//
// UnnestToExplode mirrors unnest_to_explode with the default
// unnest_using_arrays_zip=True.
func UnnestToExplode(expression *exp.Expression) *exp.Expression {
	return UnnestToExplodeOpts(expression, true)
}

// UnnestToExplodeOpts mirrors unnest_to_explode(expression, unnest_using_arrays_zip).
func UnnestToExplodeOpts(expression *exp.Expression, unnestUsingArraysZip bool) *exp.Expression {
	unnestZipExprs := func(u *exp.Expression, unnestExprs []*exp.Expression, hasMultiExpr bool) []*exp.Expression {
		if hasMultiExpr {
			if !unnestUsingArraysZip {
				raiseUnsupported("Cannot transpile UNNEST with multiple input arrays")
			}

			// Use INLINE(ARRAYS_ZIP(...)) for multiple expressions
			zipExprs := []*exp.Expression{
				exp.New(exp.Anonymous, "this", "ARRAYS_ZIP", "expressions", exp.ToList(unnestExprs)),
			}
			u.Set("expressions", exp.ToList(zipExprs))
			return zipExprs
		}
		return unnestExprs
	}

	udtfType := func(u *exp.Expression, hasMultiExpr bool) exp.Kind {
		if truthy(u.Get("offset")) {
			return exp.Posexplode
		}
		if hasMultiExpr {
			return exp.Inline
		}
		return exp.Explode
	}

	if expression.Is(exp.Select) {
		from := expression.GetExpr("from_")

		if from != nil && from.This().Is(exp.Unnest) {
			unnest := from.This()
			alias := unnest.GetExpr("alias")
			exprs := unnest.Expressions()
			hasMultiExpr := len(exprs) > 1
			this := unnestZipExprs(unnest, exprs, hasMultiExpr)[0]

			columns := []any{}
			if alias != nil {
				columns = append(columns, alias.GetList("columns")...)
			}
			offset := unnest.Get("offset")
			if truthy(offset) {
				var offsetIdent *exp.Expression
				if offExpr, ok := offset.(*exp.Expression); ok && offExpr.Is(exp.Identifier) {
					offsetIdent = offExpr
				} else {
					offsetIdent = tToIdentifier("pos", nil, true)
				}
				columns = append([]any{offsetIdent}, columns...)
			}

			var tableAlias any
			if alias != nil {
				tableAlias = exp.New(exp.TableAlias, "this", alias.This(), "columns", columns)
			}
			unnest.Replace(exp.New(exp.Table,
				"this", exp.New(udtfType(unnest, hasMultiExpr), "this", this),
				"alias", tableAlias,
			))
		}

		joins := expression.GetList("joins")
		for _, joinAny := range append([]any{}, joins...) {
			join, ok := joinAny.(*exp.Expression)
			if !ok {
				continue
			}
			joinExpr := join.This()

			isLateral := joinExpr.Is(exp.Lateral)

			unnest := joinExpr
			if isLateral {
				unnest = joinExpr.This()
			}

			if unnest.Is(exp.Unnest) {
				var alias *exp.Expression
				if isLateral {
					alias = joinExpr.GetExpr("alias")
				} else {
					alias = unnest.GetExpr("alias")
				}

				if alias == nil {
					raiseUnsupported("CROSS JOIN UNNEST to LATERAL VIEW EXPLODE transformation requires an alias")
				}

				exprs := unnest.Expressions()
				// The number of unnest.expressions will be changed by unnestZipExprs, we need to record it here
				hasMultiExpr := len(exprs) > 1
				exprs = unnestZipExprs(unnest, exprs, hasMultiExpr)

				joins = expression.GetList("joins")
				if i := exprIndex(joins, join); i >= 0 {
					joins = append(append([]any{}, joins[:i]...), joins[i+1:]...)
					expression.Set("joins", joins)
				}

				aliasCols := append([]any{}, alias.GetList("columns")...)

				// Handle UNNEST to LATERAL VIEW EXPLODE: Exception is raised when there are 0 or > 2 aliases
				// Spark LATERAL VIEW EXPLODE requires single alias for array/struct and two for Map type column
				// unlike unnest in trino/presto which can take an arbitrary amount.
				if !hasMultiExpr && len(aliasCols) != 1 && len(aliasCols) != 2 {
					raiseUnsupported("CROSS JOIN UNNEST to LATERAL VIEW EXPLODE transformation requires explicit column aliases")
				}

				offset := unnest.Get("offset")
				if truthy(offset) {
					var offsetIdent *exp.Expression
					if offExpr, ok := offset.(*exp.Expression); ok && offExpr.Is(exp.Identifier) {
						offsetIdent = offExpr
					} else {
						offsetIdent = tToIdentifier("pos", nil, true)
					}
					aliasCols = append([]any{offsetIdent}, aliasCols...)
				}

				n := len(exprs)
				if len(aliasCols) < n {
					n = len(aliasCols)
				}
				for i := 0; i < n; i++ {
					expression.Append("laterals", exp.New(exp.Lateral,
						"this", exp.New(udtfType(unnest, hasMultiExpr), "this", exprs[i]),
						"view", true,
						"alias", exp.New(exp.TableAlias, "this", alias.This(), "columns", aliasCols),
					))
				}
			}
		}
	}

	return expression
}

// explode_projection_to_unnest
func ExplodeProjectionToUnnest(indexOffset int) Transform {
	return func(expression *exp.Expression) *exp.Expression {
		if expression.Is(exp.Select) {
			takenSelectNames := toSet(tNamedSelects(expression))
			takenSourceNames := tScopeReferenceNames(expression)

			newName := func(names map[string]bool, name string) string {
				name = findNewName(names, name)
				names[name] = true
				return name
			}

			var arrays []*exp.Expression
			seriesAlias := newName(takenSelectNames, "pos")
			series := tAlias_(
				exp.New(exp.Unnest,
					"expressions", exp.NewList(exp.New(exp.GenerateSeries, "start", tNumber(indexOffset)))),
				newName(takenSourceNames, "_u"),
				[]any{seriesAlias}, nil, true,
			)

			// we use a snapshot here because expression's projections are mutated inside the loop
			for _, sel := range append([]*exp.Expression{}, tSelects(expression)...) {
				explode := sel.Find(exp.Explode)

				if explode != nil {
					var posAlias any = ""
					var explodeAlias any = ""
					var alias *exp.Expression

					if sel.Is(exp.Alias) {
						explodeAlias = sel.GetExpr("alias")
						alias = sel
					} else if sel.Is(exp.Aliases) {
						aliases := sel.Expressions()
						posAlias = aliases[0]
						explodeAlias = aliases[1]
						alias = sel.Replace(tAlias_(sel.This(), "", nil, nil, false))
					} else {
						alias = sel.Replace(tAlias_(sel, "", nil, nil, true))
						explode = alias.Find(exp.Explode)
						if explode == nil {
							panic("transforms: explode_projection_to_unnest: explode not found after aliasing")
						}
					}

					isPosexplode := explode.Is(exp.Posexplode)
					explodeArg := explode.This()

					if explode.Is(exp.ExplodeOuter) {
						bracket := exp.New(exp.Bracket,
							"this", explodeArg.Copy(),
							"expressions", exp.NewList(tNumber(0)))
						bracket.Set("safe", true)
						bracket.Set("offset", true)
						explodeArg = tFunc("IF",
							tBinop(exp.EQ,
								tFunc("ARRAY_SIZE", tFunc("COALESCE", explodeArg, exp.New(exp.Array))),
								0),
							tArray(false, bracket),
							explodeArg,
						)
					}

					// This ensures that we won't use [POS]EXPLODE's argument as a new selection
					if explodeArg.Is(exp.Column) {
						takenSelectNames[tOutputName(explodeArg)] = true
					}

					unnestSourceAlias := newName(takenSourceNames, "_u")

					if !truthy(explodeAlias) {
						explodeAlias = newName(takenSelectNames, "col")

						if isPosexplode {
							posAlias = newName(takenSelectNames, "pos")
						}
					}

					if !truthy(posAlias) {
						posAlias = newName(takenSelectNames, "pos")
					}

					alias.Set("alias", tToIdentifier(explodeAlias, nil, true))

					seriesTableAlias := series.GetExpr("alias").This()
					column := exp.New(exp.If,
						"this", tBinop(exp.EQ,
							tColumn(seriesAlias, seriesTableAlias, nil, true),
							tColumn(posAlias, unnestSourceAlias, nil, true)),
						"true", tColumn(explodeAlias, unnestSourceAlias, nil, true),
					)

					explode.Replace(column)

					if isPosexplode {
						expressions := expression.GetList("expressions")
						idx := exprIndex(expressions, alias)
						posSelect := tAs(exp.New(exp.If,
							"this", tBinop(exp.EQ,
								tColumn(seriesAlias, seriesTableAlias, nil, true),
								tColumn(posAlias, unnestSourceAlias, nil, true)),
							"true", tColumn(posAlias, unnestSourceAlias, nil, true),
						), posAlias)
						expressions = append(expressions[:idx+1],
							append([]any{posSelect}, expressions[idx+1:]...)...)
						expression.Set("expressions", expressions)
					}

					if len(arrays) == 0 {
						if expression.GetExpr("from_") != nil {
							tJoinCross(expression, series, false)
						} else {
							tFrom(expression, series, false)
						}
					}

					size := exp.New(exp.ArraySize, "this", explodeArg.Copy())
					arrays = append(arrays, size)

					// trino doesn't support left join unnest with on conditions
					// if it did, this would be much simpler
					tJoinCross(expression,
						tAlias_(
							exp.New(exp.Unnest,
								"expressions", exp.NewList(explodeArg.Copy()),
								"offset", tToIdentifier(posAlias, nil, true)),
							unnestSourceAlias,
							[]any{explodeAlias}, nil, true,
						),
						false,
					)

					sizeCond := size
					if indexOffset != 1 {
						sizeCond = tBinop(exp.Sub, size, 1)
					}

					tWhere(expression, false,
						tOr(true,
							tBinop(exp.EQ,
								tColumn(seriesAlias, seriesTableAlias, nil, true),
								tColumn(posAlias, unnestSourceAlias, nil, true)),
							tAnd(true,
								tBinop(exp.GT,
									tColumn(seriesAlias, seriesTableAlias, nil, true),
									sizeCond),
								tBinop(exp.EQ,
									tColumn(posAlias, unnestSourceAlias, nil, true),
									sizeCond)),
						),
					)
				}
			}

			if len(arrays) > 0 {
				end := exp.New(exp.Greatest,
					"this", arrays[0],
					"expressions", exp.ToList(arrays[1:]))

				if indexOffset != 1 {
					end = tBinop(exp.Sub, end, 1-indexOffset)
				}
				series.Expressions()[0].Set("end", end)
			}
		}

		return expression
	}
}

// add_within_group_for_percentiles
func AddWithinGroupForPercentiles(expression *exp.Expression) *exp.Expression {
	if expression.Is(exp.PercentileCont, exp.PercentileDisc) &&
		!expression.Parent().Is(exp.WithinGroup) &&
		expression.Expr() != nil {
		column := expression.This().Pop()
		expression.Set("this", expression.Expr().Pop())
		order := exp.New(exp.Order, "expressions", exp.NewList(exp.New(exp.Ordered, "this", column)))
		expression = exp.New(exp.WithinGroup, "this", expression, "expression", order)
	}

	return expression
}

// remove_within_group_for_percentiles
func RemoveWithinGroupForPercentiles(expression *exp.Expression) *exp.Expression {
	if expression.Is(exp.WithinGroup) &&
		expression.This().Is(exp.PercentileCont, exp.PercentileDisc) &&
		expression.Expr().Is(exp.Order) {
		quantile := expression.This().This()
		inputValue := expression.Find(exp.Ordered).This()
		return expression.Replace(exp.New(exp.ApproxQuantile, "this", inputValue, "quantile", quantile))
	}

	return expression
}

// add_recursive_cte_column_names
func AddRecursiveCteColumnNames(expression *exp.Expression) *exp.Expression {
	if expression.Is(exp.With) && truthy(expression.Get("recursive")) {
		nextName := nameSequence("_c_")

		for _, cte := range expression.Expressions() {
			cteAlias := cte.GetExpr("alias")
			if len(cteAlias.GetList("columns")) == 0 {
				query := cte.This()
				if query.Is(exp.SetOperation) {
					query = query.This()
				}

				columns := []any{}
				for _, s := range tSelects(query) {
					name := tAliasOrName(s)
					if name == "" {
						name = nextName()
					}
					columns = append(columns, tToIdentifier(name, nil, true))
				}
				cteAlias.Set("columns", columns)
			}
		}
	}

	return expression
}

// epoch_cast_to_ts
func EpochCastToTs(expression *exp.Expression) *exp.Expression {
	if expression.Is(exp.Cast, exp.TryCast) &&
		strings.ToLower(tName(expression)) == "epoch" {
		if to, ok := expression.GetExpr("to").Get("this").(exp.DType); ok && temporalTypes[to] {
			expression.This().Replace(tString("1970-01-01 00:00:00"))
		}
	}

	return expression
}

// eliminate_semi_and_anti_joins
func EliminateSemiAndAntiJoins(expression *exp.Expression) *exp.Expression {
	if expression.Is(exp.Select) {
		for _, joinAny := range append([]any{}, expression.GetList("joins")...) {
			join, ok := joinAny.(*exp.Expression)
			if !ok {
				continue
			}
			on := join.GetExpr("on")
			kind := strings.ToUpper(join.Text("kind"))
			if on != nil && (kind == "SEMI" || kind == "ANTI") {
				subquery := tWhere(tFrom(tSelect("1"), join.This(), true), true, on)
				exists := exp.New(exp.Exists, "this", subquery)
				if kind == "ANTI" {
					exists = tNot(exists, false)
				}

				popJoin(expression, join)
				tWhere(expression, false, exists)
			}
		}
	}

	return expression
}

// popJoin mirrors join.pop() for nodes living in the "joins" list arg.
func popJoin(expression, join *exp.Expression) {
	joins := expression.GetList("joins")
	if i := exprIndex(joins, join); i >= 0 {
		expression.Set("joins", append(append([]any{}, joins[:i]...), joins[i+1:]...))
	}
}

// eliminate_full_outer_join
func EliminateFullOuterJoin(expression *exp.Expression) *exp.Expression {
	if expression.Is(exp.Select) {
		type indexedJoin struct {
			index int
			join  *exp.Expression
		}
		var fullOuterJoins []indexedJoin
		for i, joinAny := range expression.GetList("joins") {
			if join, ok := joinAny.(*exp.Expression); ok &&
				strings.ToUpper(join.Text("side")) == "FULL" {
				fullOuterJoins = append(fullOuterJoins, indexedJoin{i, join})
			}
		}

		if len(fullOuterJoins) == 1 {
			expressionCopy := expression.Copy()
			expression.Set("limit", nil)
			index, fullOuterJoin := fullOuterJoins[0].index, fullOuterJoins[0].join

			fromAlias := tAliasOrName(expression.GetExpr("from_"))
			joinAlias := tAliasOrName(fullOuterJoin.This())

			joinConditions := fullOuterJoin.GetExpr("on")
			if joinConditions == nil {
				var conds []*exp.Expression
				for _, col := range exp.ExprList(fullOuterJoin.GetList("using")) {
					conds = append(conds, tBinop(exp.EQ,
						tColumn(col, fromAlias, nil, true),
						tColumn(col, joinAlias, nil, true)))
				}
				joinConditions = tAnd(true, conds...)
			}

			fullOuterJoin.Set("side", "left")
			antiJoinClause := tWhere(
				tFrom(tSelect("1"), expression.GetExpr("from_"), true),
				true, joinConditions)
			if copyJoin, ok := expressionCopy.GetList("joins")[index].(*exp.Expression); ok {
				copyJoin.Set("side", "right")
			}
			expressionCopy = tWhere(expressionCopy, true,
				tNot(exp.New(exp.Exists, "this", antiJoinClause), true))
			expressionCopy.Set("with_", nil) // remove CTEs from RIGHT side
			expression.Set("order", nil)     // remove order by from LEFT side

			return tUnion(expression, expressionCopy, false, false)
		}
	}

	return expression
}

// move_ctes_to_top_level
func MoveCtesToTopLevel(expression *exp.Expression) *exp.Expression {
	topLevelWith := expression.GetExpr("with_")
	bfsLazy(expression, func(innerWith *exp.Expression) {
		if innerWith.Parent() == expression {
			return
		}

		if topLevelWith == nil {
			topLevelWith = innerWith.Pop()
			expression.Set("with_", topLevelWith)
		} else {
			if truthy(innerWith.Get("recursive")) {
				topLevelWith.Set("recursive", true)
			}

			parentCte := innerWith.FindAncestor(exp.CTE)
			innerWith.Pop()

			if parentCte != nil {
				topExprs := topLevelWith.GetList("expressions")
				i := exprIndex(topExprs, parentCte)
				merged := append([]any{}, topExprs[:i]...)
				merged = append(merged, innerWith.GetList("expressions")...)
				merged = append(merged, topExprs[i:]...)
				topLevelWith.Set("expressions", merged)
			} else {
				topLevelWith.Set("expressions",
					append(append([]any{}, topLevelWith.GetList("expressions")...),
						innerWith.GetList("expressions")...))
			}
		}
	}, exp.With)

	return expression
}

// ensure_bools
func EnsureBools(expression *exp.Expression) *exp.Expression {
	ensureBool := func(node *exp.Expression) {
		if node.IsNumber() ||
			(!node.Is(exp.SubqueryPredicate) && isUnknownOrNumericType(node)) ||
			(node.Is(exp.Column) && node.RawType() == nil) {
			node.Replace(tBinop(exp.NEQ, node, 0))
		}
	}

	expression.Walk(true, func(node *exp.Expression) bool {
		canonicalizeEnsureBools(node, ensureBool)
		return true
	})

	return expression
}

// isUnknownOrNumericType mirrors node.is_type(DType.UNKNOWN, *NUMERIC_TYPES)
// (Type() follows Python is_type's cast/data-type fallbacks).
func isUnknownOrNumericType(node *exp.Expression) bool {
	t := node.Type()
	if t == nil {
		return false
	}
	this, _ := t.Get("this").(exp.DType)
	return this == exp.DTypeUNKNOWN || numericTypes[this]
}

// canonicalizeEnsureBools mirrors optimizer.canonicalize.ensure_bools.
func canonicalizeEnsureBools(expression *exp.Expression, replaceFunc func(*exp.Expression)) {
	switch {
	case expression.Is(exp.Connector):
		replaceFunc(expression.This())
		replaceFunc(expression.Expr())
	case expression.Is(exp.Not):
		replaceFunc(expression.This())
	case expression.Is(exp.If) &&
		// We can't replace num in CASE x WHEN num ..., because it's not the full predicate
		!(expression.Parent().Is(exp.Case) && expression.Parent().This() != nil):
		replaceFunc(expression.This())
	case expression.Is(exp.Where, exp.Having):
		replaceFunc(expression.This())
	}
}

// unqualify_columns
func UnqualifyColumns(expression *exp.Expression) *exp.Expression {
	bfsLazy(expression, func(column *exp.Expression) {
		// We only wanna pop off the table, db, catalog args
		parts := columnParts(column)
		for _, part := range parts[:len(parts)-1] {
			part.Pop()
		}
	}, exp.Column)

	return expression
}

// remove_unique_constraints
func RemoveUniqueConstraints(expression *exp.Expression) *exp.Expression {
	if !expression.Is(exp.Create) {
		panic("transforms: remove_unique_constraints expects an exp.Create node")
	}
	bfsLazy(expression, func(constraint *exp.Expression) {
		if constraint.Parent() != nil {
			constraint.Parent().Pop()
		}
	}, exp.UniqueColumnConstraint)

	return expression
}

// ctas_with_tmp_tables_to_create_tmp_view
//
// tmpStorageProvider mirrors the Python default (identity) when nil.
func CtasWithTmpTablesToCreateTmpView(
	expression *exp.Expression,
	tmpStorageProvider Transform,
) *exp.Expression {
	if !expression.Is(exp.Create) {
		panic("transforms: ctas_with_tmp_tables_to_create_tmp_view expects an exp.Create node")
	}
	if tmpStorageProvider == nil {
		tmpStorageProvider = func(e *exp.Expression) *exp.Expression { return e }
	}

	properties := expression.GetExpr("properties")
	temporary := false
	if properties != nil {
		for _, prop := range properties.Expressions() {
			if prop.Is(exp.TemporaryProperty) {
				temporary = true
				break
			}
		}
	}

	// CTAS with temp tables map to CREATE TEMPORARY VIEW
	if strings.ToUpper(expression.Text("kind")) == "TABLE" && temporary {
		if expression.Expr() != nil {
			return exp.New(exp.Create,
				"kind", "TEMPORARY VIEW",
				"this", expression.This(),
				"expression", expression.Expr(),
			)
		}
		return tmpStorageProvider(expression)
	}

	return expression
}

// move_schema_columns_to_partitioned_by
func MoveSchemaColumnsToPartitionedBy(expression *exp.Expression) *exp.Expression {
	if !expression.Is(exp.Create) {
		panic("transforms: move_schema_columns_to_partitioned_by expects an exp.Create node")
	}
	schema := expression.This()
	kind := strings.ToUpper(expression.Text("kind"))
	isPartitionable := kind == "TABLE" || kind == "VIEW"

	if schema.Is(exp.Schema) && isPartitionable {
		prop := expression.Find(exp.PartitionedByProperty)
		if prop != nil && prop.This() != nil && !prop.This().Is(exp.Schema) {
			columns := map[string]bool{}
			for _, v := range prop.This().Expressions() {
				columns[strings.ToUpper(tName(v))] = true
			}
			schemaExprs := exp.ExprList(schema.GetList("expressions"))
			partitionSet := map[*exp.Expression]bool{}
			partitions := []any{}
			for _, col := range schemaExprs {
				if columns[strings.ToUpper(tName(col))] {
					partitionSet[col] = true
					partitions = append(partitions, col)
				}
			}
			kept := []any{}
			for _, e := range schemaExprs {
				if !partitionSet[e] {
					kept = append(kept, e)
				}
			}
			schema.Set("expressions", kept)
			prop.Replace(exp.New(exp.PartitionedByProperty,
				"this", exp.New(exp.Schema, "expressions", partitions)))
			expression.Set("this", schema)
		}
	}

	return expression
}

// move_partitioned_by_to_schema_columns
func MovePartitionedByToSchemaColumns(expression *exp.Expression) *exp.Expression {
	if !expression.Is(exp.Create) {
		panic("transforms: move_partitioned_by_to_schema_columns expects an exp.Create node")
	}
	prop := expression.Find(exp.PartitionedByProperty)
	if prop != nil && prop.This() != nil && prop.This().Is(exp.Schema) {
		allColumnDefs := true
		for _, e := range prop.This().Expressions() {
			if !e.Is(exp.ColumnDef) || e.GetExpr("kind") == nil {
				allColumnDefs = false
				break
			}
		}
		if allColumnDefs {
			identifiers := []any{}
			for _, e := range prop.This().Expressions() {
				identifiers = append(identifiers, tToIdentifier(e.This(), nil, true))
			}
			propThis := exp.New(exp.Tuple, "expressions", identifiers)
			schema := expression.This()
			for _, e := range prop.This().Expressions() {
				schema.Append("expressions", e)
			}
			prop.Set("this", propThis)
		}
	}

	return expression
}

// struct_kv_to_alias
func StructKvToAlias(expression *exp.Expression) *exp.Expression {
	if expression.Is(exp.Struct) {
		newExprs := []any{}
		for _, e := range exp.ExprList(expression.GetList("expressions")) {
			if e.Is(exp.PropertyEQ) {
				newExprs = append(newExprs, tAlias_(e.Expr(), e.This(), nil, nil, true))
			} else {
				newExprs = append(newExprs, e)
			}
		}
		expression.Set("expressions", newExprs)
	}

	return expression
}

// eliminate_join_marks
//
// EliminateJoinMarks rewrites Oracle (+) join marks into explicit LEFT joins.
// The Python implementation depends on optimizer.scope.traverse_scope and
// optimizer.normalize, which have not been ported yet; this panics instead of
// silently no-opping.
func EliminateJoinMarks(expression *exp.Expression) *exp.Expression {
	panic("transforms: eliminate_join_marks requires optimizer.scope/normalize (not ported)")
}

// any_to_exists
func AnyToExists(expression *exp.Expression) *exp.Expression {
	if expression.Is(exp.Select) {
		bfsLazy(expression, func(anyExpr *exp.Expression) {
			this := anyExpr.This()
			if this.Is(exp.Query) || anyExpr.Parent().Is(exp.Like, exp.ILike) {
				return
			}

			binop := anyExpr.Parent()
			if binop.Is(exp.Binary) {
				lambdaArg := tToIdentifier("x", nil, true)
				anyExpr.Replace(lambdaArg)
				lambdaExpr := exp.New(exp.Lambda,
					"this", binop.Copy(),
					"expressions", exp.NewList(lambdaArg))
				binop.Replace(exp.New(exp.Exists,
					"this", tUnnestNode(this),
					"expression", lambdaExpr))
			}
		}, exp.Any)
	}

	return expression
}

// eliminate_window_clause
func EliminateWindowClause(expression *exp.Expression) *exp.Expression {
	windowsVal := expression.Get("windows")
	if expression.Is(exp.Select) && windowsVal != nil {
		windows := exp.ExprList(expression.GetList("windows"))
		expression.Set("windows", nil)

		windowExpression := map[string]*exp.Expression{}

		inlineInheritedWindow := func(window *exp.Expression) {
			inheritedWindow := windowExpression[strings.ToLower(window.Alias())]
			if inheritedWindow == nil {
				return
			}

			window.Set("alias", nil)
			for _, key := range []string{"partition_by", "order", "spec"} {
				switch arg := inheritedWindow.Get(key).(type) {
				case *exp.Expression:
					window.Set(key, arg.Copy())
				case []any:
					// Python list.copy() is shallow
					window.Set(key, append([]any{}, arg...))
				}
			}
		}

		for _, window := range windows {
			inlineInheritedWindow(window)
			windowExpression[strings.ToLower(tName(window))] = window
		}

		findAllInScope(expression, func(window *exp.Expression) {
			inlineInheritedWindow(window)
		}, exp.Window)
	}

	return expression
}

// inherit_struct_field_names
func InheritStructFieldNames(expression *exp.Expression) *exp.Expression {
	if expression.Is(exp.Array) && truthy(expression.Get("struct_name_inheritance")) {
		firstItem := seqGet(expression.Expressions(), 0)
		if firstItem.Is(exp.Struct) {
			allPropertyEq := true
			for _, fld := range firstItem.Expressions() {
				if !fld.Is(exp.PropertyEQ) {
					allPropertyEq = false
					break
				}
			}
			if allPropertyEq {
				var fieldNames []*exp.Expression
				for _, fld := range firstItem.Expressions() {
					fieldNames = append(fieldNames, fld.This())
				}

				// Apply field names to subsequent structs that don't have them
				for _, structExpr := range expression.Expressions()[1:] {
					if !structExpr.Is(exp.Struct) || len(structExpr.Expressions()) != len(fieldNames) {
						continue
					}

					// Convert unnamed expressions to PropertyEQ with inherited names
					newExpressions := []any{}
					for i, e := range structExpr.Expressions() {
						if !e.Is(exp.PropertyEQ) {
							// Create PropertyEQ: field_name := value, preserving the type from the inner expression
							propertyEq := exp.New(exp.PropertyEQ,
								"this", fieldNames[i].Copy(),
								"expression", e,
							)
							propertyEq.SetType(e.Type())
							newExpressions = append(newExpressions, propertyEq)
						} else {
							newExpressions = append(newExpressions, e)
						}
					}

					structExpr.Set("expressions", newExpressions)
				}
			}
		}
	}

	return expression
}
