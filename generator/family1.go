package generator

// Family 1: the base TRANSFORMS dict (generator.py lines 134-380) and all
// methods defined in generator.py lines 1108-2599.

import (
	"encoding/json"
	"fmt"
	"math/big"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/jonathan-fulton/sqlglot-go/exp"
	"github.com/jonathan-fulton/sqlglot-go/tokens"
)

func init() {
	registerHandlers(map[exp.Kind]handler{
		// JSON_PATH_PART_TRANSFORMS (sqlglot/jsonpath.py), spread into TRANSFORMS.
		exp.JSONPathFilter: func(g *Generator, e *exp.Expression) string {
			return "?" + g.f1Str(e.Get("this"))
		},
		exp.JSONPathKey: func(g *Generator, e *exp.Expression) string {
			return g.f1JSONPathKeySQL(e)
		},
		exp.JSONPathRecursive: func(g *Generator, e *exp.Expression) string {
			if v := e.Get("this"); truthyValue(v) {
				return ".." + g.f1Str(v)
			}
			return ".."
		},
		exp.JSONPathRoot: func(g *Generator, e *exp.Expression) string { return "$" },
		exp.JSONPathScript: func(g *Generator, e *exp.Expression) string {
			return "(" + g.f1Str(e.Get("this"))
		},
		exp.JSONPathSelector: func(g *Generator, e *exp.Expression) string {
			return "[" + g.f1JSONPathPart(e.Get("this")) + "]"
		},
		exp.JSONPathSlice: func(g *Generator, e *exp.Expression) string {
			var parts []string
			for _, key := range []string{"start", "end", "step"} {
				p := e.Get(key)
				if p == nil {
					continue
				}
				if b, ok := p.(bool); ok && !b {
					parts = append(parts, "")
				} else {
					parts = append(parts, g.f1JSONPathPart(p))
				}
			}
			return strings.Join(parts, ":")
		},
		exp.JSONPathSubscript: func(g *Generator, e *exp.Expression) string {
			return g.f1JSONPathSubscriptSQL(e)
		},
		exp.JSONPathUnion: func(g *Generator, e *exp.Expression) string {
			var parts []string
			for _, p := range e.GetList("expressions") {
				parts = append(parts, g.f1JSONPathPart(p))
			}
			return "[" + strings.Join(parts, ",") + "]"
		},
		exp.JSONPathWildcard: func(g *Generator, e *exp.Expression) string { return "*" },

		// Base TRANSFORMS dict.
		exp.Adjacent: f1BinaryHandler("-|-"),
		exp.AllowedValuesProperty: func(g *Generator, e *exp.Expression) string {
			return "ALLOWED_VALUES " + g.expressions(e, exprsOpts{Flat: true})
		},
		exp.AnalyzeColumns: func(g *Generator, e *exp.Expression) string { return g.sql(e, "this") },
		exp.AnalyzeWith: func(g *Generator, e *exp.Expression) string {
			return g.expressions(e, exprsOpts{Prefix: "WITH ", Sep: " "})
		},
		exp.ArrayContainsAll: f1BinaryHandler("@>"),
		exp.ArrayOverlaps:    f1BinaryHandler("&&"),
		exp.AssumeColumnConstraint: func(g *Generator, e *exp.Expression) string {
			return fmt.Sprintf("ASSUME (%s)", g.sql(e, "this"))
		},
		exp.AutoRefreshProperty: func(g *Generator, e *exp.Expression) string {
			return "AUTO REFRESH " + g.sql(e, "this")
		},
		exp.BackupProperty: func(g *Generator, e *exp.Expression) string {
			return "BACKUP " + g.sql(e, "this")
		},
		exp.CaseSpecificColumnConstraint: func(g *Generator, e *exp.Expression) string {
			if truthyValue(e.Get("not_")) {
				return "NOT CASESPECIFIC"
			}
			return "CASESPECIFIC"
		},
		exp.Ceil: func(g *Generator, e *exp.Expression) string { return g.f1CeilFloor(e) },
		exp.CharacterSetColumnConstraint: func(g *Generator, e *exp.Expression) string {
			return "CHARACTER SET " + g.sql(e, "this")
		},
		exp.CharacterSetProperty: func(g *Generator, e *exp.Expression) string {
			def := ""
			if truthyValue(e.Get("default")) {
				def = "DEFAULT "
			}
			return def + "CHARACTER SET=" + g.sql(e, "this")
		},
		exp.ClusteredColumnConstraint: func(g *Generator, e *exp.Expression) string {
			return "CLUSTERED (" + g.expressions(e, exprsOpts{Key: "this", NoIndent: true}) + ")"
		},
		exp.CollateColumnConstraint: func(g *Generator, e *exp.Expression) string {
			return "COLLATE " + g.sql(e, "this")
		},
		exp.CommentColumnConstraint: func(g *Generator, e *exp.Expression) string {
			return "COMMENT " + g.sql(e, "this")
		},
		exp.ConnectByRoot: func(g *Generator, e *exp.Expression) string {
			return "CONNECT_BY_ROOT " + g.sql(e, "this")
		},
		exp.ConvertToCharset: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("CONVERT", e.This(), e.Get("dest"), e.Get("source"))
		},
		exp.CopyGrantsProperty: f1Const("COPY GRANTS"),
		exp.CredentialsProperty: func(g *Generator, e *exp.Expression) string {
			return "CREDENTIALS=(" + g.expressions(e, exprsOpts{Key: "expressions", Sep: " "}) + ")"
		},
		exp.CurrentCatalog: f1Const("CURRENT_CATALOG"),
		exp.SessionUser:    f1Const("SESSION_USER"),
		exp.DateFormatColumnConstraint: func(g *Generator, e *exp.Expression) string {
			return "FORMAT " + g.sql(e, "this")
		},
		exp.DefaultColumnConstraint: func(g *Generator, e *exp.Expression) string {
			return "DEFAULT " + g.sql(e, "this")
		},
		exp.ApiProperty:         f1Const("API"),
		exp.ApplicationProperty: f1Const("APPLICATION"),
		exp.CatalogProperty:     f1Const("CATALOG"),
		exp.ComputeProperty:     f1Const("COMPUTE"),
		exp.DatabaseProperty:    f1Const("DATABASE"),
		exp.DynamicProperty:     f1Const("DYNAMIC"),
		exp.EmptyProperty:       f1Const("EMPTY"),
		exp.EncodeColumnConstraint: func(g *Generator, e *exp.Expression) string {
			return "ENCODE " + g.sql(e, "this")
		},
		exp.EndStatement: f1Const("END"),
		exp.EnviromentProperty: func(g *Generator, e *exp.Expression) string {
			return "ENVIRONMENT (" + g.expressions(e, exprsOpts{Flat: true}) + ")"
		},
		exp.HandlerProperty: func(g *Generator, e *exp.Expression) string {
			return "HANDLER " + g.sql(e, "this")
		},
		exp.ParameterStyleProperty: func(g *Generator, e *exp.Expression) string {
			return "PARAMETER STYLE " + g.sql(e, "this")
		},
		exp.EphemeralColumnConstraint: func(g *Generator, e *exp.Expression) string {
			if e.This() != nil {
				return "EPHEMERAL " + g.sql(e, "this")
			}
			return "EPHEMERAL"
		},
		exp.ExcludeColumnConstraint: func(g *Generator, e *exp.Expression) string {
			return "EXCLUDE " + strings.TrimLeftFunc(g.sql(e, "this"), unicode.IsSpace)
		},
		exp.ExecuteAsProperty: func(g *Generator, e *exp.Expression) string { return g.f1NakedProperty(e) },
		exp.Except:            func(g *Generator, e *exp.Expression) string { return g.setOperations(e) },
		exp.ExternalProperty:  f1Const("EXTERNAL"),
		exp.Floor:             func(g *Generator, e *exp.Expression) string { return g.f1CeilFloor(e) },
		exp.Get:               func(g *Generator, e *exp.Expression) string { return g.f1GetPutSQL(e) },
		exp.GlobalProperty:    f1Const("GLOBAL"),
		exp.HeapProperty:      f1Const("HEAP"),
		exp.HybridProperty:    f1Const("HYBRID"),
		exp.IcebergProperty:   f1Const("ICEBERG"),
		exp.InheritsProperty: func(g *Generator, e *exp.Expression) string {
			return "INHERITS (" + g.expressions(e, exprsOpts{Flat: true}) + ")"
		},
		exp.InlineLengthColumnConstraint: func(g *Generator, e *exp.Expression) string {
			return "INLINE LENGTH " + g.sql(e, "this")
		},
		exp.InputModelProperty: func(g *Generator, e *exp.Expression) string {
			return "INPUT" + g.sql(e, "this")
		},
		exp.Intersect: func(g *Generator, e *exp.Expression) string { return g.setOperations(e) },
		exp.IntervalSpan: func(g *Generator, e *exp.Expression) string {
			return g.sql(e, "this") + " TO " + g.sql(e, "expression")
		},
		exp.Int64: func(g *Generator, e *exp.Expression) string {
			return g.sql(exp.NewCast(e.This().Copy(), exp.New(exp.DataType, "this", exp.DTypeBIGINT)))
		},
		exp.JSONBContainsAnyTopKeys: f1BinaryHandler("?|"),
		exp.JSONBContainsAllTopKeys: f1BinaryHandler("?&"),
		exp.JSONBDeleteAtPath:       f1BinaryHandler("#-"),
		exp.JSONObject:              func(g *Generator, e *exp.Expression) string { return g.f1JSONObjectSQL(e, "") },
		exp.JSONObjectAgg:           func(g *Generator, e *exp.Expression) string { return g.f1JSONObjectSQL(e, "") },
		exp.LanguageProperty:        func(g *Generator, e *exp.Expression) string { return g.f1NakedProperty(e) },
		exp.LocationProperty:        func(g *Generator, e *exp.Expression) string { return g.f1NakedProperty(e) },
		exp.LogProperty: func(g *Generator, e *exp.Expression) string {
			if truthyValue(e.Get("no")) {
				return "NO LOG"
			}
			return "LOG"
		},
		exp.MaskingProperty:      f1Const("MASKING"),
		exp.MaterializedProperty: f1Const("MATERIALIZED"),
		exp.NetFunc: func(g *Generator, e *exp.Expression) string {
			return "NET." + g.sql(e, "this")
		},
		exp.NetworkProperty: f1Const("NETWORK"),
		exp.NonClusteredColumnConstraint: func(g *Generator, e *exp.Expression) string {
			return "NONCLUSTERED (" + g.expressions(e, exprsOpts{Key: "this", NoIndent: true}) + ")"
		},
		exp.NoPrimaryIndexProperty:            f1Const("NO PRIMARY INDEX"),
		exp.NotForReplicationColumnConstraint: f1Const("NOT FOR REPLICATION"),
		exp.OnCommitProperty: func(g *Generator, e *exp.Expression) string {
			if truthyValue(e.Get("delete")) {
				return "ON COMMIT DELETE ROWS"
			}
			return "ON COMMIT PRESERVE ROWS"
		},
		exp.OnProperty: func(g *Generator, e *exp.Expression) string {
			return "ON " + g.sql(e, "this")
		},
		exp.OnUpdateColumnConstraint: func(g *Generator, e *exp.Expression) string {
			return "ON UPDATE " + g.sql(e, "this")
		},
		// The operator is produced in `binary`.
		exp.Operator: f1BinaryHandler(""),
		exp.OutputModelProperty: func(g *Generator, e *exp.Expression) string {
			return "OUTPUT" + g.sql(e, "this")
		},
		exp.ExtendsLeft:  f1BinaryHandler("&<"),
		exp.ExtendsRight: f1BinaryHandler("&>"),
		exp.PathColumnConstraint: func(g *Generator, e *exp.Expression) string {
			return "PATH " + g.sql(e, "this")
		},
		exp.PartitionedByBucket: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("BUCKET", e.This(), e.Expr())
		},
		exp.PartitionByTruncate: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("TRUNCATE", e.This(), e.Expr())
		},
		exp.PivotAny: func(g *Generator, e *exp.Expression) string {
			return "ANY" + g.sql(e, "this")
		},
		exp.PositionalColumn: func(g *Generator, e *exp.Expression) string {
			return "#" + g.sql(e, "this")
		},
		exp.ProjectionPolicyColumnConstraint: func(g *Generator, e *exp.Expression) string {
			return "PROJECTION POLICY " + g.sql(e, "this")
		},
		exp.InvisibleColumnConstraint: f1Const("INVISIBLE"),
		exp.ZeroFillColumnConstraint:  f1Const("ZEROFILL"),
		exp.Put:                       func(g *Generator, e *exp.Expression) string { return g.f1GetPutSQL(e) },
		exp.RemoteWithConnectionModelProperty: func(g *Generator, e *exp.Expression) string {
			return "REMOTE WITH CONNECTION " + g.sql(e, "this")
		},
		exp.ReturnsProperty: func(g *Generator, e *exp.Expression) string {
			if truthyValue(e.Get("null")) {
				return "RETURNS NULL ON NULL INPUT"
			}
			return g.f1NakedProperty(e)
		},
		exp.RowAccessProperty: f1Const("ROW ACCESS"),
		exp.SafeFunc: func(g *Generator, e *exp.Expression) string {
			return "SAFE." + g.sql(e, "this")
		},
		exp.SampleProperty: func(g *Generator, e *exp.Expression) string {
			return "SAMPLE BY " + g.sql(e, "this")
		},
		exp.SecureProperty:              f1Const("SECURE"),
		exp.SecurityIntegrationProperty: f1Const("SECURITY"),
		exp.SetConfigProperty:           func(g *Generator, e *exp.Expression) string { return g.sql(e, "this") },
		exp.SetProperty: func(g *Generator, e *exp.Expression) string {
			if truthyValue(e.Get("multi")) {
				return "MULTISET"
			}
			return "SET"
		},
		exp.SettingsProperty: func(g *Generator, e *exp.Expression) string {
			return "SETTINGS" + g.seg("", " ") + g.expressions(e, exprsOpts{})
		},
		exp.SharingProperty: func(g *Generator, e *exp.Expression) string {
			return "SHARING=" + g.sql(e, "this")
		},
		exp.SqlReadWriteProperty: func(g *Generator, e *exp.Expression) string { return e.Name() },
		exp.SqlSecurityProperty: func(g *Generator, e *exp.Expression) string {
			return "SQL SECURITY " + g.sql(e, "this")
		},
		exp.StabilityProperty: func(g *Generator, e *exp.Expression) string { return e.Name() },
		exp.Stream: func(g *Generator, e *exp.Expression) string {
			return "STREAM " + g.sql(e, "this")
		},
		exp.StreamingTableProperty: f1Const("STREAMING"),
		exp.StrictProperty:         f1Const("STRICT"),
		exp.SwapTable: func(g *Generator, e *exp.Expression) string {
			return "SWAP WITH " + g.sql(e, "this")
		},
		exp.TableColumn: func(g *Generator, e *exp.Expression) string { return g.sql(e.This()) },
		exp.Tags: func(g *Generator, e *exp.Expression) string {
			return "TAG (" + g.expressions(e, exprsOpts{Flat: true}) + ")"
		},
		exp.TemporaryProperty: f1Const("TEMPORARY"),
		exp.TitleColumnConstraint: func(g *Generator, e *exp.Expression) string {
			return "TITLE " + g.sql(e, "this")
		},
		exp.ToMap: func(g *Generator, e *exp.Expression) string {
			return "MAP " + g.sql(e, "this")
		},
		exp.ToTableProperty: func(g *Generator, e *exp.Expression) string {
			return "TO " + g.sql(e.This())
		},
		exp.TransformModelProperty: func(g *Generator, e *exp.Expression) string {
			var args []any
			for _, x := range e.Expressions() {
				args = append(args, x)
			}
			return g.funcSQL("TRANSFORM", args...)
		},
		exp.TransientProperty: f1Const("TRANSIENT"),
		exp.VirtualProperty:   f1Const("VIRTUAL"),
		exp.TriggerExecute: func(g *Generator, e *exp.Expression) string {
			return "EXECUTE FUNCTION " + g.sql(e, "this")
		},
		exp.Union:            func(g *Generator, e *exp.Expression) string { return g.setOperations(e) },
		exp.UnloggedProperty: f1Const("UNLOGGED"),
		exp.UsingTemplateProperty: func(g *Generator, e *exp.Expression) string {
			return "USING TEMPLATE " + g.sql(e, "this")
		},
		exp.UsingData: func(g *Generator, e *exp.Expression) string {
			return "USING DATA " + g.sql(e, "this")
		},
		exp.UppercaseColumnConstraint: f1Const("UPPERCASE"),
		exp.UtcDate: func(g *Generator, e *exp.Expression) string {
			return g.sql(exp.New(exp.CurrentDate, "this", f1LiteralString("UTC")))
		},
		exp.UtcTime: func(g *Generator, e *exp.Expression) string {
			return g.sql(exp.New(exp.CurrentTime, "this", f1LiteralString("UTC")))
		},
		exp.UtcTimestamp: func(g *Generator, e *exp.Expression) string {
			return g.sql(exp.New(exp.CurrentTimestamp, "this", f1LiteralString("UTC")))
		},
		exp.Variadic: func(g *Generator, e *exp.Expression) string {
			return "VARIADIC " + g.sql(e, "this")
		},
		exp.VarMap: func(g *Generator, e *exp.Expression) string {
			return g.funcSQL("MAP", e.Get("keys"), e.Get("values"))
		},
		exp.ViewAttributeProperty: func(g *Generator, e *exp.Expression) string {
			return "WITH " + g.sql(e, "this")
		},
		exp.VolatileProperty: f1Const("VOLATILE"),
		exp.WithJournalTableProperty: func(g *Generator, e *exp.Expression) string {
			return "WITH JOURNAL TABLE=" + g.sql(e, "this")
		},
		exp.WithProcedureOptions: func(g *Generator, e *exp.Expression) string {
			return "WITH " + g.expressions(e, exprsOpts{Flat: true})
		},
		exp.WithSchemaBindingProperty: func(g *Generator, e *exp.Expression) string {
			return "WITH SCHEMA " + g.sql(e, "this")
		},
		exp.WithOperator: func(g *Generator, e *exp.Expression) string {
			return g.sql(e, "this") + " WITH " + g.sql(e, "op")
		},
		exp.ForceProperty: f1Const("FORCE"),

		// <key>_sql methods ported below (lines 1108-2599) for kinds that are
		// not in the base TRANSFORMS dict.
		exp.Uncache:                             (*Generator).uncacheSQL,
		exp.Cache:                               (*Generator).cacheSQL,
		exp.CharacterSet:                        (*Generator).charactersetSQL,
		exp.Column:                              (*Generator).columnSQL,
		exp.Pseudocolumn:                        (*Generator).pseudocolumnSQL,
		exp.ColumnPosition:                      (*Generator).columnpositionSQL,
		exp.ColumnDef:                           (*Generator).columndefSQL,
		exp.ColumnConstraint:                    (*Generator).columnconstraintSQL,
		exp.ComputedColumnConstraint:            (*Generator).computedcolumnconstraintSQL,
		exp.AutoIncrementColumnConstraint:       (*Generator).autoincrementcolumnconstraintSQL,
		exp.CompressColumnConstraint:            (*Generator).compresscolumnconstraintSQL,
		exp.GeneratedAsIdentityColumnConstraint: (*Generator).generatedasidentitycolumnconstraintSQL,
		exp.GeneratedAsRowColumnConstraint:      (*Generator).generatedasrowcolumnconstraintSQL,
		exp.PeriodForSystemTimeConstraint:       (*Generator).periodforsystemtimeconstraintSQL,
		exp.NotNullColumnConstraint:             (*Generator).notnullcolumnconstraintSQL,
		exp.PrimaryKeyColumnConstraint:          (*Generator).primarykeycolumnconstraintSQL,
		exp.UniqueColumnConstraint:              (*Generator).uniquecolumnconstraintSQL,
		exp.InOutColumnConstraint:               (*Generator).inoutcolumnconstraintSQL,
		exp.Create:                              (*Generator).createSQL,
		exp.SequenceProperties:                  (*Generator).sequencepropertiesSQL,
		exp.TriggerProperties:                   (*Generator).triggerpropertiesSQL,
		exp.TriggerReferencing:                  (*Generator).triggerreferencingSQL,
		exp.TriggerEvent:                        (*Generator).triggereventSQL,
		exp.Clone:                               (*Generator).cloneSQL,
		exp.Describe:                            (*Generator).describeSQL,
		exp.Heredoc:                             (*Generator).heredocSQL,
		exp.With:                                (*Generator).withSQL,
		exp.CTE:                                 (*Generator).cteSQL,
		exp.TableAlias:                          (*Generator).tablealiasSQL,
		exp.BitString:                           (*Generator).bitstringSQL,
		exp.HexString:                           (*Generator).hexstringSQL,
		exp.ByteString:                          (*Generator).bytestringSQL,
		exp.UnicodeString:                       (*Generator).unicodestringSQL,
		exp.RawString:                           (*Generator).rawstringSQL,
		exp.DataTypeParam:                       (*Generator).datatypeparamSQL,
		exp.DataType:                            (*Generator).datatypeSQL,
		exp.Directory:                           (*Generator).directorySQL,
		exp.Delete:                              (*Generator).deleteSQL,
		exp.Drop:                                (*Generator).dropSQL,
		exp.Fetch:                               (*Generator).fetchSQL,
		exp.LimitOptions:                        (*Generator).limitoptionsSQL,
		exp.Filter:                              (*Generator).filterSQL,
		exp.Hint:                                (*Generator).hintSQL,
		exp.IndexParameters:                     (*Generator).indexparametersSQL,
		exp.Index:                               (*Generator).indexSQL,
		exp.Identifier:                          (*Generator).identifierSQL,
		exp.Hex:                                 (*Generator).hexSQL,
		exp.LowerHex:                            (*Generator).lowerhexSQL,
		exp.InputOutputFormat:                   (*Generator).inputoutputformatSQL,
		exp.National:                            (*Generator).nationalSQL,
		exp.Partition:                           (*Generator).partitionSQL,
		exp.Properties:                          (*Generator).propertiesSQL,
		exp.Property:                            (*Generator).propertySQL,
		exp.UuidProperty:                        (*Generator).uuidpropertySQL,
		exp.LikeProperty:                        (*Generator).likepropertySQL,
		exp.FallbackProperty:                    (*Generator).fallbackpropertySQL,
		exp.JournalProperty:                     (*Generator).journalpropertySQL,
		exp.FreespaceProperty:                   (*Generator).freespacepropertySQL,
		exp.ChecksumProperty:                    (*Generator).checksumpropertySQL,
		exp.MergeBlockRatioProperty:             (*Generator).mergeblockratiopropertySQL,
		exp.ModuleProperty:                      (*Generator).modulepropertySQL,
		exp.DataBlocksizeProperty:               (*Generator).datablocksizepropertySQL,
		exp.BlockCompressionProperty:            (*Generator).blockcompressionpropertySQL,
		exp.IsolatedLoadingProperty:             (*Generator).isolatedloadingpropertySQL,
		exp.PartitionBoundSpec:                  (*Generator).partitionboundspecSQL,
		exp.PartitionedOfProperty:               (*Generator).partitionedofpropertySQL,
		exp.LockingProperty:                     (*Generator).lockingpropertySQL,
		exp.WithDataProperty:                    (*Generator).withdatapropertySQL,
		exp.WithSystemVersioningProperty:        (*Generator).withsystemversioningpropertySQL,
		exp.Insert:                              (*Generator).insertSQL,
		exp.Introducer:                          (*Generator).introducerSQL,
		exp.Kill:                                (*Generator).killSQL,
		exp.PseudoType:                          (*Generator).pseudotypeSQL,
		exp.ObjectIdentifier:                    (*Generator).objectidentifierSQL,
		exp.OnConflict:                          (*Generator).onconflictSQL,
		exp.Returning:                           (*Generator).returningSQL,
		exp.RowFormatDelimitedProperty:          (*Generator).rowformatdelimitedpropertySQL,
		exp.WithTableHint:                       (*Generator).withtablehintSQL,
		exp.IndexTableHint:                      (*Generator).indextablehintSQL,
		exp.HistoricalData:                      (*Generator).historicaldataSQL,
		exp.Table:                               (*Generator).tableSQL,
		exp.TableFromRows:                       (*Generator).tablefromrowsSQL,
		exp.TableSample:                         (*Generator).tablesampleSQL,
		exp.Pivot:                               (*Generator).pivotSQL,
		exp.Version:                             (*Generator).versionSQL,
		exp.Tuple:                               (*Generator).tupleSQL,
	})
}

// f1Const builds a handler returning a constant string (lambda *_: "X").
func f1Const(s string) handler {
	return func(g *Generator, e *exp.Expression) string { return s }
}

// f1BinaryHandler builds a handler for lambda self, e: self.binary(e, op).
func f1BinaryHandler(op string) handler {
	return func(g *Generator, e *exp.Expression) string { return g.f1Binary(e, op) }
}

// f1LiteralString mirrors exp.Literal.string(x).
func f1LiteralString(s string) *exp.Expression {
	return exp.New(exp.Literal, "this", s, "is_string", true)
}

// f1LiteralNumber mirrors exp.Literal.number(x).
func f1LiteralNumber(v any) *exp.Expression {
	return exp.New(exp.Literal, "this", fmt.Sprint(v), "is_string", false)
}

// uncache_sql
func (g *Generator) uncacheSQL(e *exp.Expression) string {
	table := g.sql(e, "this")
	existsSQL := ""
	if truthyValue(e.Get("exists")) {
		existsSQL = " IF EXISTS"
	}
	return fmt.Sprintf("UNCACHE TABLE%s %s", existsSQL, table)
}

// cache_sql
func (g *Generator) cacheSQL(e *exp.Expression) string {
	lazy := ""
	if truthyValue(e.Get("lazy")) {
		lazy = " LAZY"
	}
	table := g.sql(e, "this")
	options := ""
	if optionsList := e.GetList("options"); len(optionsList) > 0 {
		options = fmt.Sprintf(" OPTIONS(%s = %s)", g.sql(optionsList[0]), g.sql(optionsList[1]))
	}
	sql := g.sql(e, "expression")
	if sql != "" {
		sql = " AS" + g.sep(" ") + sql
	}
	sql = fmt.Sprintf("CACHE%s TABLE %s%s%s", lazy, table, options, sql)
	return g.prependCTEs(e, sql)
}

// characterset_sql
func (g *Generator) charactersetSQL(e *exp.Expression) string {
	def := ""
	if truthyValue(e.Get("default")) {
		def = "DEFAULT "
	}
	return def + "CHARACTER SET=" + g.sql(e, "this")
}

// column_parts
func (g *Generator) columnPartsBase(e *exp.Expression) string {
	var parts []string
	for _, key := range []string{"catalog", "db", "table", "this"} {
		part := e.Get(key)
		if truthyValue(part) {
			parts = append(parts, g.sql(part))
		}
	}
	return strings.Join(parts, ".")
}

// column_sql
func (g *Generator) columnSQL(e *exp.Expression) string {
	joinMark := ""
	if truthyValue(e.Get("join_mark")) {
		joinMark = " (+)"
	}

	if joinMark != "" && !g.flags.SupportsColumnJoinMarks {
		joinMark = ""
		g.unsupported("Outer join syntax using the (+) operator is not supported.")
	}

	return g.columnParts(e) + joinMark
}

// pseudocolumn_sql
func (g *Generator) pseudocolumnSQL(e *exp.Expression) string {
	return g.columnSQL(e)
}

// columnposition_sql
func (g *Generator) columnpositionSQL(e *exp.Expression) string {
	this := g.sql(e, "this")
	if this != "" {
		this = " " + this
	}
	position := g.sql(e, "position")
	return position + this
}

// columndef_sql
func (g *Generator) columndefSQL(e *exp.Expression) string {
	return g.columndefSQLSep(e, " ")
}

func (g *Generator) columndefSQLSep(e *exp.Expression, sep string) string {
	column := g.sql(e, "this")
	kind := g.sql(e, "kind")
	constraints := g.expressions(e, exprsOpts{Key: "constraints", Sep: " ", Flat: true})
	exists := ""
	if truthyValue(e.Get("exists")) {
		exists = "IF NOT EXISTS "
	}
	if kind != "" {
		kind = sep + kind
	}
	if constraints != "" {
		constraints = " " + constraints
	}
	position := g.sql(e, "position")
	if position != "" {
		position = " " + position
	}

	if e.Find(exp.ComputedColumnConstraint) != nil && !g.settings.ComputedColumnWithType {
		kind = ""
	}

	return exists + column + kind + constraints + position
}

// columnconstraint_sql
func (g *Generator) columnconstraintSQL(e *exp.Expression) string {
	this := g.sql(e, "this")
	kindSQL := strings.TrimSpace(g.sql(e, "kind"))
	if this != "" {
		return fmt.Sprintf("CONSTRAINT %s %s", this, kindSQL)
	}
	return kindSQL
}

// computedcolumnconstraint_sql
func (g *Generator) computedcolumnconstraintSQL(e *exp.Expression) string {
	this := g.sql(e, "this")
	persisted := ""
	if truthyValue(e.Get("not_null")) {
		persisted = " PERSISTED NOT NULL"
	} else if truthyValue(e.Get("persisted")) {
		persisted = " PERSISTED"
	}
	return "AS " + this + persisted
}

// autoincrementcolumnconstraint_sql
func (g *Generator) autoincrementcolumnconstraintSQL(e *exp.Expression) string {
	return g.tokenSQL(tokens.AUTO_INCREMENT)
}

// compresscolumnconstraint_sql
func (g *Generator) compresscolumnconstraintSQL(e *exp.Expression) string {
	var this string
	if _, isList := e.Get("this").([]any); isList {
		this = g.wrap(g.expressions(e, exprsOpts{Key: "this", Flat: true}))
	} else {
		this = g.sql(e, "this")
	}
	return "COMPRESS " + this
}

// generatedasidentitycolumnconstraint_sql
func (g *Generator) generatedasidentitycolumnconstraintSQL(e *exp.Expression) string {
	this := ""
	if e.Get("this") != nil {
		onNull := ""
		if truthyValue(e.Get("on_null")) {
			onNull = " ON NULL"
		}
		if truthyValue(e.Get("this")) {
			this = " ALWAYS"
		} else {
			this = " BY DEFAULT" + onNull
		}
	}

	start := ""
	if v := e.Get("start"); truthyValue(v) {
		start = "START WITH " + g.f1Str(v)
	}
	increment := ""
	if v := e.Get("increment"); truthyValue(v) {
		increment = " INCREMENT BY " + g.f1Str(v)
	}
	minvalue := ""
	if v := e.Get("minvalue"); truthyValue(v) {
		minvalue = " MINVALUE " + g.f1Str(v)
	}
	maxvalue := ""
	if v := e.Get("maxvalue"); truthyValue(v) {
		maxvalue = " MAXVALUE " + g.f1Str(v)
	}
	cycle := e.Get("cycle")
	cycleSQL := ""

	if cycle != nil {
		if truthyValue(cycle) {
			cycleSQL = " CYCLE"
		} else {
			cycleSQL = " NO CYCLE"
		}
		if start == "" && increment == "" {
			cycleSQL = strings.TrimSpace(cycleSQL)
		}
	}

	sequenceOpts := ""
	if start != "" || increment != "" || cycleSQL != "" {
		sequenceOpts = start + increment + minvalue + maxvalue + cycleSQL
		sequenceOpts = " (" + strings.TrimSpace(sequenceOpts) + ")"
	}

	expr := g.sql(e, "expression")
	if expr != "" {
		expr = "(" + expr + ")"
	} else {
		expr = "IDENTITY"
	}

	return "GENERATED" + this + " AS " + expr + sequenceOpts
}

// generatedasrowcolumnconstraint_sql
func (g *Generator) generatedasrowcolumnconstraintSQL(e *exp.Expression) string {
	start := "END"
	if truthyValue(e.Get("start")) {
		start = "START"
	}
	hidden := ""
	if truthyValue(e.Get("hidden")) {
		hidden = " HIDDEN"
	}
	return "GENERATED ALWAYS AS ROW " + start + hidden
}

// periodforsystemtimeconstraint_sql
func (g *Generator) periodforsystemtimeconstraintSQL(e *exp.Expression) string {
	return fmt.Sprintf("PERIOD FOR SYSTEM_TIME (%s, %s)", g.sql(e, "this"), g.sql(e, "expression"))
}

// notnullcolumnconstraint_sql
func (g *Generator) notnullcolumnconstraintSQL(e *exp.Expression) string {
	if truthyValue(e.Get("allow_null")) {
		return "NULL"
	}
	return "NOT NULL"
}

// primarykeycolumnconstraint_sql
func (g *Generator) primarykeycolumnconstraintSQL(e *exp.Expression) string {
	if desc, ok := e.Get("desc").(bool); ok {
		if desc {
			return "PRIMARY KEY DESC"
		}
		return "PRIMARY KEY ASC"
	}
	options := g.expressions(e, exprsOpts{Key: "options", Flat: true, Sep: " "})
	if options != "" {
		options = " " + options
	}
	return "PRIMARY KEY" + options
}

// uniquecolumnconstraint_sql
func (g *Generator) uniquecolumnconstraintSQL(e *exp.Expression) string {
	this := g.sql(e, "this")
	if this != "" {
		this = " " + this
	}
	indexType := ""
	if v := e.Get("index_type"); truthyValue(v) {
		indexType = " USING " + g.f1Str(v)
	}
	onConflict := g.sql(e, "on_conflict")
	if onConflict != "" {
		onConflict = " " + onConflict
	}
	nullsSQL := ""
	if truthyValue(e.Get("nulls")) {
		nullsSQL = " NULLS NOT DISTINCT"
	}
	options := g.expressions(e, exprsOpts{Key: "options", Flat: true, Sep: " "})
	if options != "" {
		options = " " + options
	}
	return "UNIQUE" + nullsSQL + this + indexType + onConflict + options
}

// inoutcolumnconstraint_sql
func (g *Generator) inoutcolumnconstraintSQL(e *exp.Expression) string {
	input := truthyValue(e.Get("input_"))
	output := truthyValue(e.Get("output"))
	variadic := truthyValue(e.Get("variadic"))

	// VARIADIC is mutually exclusive with IN/OUT/INOUT
	if variadic {
		return "VARIADIC"
	}

	if input && output {
		return "IN" + g.settings.InoutSeparator + "OUT"
	}
	if input {
		return "IN"
	}
	if output {
		return "OUT"
	}

	return ""
}

// createable_sql
func (g *Generator) createableSQLBase(e *exp.Expression, locations map[string][]*exp.Expression) string {
	return g.sql(e, "this")
}

// createableSQL dispatches to a dialect override or the base implementation.
func (g *Generator) createableSQL(e *exp.Expression, locations map[string][]*exp.Expression) string {
	if f := g.virtual.CreateableSQL; f != nil {
		return f(g, e, locations)
	}
	return g.createableSQLBase(e, locations)
}

// create_sql
func (g *Generator) createSQL(e *exp.Expression) string {
	kind := g.sql(e, "kind")
	if mapped := g.flags.InverseCreatableKindMapping[kind]; mapped != "" {
		kind = mapped
	}

	properties := e.GetExpr("properties")

	if kind == "TRIGGER" && properties != nil {
		propExprs := properties.Expressions()
		if len(propExprs) > 0 && propExprs[0].Is(exp.TriggerProperties) &&
			truthyValue(propExprs[0].Get("constraint")) {
			kind = "CONSTRAINT " + kind
		}
	}

	propertiesLocs := map[string][]*exp.Expression{}
	if properties != nil {
		propertiesLocs = g.locateProperties(properties)
	}

	this := g.createableSQL(e, propertiesLocs)

	propertiesSQL := ""
	if len(propertiesLocs["POST_SCHEMA"]) > 0 || len(propertiesLocs["POST_WITH"]) > 0 {
		propsList := append(append([]*exp.Expression{}, propertiesLocs["POST_SCHEMA"]...),
			propertiesLocs["POST_WITH"]...)
		propsAst := exp.New(exp.Properties, "expressions", exp.ToList(propsList))
		f1SetParent(propsAst, e)
		propertiesSQL = g.sql(propsAst)

		if len(propertiesLocs["POST_SCHEMA"]) > 0 {
			propertiesSQL = g.sep(" ") + propertiesSQL
		} else if !g.Pretty {
			// Standalone POST_WITH properties need a leading whitespace in non-pretty mode
			propertiesSQL = " " + propertiesSQL
		}
	}

	begin := ""
	if truthyValue(e.Get("begin")) {
		begin = " BEGIN"
	}

	expressionSQL := g.sql(e, "expression")
	if expressionSQL != "" {
		expressionSQL = begin + g.sep(" ") + expressionSQL

		if !e.Expr().Is(exp.MacroOverloads) &&
			(g.settings.CreateFunctionReturnAs || !e.Expr().Is(exp.Return)) {
			postaliasPropsSQL := ""
			if len(propertiesLocs["POST_ALIAS"]) > 0 {
				postaliasPropsSQL = g.propertiesOpts(
					exp.New(exp.Properties, "expressions", exp.ToList(propertiesLocs["POST_ALIAS"])),
					"", ", ", "", false,
				)
			}
			if postaliasPropsSQL != "" {
				postaliasPropsSQL = " " + postaliasPropsSQL
			}
			expressionSQL = " AS" + postaliasPropsSQL + expressionSQL
		}
	}

	postindexPropsSQL := ""
	if len(propertiesLocs["POST_INDEX"]) > 0 {
		postindexPropsSQL = g.propertiesOpts(
			exp.New(exp.Properties, "expressions", exp.ToList(propertiesLocs["POST_INDEX"])),
			" ", ", ", "", false,
		)
	}

	indexes := g.expressions(e, exprsOpts{Key: "indexes", NoIndent: true, Sep: " "})
	if indexes != "" {
		indexes = " " + indexes
	}
	indexSQL := indexes + postindexPropsSQL

	replace := ""
	if truthyValue(e.Get("replace")) {
		replace = " OR REPLACE"
	}
	refresh := ""
	if truthyValue(e.Get("refresh")) {
		refresh = " OR REFRESH"
	}
	unique := ""
	if truthyValue(e.Get("unique")) {
		unique = " UNIQUE"
	}

	clusteredSQL := ""
	if clustered, ok := e.Get("clustered").(bool); ok {
		if clustered {
			clusteredSQL = " CLUSTERED COLUMNSTORE"
		} else {
			clusteredSQL = " NONCLUSTERED COLUMNSTORE"
		}
	}

	postcreatePropsSQL := ""
	if len(propertiesLocs["POST_CREATE"]) > 0 {
		postcreatePropsSQL = g.propertiesOpts(
			exp.New(exp.Properties, "expressions", exp.ToList(propertiesLocs["POST_CREATE"])),
			" ", " ", "", false,
		)
	}

	modifiers := clusteredSQL + replace + refresh + unique + postcreatePropsSQL

	postexpressionPropsSQL := ""
	if len(propertiesLocs["POST_EXPRESSION"]) > 0 {
		postexpressionPropsSQL = g.propertiesOpts(
			exp.New(exp.Properties, "expressions", exp.ToList(propertiesLocs["POST_EXPRESSION"])),
			" ", " ", "", false,
		)
	}

	concurrently := ""
	if truthyValue(e.Get("concurrently")) {
		concurrently = " CONCURRENTLY"
	}
	existsSQL := ""
	if truthyValue(e.Get("exists")) {
		existsSQL = " IF NOT EXISTS"
	}
	noSchemaBinding := ""
	if truthyValue(e.Get("no_schema_binding")) {
		noSchemaBinding = " WITH NO SCHEMA BINDING"
	}

	clone := g.sql(e, "clone")
	if clone != "" {
		clone = " " + clone
	}

	var propertiesExpression string
	if g.settings.ExpressionPrecedesPropertiesCreatables[kind] {
		propertiesExpression = expressionSQL + propertiesSQL
	} else {
		propertiesExpression = propertiesSQL + expressionSQL
	}

	expressionSQL = fmt.Sprintf("CREATE%s %s%s%s %s%s%s%s%s%s",
		modifiers, kind, concurrently, existsSQL, this, propertiesExpression,
		postexpressionPropsSQL, indexSQL, noSchemaBinding, clone)
	return g.prependCTEs(e, expressionSQL)
}

// sequenceproperties_sql
func (g *Generator) sequencepropertiesSQL(e *exp.Expression) string {
	start := g.sql(e, "start")
	if start != "" {
		start = "START WITH " + start
	}
	increment := g.sql(e, "increment")
	if increment != "" {
		increment = " INCREMENT BY " + increment
	}
	minvalue := g.sql(e, "minvalue")
	if minvalue != "" {
		minvalue = " MINVALUE " + minvalue
	}
	maxvalue := g.sql(e, "maxvalue")
	if maxvalue != "" {
		maxvalue = " MAXVALUE " + maxvalue
	}
	owned := g.sql(e, "owned")
	if owned != "" {
		owned = " OWNED BY " + owned
	}

	cache := e.Get("cache")
	cacheStr := ""
	if cache != nil {
		if b, ok := cache.(bool); ok && b {
			cacheStr = " CACHE"
		} else {
			cacheStr = " CACHE " + g.f1Str(cache)
		}
	}

	options := g.expressions(e, exprsOpts{Key: "options", Flat: true, Sep: " "})
	if options != "" {
		options = " " + options
	}

	return strings.TrimLeftFunc(
		start+increment+minvalue+maxvalue+cacheStr+options+owned, unicode.IsSpace)
}

// triggerproperties_sql
func (g *Generator) triggerpropertiesSQL(e *exp.Expression) string {
	timing := g.f1StrOrEmpty(e.Get("timing"))
	var eventSQLs []string
	for _, event := range e.GetList("events") {
		eventSQLs = append(eventSQLs, g.sql(event))
	}
	events := strings.Join(eventSQLs, " OR ")
	timingEvents := ""
	if timing != "" || events != "" {
		timingEvents = strings.TrimSpace(timing + " " + events)
	}

	parts := []string{timingEvents, "ON", g.sql(e, "table")}

	if referencedTable := e.Get("referenced_table"); truthyValue(referencedTable) {
		parts = append(parts, "FROM", g.sql(referencedTable))
	}

	if deferrable := e.Get("deferrable"); truthyValue(deferrable) {
		parts = append(parts, g.f1Str(deferrable))
	}

	if initially := e.Get("initially"); truthyValue(initially) {
		parts = append(parts, "INITIALLY "+g.f1Str(initially))
	}

	if referencing := e.Get("referencing"); truthyValue(referencing) {
		parts = append(parts, g.sql(referencing))
	}

	if forEach := e.Get("for_each"); truthyValue(forEach) {
		parts = append(parts, "FOR EACH "+g.f1Str(forEach))
	}

	if when := e.Get("when"); truthyValue(when) {
		parts = append(parts, fmt.Sprintf("WHEN (%s)", g.sql(when)))
	}

	parts = append(parts, g.sql(e, "execute"))

	return strings.Join(parts, g.sep(" "))
}

// triggerreferencing_sql
func (g *Generator) triggerreferencingSQL(e *exp.Expression) string {
	var parts []string

	if oldAlias := e.Get("old"); truthyValue(oldAlias) {
		parts = append(parts, "OLD TABLE AS "+g.sql(oldAlias))
	}

	if newAlias := e.Get("new"); truthyValue(newAlias) {
		parts = append(parts, "NEW TABLE AS "+g.sql(newAlias))
	}

	return "REFERENCING " + strings.Join(parts, " ")
}

// triggerevent_sql
func (g *Generator) triggereventSQL(e *exp.Expression) string {
	if truthyValue(e.Get("columns")) {
		return fmt.Sprintf("%s OF %s", g.f1Str(e.Get("this")),
			g.expressions(e, exprsOpts{Key: "columns", Flat: true}))
	}
	return g.sql(e, "this")
}

// clone_sql
func (g *Generator) cloneSQL(e *exp.Expression) string {
	this := g.sql(e, "this")
	shallow := ""
	if truthyValue(e.Get("shallow")) {
		shallow = "SHALLOW "
	}
	keyword := "CLONE"
	if truthyValue(e.Get("copy")) && g.settings.SupportsTableCopy {
		keyword = "COPY"
	}
	return shallow + keyword + " " + this
}

// describe_sql
func (g *Generator) describeSQL(e *exp.Expression) string {
	style := ""
	if v := e.Get("style"); truthyValue(v) {
		style = " " + g.f1Str(v)
	}
	partition := g.sql(e, "partition")
	if partition != "" {
		partition = " " + partition
	}
	format := g.sql(e, "format")
	if format != "" {
		format = " " + format
	}
	asJSON := ""
	if truthyValue(e.Get("as_json")) {
		asJSON = " AS JSON"
	}

	return fmt.Sprintf("DESCRIBE%s%s %s%s%s", style, format, g.sql(e, "this"), partition, asJSON)
}

// heredoc_sql
func (g *Generator) heredocSQL(e *exp.Expression) string {
	tag := g.sql(e, "tag")
	return fmt.Sprintf("$%s$%s$%s$", tag, g.sql(e, "this"), tag)
}

// prepend_ctes
func (g *Generator) prependCTEs(e *exp.Expression, sql string) string {
	with := g.sql(e, "with_")
	if with != "" {
		sql = with + g.sep(" ") + sql
	}
	return sql
}

// with_sql
func (g *Generator) withSQL(e *exp.Expression) string {
	sql := g.expressions(e, exprsOpts{Flat: true})
	recursive := ""
	if g.settings.CteRecursiveKeywordRequired && truthyValue(e.Get("recursive")) {
		recursive = "RECURSIVE "
	}
	search := g.sql(e, "search")
	if search != "" {
		search = " " + search
	}

	return "WITH " + recursive + sql + search
}

// cte_sql
func (g *Generator) cteSQL(e *exp.Expression) string {
	alias := e.GetExpr("alias")
	if alias != nil {
		alias.AddComments(e.PopComments(), false)
	}

	aliasSQL := g.sql(e, "alias")

	materialized := ""
	if v, ok := e.Get("materialized").(bool); ok {
		if !v {
			materialized = "NOT MATERIALIZED "
		} else {
			materialized = "MATERIALIZED "
		}
	} else if truthyValue(e.Get("materialized")) {
		materialized = "MATERIALIZED "
	}

	keyExpressions := g.expressions(e, exprsOpts{Key: "key_expressions", Flat: true})
	if keyExpressions != "" {
		keyExpressions = fmt.Sprintf(" USING KEY (%s)", keyExpressions)
	}

	return fmt.Sprintf("%s%s AS %s%s", aliasSQL, keyExpressions, materialized, g.wrap(e))
}

// tablealias_sql
func (g *Generator) tablealiasSQL(e *exp.Expression) string {
	alias := g.sql(e, "this")
	columns := g.expressions(e, exprsOpts{Key: "columns", Flat: true})
	if columns != "" {
		columns = "(" + columns + ")"
	}

	if columns != "" && !g.settings.SupportsTableAliasColumns &&
		!(g.settings.SupportsNamedCteColumns && e.Parent().Is(exp.CTE)) {
		columns = ""
		g.unsupported("Named columns are not supported in table alias.")
	}

	if alias == "" && !g.flags.UnnestColumnOnly {
		alias = g.nextName()
	}

	return alias + columns
}

// bitstring_sql
func (g *Generator) bitstringSQL(e *exp.Expression) string {
	this := g.sql(e, "this")
	if f1StrPtr(g.flags.BitStart) != "" {
		return f1StrPtr(g.flags.BitStart) + this + f1StrPtr(g.flags.BitEnd)
	}
	return f1IntString(this, 2)
}

// hexstring_sql
func (g *Generator) hexstringSQL(e *exp.Expression) string {
	return g.hexstringSQLRepr(e, "")
}

func (g *Generator) hexstringSQLRepr(e *exp.Expression, binaryFunctionRepr string) string {
	this := g.sql(e, "this")
	isIntegerType := truthyValue(e.Get("is_integer"))
	hexStart := f1StrPtr(g.flags.HexStart)

	if (isIntegerType && !g.flags.HexStringIsIntegerType) ||
		(hexStart == "" && binaryFunctionRepr == "") {
		// Integer representation will be returned if:
		// - The read dialect treats the hex value as integer literal but not the write
		// - The transpilation is not supported (write dialect hasn't set HEX_START or the param flag)
		return f1IntString(this, 16)
	}

	if !isIntegerType {
		// Read dialect treats the hex value as BINARY/BLOB
		if binaryFunctionRepr != "" {
			// The write dialect supports the transpilation to its equivalent BINARY/BLOB
			return g.funcSQL(binaryFunctionRepr, f1LiteralString(this))
		}
		if g.flags.HexStringIsIntegerType {
			// The write dialect does not support the transpilation, it'll treat the hex value as INTEGER
			g.unsupported("Unsupported transpilation from BINARY/BLOB hex string")
		}
	}

	return hexStart + this + f1StrPtr(g.flags.HexEnd)
}

// bytestring_sql
func (g *Generator) bytestringSQL(e *exp.Expression) string {
	this := g.sql(e, "this")
	byteStart := f1StrPtr(g.flags.ByteStart)
	if byteStart != "" {
		escapedByteString := g.f1EscapeStr(this, false, f1StrPtr(g.flags.ByteEnd), g.escapedByteQuoteEnd, true)
		isBytes := truthyValue(e.Get("is_bytes"))
		delimitedByteString := byteStart + escapedByteString + f1StrPtr(g.flags.ByteEnd)
		if isBytes && !g.flags.ByteStringIsBytesType {
			return g.f1CastText(delimitedByteString, exp.DTypeBINARY)
		}
		if !isBytes && g.flags.ByteStringIsBytesType {
			return g.f1CastText(delimitedByteString, exp.DTypeVARCHAR)
		}

		return delimitedByteString
	}

	if tokens.SettingsFor(g.DialectName).StringEscapes['\\'] {
		return g.sql(f1LiteralString(this))
	}

	g.unsupported(fmt.Sprintf("Byte strings are not supported for %s", g.f1DialectClassName()))
	return ""
}

// unicodestring_sql
func (g *Generator) unicodestringSQL(e *exp.Expression) string {
	this := g.sql(e, "this")
	escape := e.GetExpr("escape")

	unicodeStart := f1StrPtr(g.flags.UnicodeStart)
	var escapeSubstitute, leftQuote, rightQuote string
	if unicodeStart != "" {
		escapeSubstitute = `\$1` // r"\\\1"
		leftQuote, rightQuote = unicodeStart, f1StrPtr(g.flags.UnicodeEnd)
	} else {
		escapeSubstitute = `\u$1` // r"\\u\1"
		leftQuote, rightQuote = g.flags.QuoteStart, g.flags.QuoteEnd
	}

	var escapePattern *regexp.Regexp
	escapeSQL := ""
	if escape != nil {
		escapePattern = regexp.MustCompile(regexp.QuoteMeta(escape.Name()) + `(\d+)`)
		if g.settings.SupportsUescape {
			escapeSQL = " UESCAPE " + g.sql(escape)
		}
	} else {
		escapePattern = f1EscapedUnicodeRe
	}

	if unicodeStart == "" || (escape != nil && !g.settings.SupportsUescape) {
		if g.virtual.UnicodeSubstituteFunc != nil {
			this = escapePattern.ReplaceAllStringFunc(this, func(m string) string {
				return g.virtual.UnicodeSubstituteFunc(escapePattern.FindStringSubmatch(m)[1])
			})
		} else {
			substitute := escapeSubstitute
			if g.settings.UnicodeSubstitute != nil && *g.settings.UnicodeSubstitute != "" {
				// Python templates use \1 for group references; Go uses ${1}.
				substitute = strings.ReplaceAll(*g.settings.UnicodeSubstitute, `\1`, "${1}")
			}
			this = escapePattern.ReplaceAllString(this, substitute)
		}
	}

	return leftQuote + this + rightQuote + escapeSQL
}

// rawstring_sql
func (g *Generator) rawstringSQL(e *exp.Expression) string {
	str := e.Name()
	if tokens.SettingsFor(g.DialectName).StringEscapes['\\'] {
		str = strings.ReplaceAll(str, "\\", "\\\\")
	}

	str = g.f1EscapeStr(str, false, "", "", false)
	return g.flags.QuoteStart + str + g.flags.QuoteEnd
}

// datatypeparam_sql
func (g *Generator) datatypeparamSQL(e *exp.Expression) string {
	this := g.sql(e, "this")
	specifier := g.sql(e, "expression")
	if specifier != "" && g.settings.DataTypeSpecifiersAllowed {
		specifier = " " + specifier
	} else {
		specifier = ""
	}
	return this + specifier
}

// f1TypeParamSetting mirrors one TYPE_PARAM_SETTINGS entry: default params
// and per-param upper bounds (nil = unbounded).
type f1TypeParamSetting struct {
	defaults []int
	bounds   []*int
}

// TYPE_PARAM_SETTINGS is empty for the base dialect; the per-dialect data is
// not part of the generated Settings tables yet.
var f1TypeParamSettings = map[exp.DType]f1TypeParamSetting{}

// datatype_param_bound_limiter
func (g *Generator) datatypeParamBoundLimiter(e *exp.Expression, typeValue exp.DType, defaults []int, bounds []*int) *exp.Expression {
	params := e.GetList("expressions")

	if len(params) == 0 {
		if len(defaults) > 0 {
			var list []any
			for _, d := range defaults {
				list = append(list, exp.New(exp.DataTypeParam, "this", f1LiteralNumber(d)))
			}
			e.Set("expressions", list)
		}
		return e
	}

	if len(bounds) == 0 {
		return e
	}

	for i, param := range params {
		var bound *int
		if i < len(bounds) {
			bound = bounds[i]
		}
		if bound == nil {
			continue
		}

		paramValue, _ := param.(*exp.Expression)
		if paramValue != nil && paramValue.Is(exp.DataTypeParam) {
			paramValue = paramValue.This()
		}
		if paramValue != nil && paramValue.IsExactly(exp.Literal) && paramValue.IsNumber() {
			if f, err := strconv.ParseFloat(paramValue.Name(), 64); err == nil && int(f) > *bound {
				g.unsupported(fmt.Sprintf("%s parameter %s exceeds %s's maximum of %d; capping",
					string(typeValue), paramValue.Name(), g.f1DialectClassName(), *bound))
				e.SetIndex("expressions",
					exp.New(exp.DataTypeParam, "this", f1LiteralNumber(*bound)), i)
			}
		}
	}

	return e
}

// datatype_sql
func (g *Generator) datatypeSQL(e *exp.Expression) string {
	nested := ""
	values := ""

	exprNested := truthyValue(e.Get("nested"))
	typeValueRaw := e.Get("this")
	dt, isDType := typeValueRaw.(exp.DType)

	if !exprNested && isDType {
		if settings, ok := f1TypeParamSettings[dt]; ok {
			e = g.datatypeParamBoundLimiter(e, dt, settings.defaults, settings.bounds)
		}
	}

	var interior string
	if exprNested && g.Pretty {
		interior = g.expressions(e, exprsOpts{Dynamic: true, NewLine: true, SkipFirst: true, SkipLast: true})
	} else {
		interior = g.expressions(e, exprsOpts{Flat: true})
	}

	if isDType && g.settings.UnsupportedTypes[dt] {
		g.unsupported(fmt.Sprintf("Data type %s is not supported when targeting %s",
			string(dt), g.f1DialectClassName()))
	}

	var typeSQL string
	if isDType && dt == exp.DTypeUSERDEFINED && truthyValue(e.Get("kind")) {
		typeSQL = g.sql(e, "kind")
	} else if isDType && dt == exp.DTypeCHARACTER_SET {
		return "CHAR CHARACTER SET " + g.sql(e, "kind")
	} else if isDType {
		if mapped, ok := g.settings.TypeMapping[dt]; ok {
			typeSQL = mapped
		} else {
			typeSQL = string(dt)
		}
	} else {
		typeSQL = g.f1StrOrEmpty(typeValueRaw)
	}

	if interior != "" {
		if exprNested {
			nested = g.settings.StructDelimiter[0] + interior + g.settings.StructDelimiter[1]
			if e.Get("values") != nil {
				left, right := "(", ")"
				if isDType && dt == exp.DTypeARRAY {
					left, right = "[", "]"
				}
				values = left + g.expressions(e, exprsOpts{Key: "values", Flat: true}) + right
			}
		} else if isDType && dt == exp.DTypeINTERVAL {
			nested = " " + interior
		} else {
			nested = "(" + interior + ")"
		}
	}

	typeSQL = typeSQL + nested + values
	if g.settings.TzToWithTimeZone && isDType &&
		(dt == exp.DTypeTIMETZ || dt == exp.DTypeTIMESTAMPTZ) {
		typeSQL = typeSQL + " WITH TIME ZONE"
	}

	collate := g.sql(e, "collate")
	if collate != "" {
		typeSQL = typeSQL + " COLLATE " + collate
	}

	return typeSQL
}

// directory_sql
func (g *Generator) directorySQL(e *exp.Expression) string {
	local := ""
	if truthyValue(e.Get("local")) {
		local = "LOCAL "
	}
	rowFormat := g.sql(e, "row_format")
	if rowFormat != "" {
		rowFormat = " " + rowFormat
	}
	return fmt.Sprintf("%sDIRECTORY %s%s", local, g.sql(e, "this"), rowFormat)
}

// delete_sql
func (g *Generator) deleteSQL(e *exp.Expression) string {
	hint := g.sql(e, "hint")
	this := g.sql(e, "this")
	if this != "" {
		this = " FROM " + this
	}
	using := g.expressions(e, exprsOpts{Key: "using"})
	if using != "" {
		using = " USING " + using
	}
	cluster := g.sql(e, "cluster")
	if cluster != "" {
		cluster = " " + cluster
	}
	where := g.sql(e, "where")
	returning := g.sql(e, "returning")
	order := g.sql(e, "order")
	limit := g.sql(e, "limit")
	tables := g.expressions(e, exprsOpts{Key: "tables"})
	if tables != "" {
		tables = " " + tables
	}
	var expressionSQL string
	if g.settings.ReturningEnd {
		expressionSQL = this + using + cluster + where + returning + order + limit
	} else {
		expressionSQL = returning + this + using + cluster + where + order + limit
	}
	return g.prependCTEs(e, "DELETE"+hint+tables+expressionSQL)
}

// drop_sql
func (g *Generator) dropSQL(e *exp.Expression) string {
	this := g.sql(e, "this")
	expressions := g.expressions(e, exprsOpts{Flat: true})
	if expressions != "" {
		expressions = " (" + expressions + ")"
	}
	kind := g.f1StrOrEmpty(e.Get("kind"))
	if mapped := g.flags.InverseCreatableKindMapping[kind]; mapped != "" {
		kind = mapped
	}
	iceberg := ""
	if truthyValue(e.Get("iceberg")) && g.settings.SupportsDropAlterIcebergProperty {
		iceberg = " ICEBERG"
	}
	existsSQL := " "
	if truthyValue(e.Get("exists")) {
		existsSQL = " IF EXISTS "
	}
	concurrentlySQL := ""
	if truthyValue(e.Get("concurrently")) {
		concurrentlySQL = " CONCURRENTLY"
	}
	onCluster := g.sql(e, "cluster")
	if onCluster != "" {
		onCluster = " " + onCluster
	}
	temporary := ""
	if truthyValue(e.Get("temporary")) {
		temporary = " TEMPORARY"
	}
	materialized := ""
	if truthyValue(e.Get("materialized")) {
		materialized = " MATERIALIZED"
	}
	cascade := ""
	if truthyValue(e.Get("cascade")) {
		cascade = " CASCADE"
	}
	restrict := ""
	if truthyValue(e.Get("restrict")) {
		restrict = " RESTRICT"
	}
	constraints := ""
	if truthyValue(e.Get("constraints")) {
		constraints = " CONSTRAINTS"
	}
	purge := ""
	if truthyValue(e.Get("purge")) {
		purge = " PURGE"
	}
	sync := ""
	if truthyValue(e.Get("sync")) {
		sync = " SYNC"
	}
	return fmt.Sprintf("DROP%s%s%s %s%s%s%s%s%s%s%s%s%s%s",
		temporary, materialized, iceberg, kind, concurrentlySQL, existsSQL, this,
		onCluster, expressions, cascade, restrict, constraints, purge, sync)
}

// set_operation
func (g *Generator) setOperation(e *exp.Expression) string {
	opName := strings.ToUpper(e.Kind().Key())

	var distinct *bool
	if v, ok := e.Get("distinct").(bool); ok {
		b := v
		distinct = &b
	}
	if distinct != nil && !*distinct && e.IsExactly(exp.Except, exp.Intersect) &&
		!g.settings.ExceptIntersectSupportAllClause {
		g.unsupported(fmt.Sprintf("%s ALL is not supported", opName))
	}

	defaultDistinct := g.f1SetOpDistinctByDefault(e.Kind())

	if distinct == nil {
		distinct = defaultDistinct
		if distinct == nil {
			g.unsupported(fmt.Sprintf("%s requires DISTINCT or ALL to be specified", opName))
		}
	}

	distinctOrAll := ""
	if !f1TriBoolEqual(distinct, defaultDistinct) {
		if distinct != nil && *distinct {
			distinctOrAll = " DISTINCT"
		} else {
			distinctOrAll = " ALL"
		}
	}

	var sideKindParts []string
	for _, part := range []string{strings.ToUpper(e.Text("side")), strings.ToUpper(e.Text("kind"))} {
		if part != "" {
			sideKindParts = append(sideKindParts, part)
		}
	}
	sideKind := strings.Join(sideKindParts, " ")
	if sideKind != "" {
		sideKind = sideKind + " "
	}

	byName := ""
	if truthyValue(e.Get("by_name")) {
		byName = " BY NAME"
	}
	on := g.expressions(e, exprsOpts{Key: "on", Flat: true})
	if on != "" {
		on = fmt.Sprintf(" ON (%s)", on)
	}

	return sideKind + opName + distinctOrAll + byName + on
}

// set_operations
func (g *Generator) setOperations(e *exp.Expression) string {
	if !g.settings.SetOpModifiers {
		limit := e.GetExpr("limit")
		order := e.GetExpr("order")

		if limit != nil || order != nil {
			subquery := exp.New(exp.Subquery,
				"this", e,
				"alias", exp.New(exp.TableAlias, "this", exp.ToIdentifier("_l_0", nil)),
			)
			sel := exp.New(exp.Select)
			sel.Set("from_", exp.New(exp.From, "this", subquery))
			sel.Set("expressions", exp.NewList(exp.New(exp.Star)))
			sel = g.moveCTEsToTopLevel(sel)

			if limit != nil {
				sel.Set("limit", limit.Pop())
			}
			if order != nil {
				sel.Set("order", order.Pop())
			}
			return g.sql(sel)
		}
	}

	var sqls []string
	stack := []any{e}

	for len(stack) > 0 {
		node := stack[len(stack)-1]
		stack = stack[:len(stack)-1]

		if n, ok := node.(*exp.Expression); ok && n.Is(exp.SetOperation) {
			stack = append(stack, n.Get("expression"))
			stack = append(stack, g.maybeComment(g.setOperation(n), nil, n.Comments(), true))
			stack = append(stack, n.Get("this"))
		} else {
			sqls = append(sqls, g.sql(node))
		}
	}

	this := strings.Join(sqls, g.sep(" "))
	this = g.f1QueryModifiers(e, this)
	return g.prependCTEs(e, this)
}

// fetch_sql
func (g *Generator) fetchSQL(e *exp.Expression) string {
	direction := ""
	if v := e.Get("direction"); truthyValue(v) {
		direction = " " + g.f1Str(v)
	}
	count := g.sql(e, "count")
	if count != "" {
		count = " " + count
	}
	limitOptions := g.sql(e, "limit_options")
	if limitOptions == "" {
		limitOptions = " ROWS ONLY"
	}
	return g.seg("FETCH", " ") + direction + count + limitOptions
}

// limitoptions_sql
func (g *Generator) limitoptionsSQL(e *exp.Expression) string {
	percent := ""
	if truthyValue(e.Get("percent")) {
		percent = " PERCENT"
	}
	rows := ""
	if truthyValue(e.Get("rows")) {
		rows = " ROWS"
	}
	withTies := ""
	if truthyValue(e.Get("with_ties")) {
		withTies = " WITH TIES"
	}
	if withTies == "" && rows != "" {
		withTies = " ONLY"
	}
	return percent + rows + withTies
}

// filter_sql
func (g *Generator) filterSQL(e *exp.Expression) string {
	if g.settings.AggregateFilterSupported {
		this := g.sql(e, "this")
		where := strings.TrimSpace(g.sql(e, "expression"))
		return fmt.Sprintf("%s FILTER(%s)", this, where)
	}

	agg := e.This()
	aggArg := agg.This()
	cond := e.Expr().This()
	aggArg.Replace(exp.New(exp.If, "this", cond.Copy(), "true", aggArg.Copy()))
	return g.sql(agg)
}

// hint_sql
func (g *Generator) hintSQL(e *exp.Expression) string {
	if !g.settings.QueryHints {
		g.unsupported("Hints are not supported")
		return ""
	}

	return fmt.Sprintf(" /*+ %s */",
		strings.TrimSpace(g.expressions(e, exprsOpts{Sep: g.settings.QueryHintSep})))
}

// indexparameters_sql
func (g *Generator) indexparametersSQL(e *exp.Expression) string {
	using := g.sql(e, "using")
	if using != "" {
		using = " USING " + using
	}
	columns := g.expressions(e, exprsOpts{Key: "columns", Flat: true})
	if columns != "" {
		columns = "(" + columns + ")"
	}
	partitionBy := g.expressions(e, exprsOpts{Key: "partition_by", Flat: true})
	if partitionBy != "" {
		partitionBy = " PARTITION BY " + partitionBy
	}
	where := g.sql(e, "where")
	include := g.expressions(e, exprsOpts{Key: "include", Flat: true})
	if include != "" {
		include = fmt.Sprintf(" INCLUDE (%s)", include)
	}
	withStorage := g.expressions(e, exprsOpts{Key: "with_storage", Flat: true})
	if withStorage != "" {
		withStorage = fmt.Sprintf(" WITH (%s)", withStorage)
	}
	tablespace := g.sql(e, "tablespace")
	if tablespace != "" {
		tablespace = " USING INDEX TABLESPACE " + tablespace
	}
	on := g.sql(e, "on")
	if on != "" {
		on = " ON " + on
	}

	return using + columns + include + withStorage + tablespace + partitionBy + where + on
}

// index_sql
func (g *Generator) indexSQL(e *exp.Expression) string {
	unique := ""
	if truthyValue(e.Get("unique")) {
		unique = "UNIQUE "
	}
	primary := ""
	if truthyValue(e.Get("primary")) {
		primary = "PRIMARY "
	}
	amp := ""
	if truthyValue(e.Get("amp")) {
		amp = "AMP "
	}
	name := g.sql(e, "this")
	if name != "" {
		name = name + " "
	}
	table := g.sql(e, "table")
	if table != "" {
		table = g.settings.IndexOn + " " + table
	}

	index := ""
	if table == "" {
		index = "INDEX "
	}

	params := g.sql(e, "params")
	return unique + primary + amp + index + name + table + params
}

// identifier_sql
func (g *Generator) identifierSQL(e *exp.Expression) string {
	text := e.Name()
	lower := strings.ToLower(text)
	quoted := truthyValue(e.Get("quoted"))
	if g.Normalize && !quoted {
		text = lower
	}
	text = strings.ReplaceAll(text, g.identifierEnd, g.escapedIdentifierEnd)
	if quoted || g.f1CanQuote(e, g.Identify) || g.settings.ReservedKeywords[lower] ||
		(!g.flags.IdentifiersCanStartWithDigit && f1FirstCharIsDigit(text)) {
		text = g.identifierStart + g.replaceLineBreaks(text) + g.identifierEnd
	}
	return text
}

// hex_sql
func (g *Generator) hexSQL(e *exp.Expression) string {
	text := g.funcSQL(g.settings.HexFunc, g.sql(e, "this"))
	if g.flags.HexLowercase {
		text = g.funcSQL("LOWER", text)
	}
	return text
}

// lowerhex_sql
func (g *Generator) lowerhexSQL(e *exp.Expression) string {
	text := g.funcSQL(g.settings.HexFunc, g.sql(e, "this"))
	if !g.flags.HexLowercase {
		text = g.funcSQL("LOWER", text)
	}
	return text
}

// inputoutputformat_sql
func (g *Generator) inputoutputformatSQL(e *exp.Expression) string {
	inputFormat := g.sql(e, "input_format")
	if inputFormat != "" {
		inputFormat = "INPUTFORMAT " + inputFormat
	}
	outputFormat := g.sql(e, "output_format")
	if outputFormat != "" {
		outputFormat = "OUTPUTFORMAT " + outputFormat
	}
	return strings.Join([]string{inputFormat, outputFormat}, g.sep(" "))
}

// national_sql
func (g *Generator) nationalSQL(e *exp.Expression) string {
	return g.nationalSQLPrefix(e, "N")
}

func (g *Generator) nationalSQLPrefix(e *exp.Expression, prefix string) string {
	str := g.sql(f1LiteralString(e.Name()))
	return prefix + str
}

// partition_sql
func (g *Generator) partitionSQL(e *exp.Expression) string {
	partitionKeyword := "PARTITION"
	if truthyValue(e.Get("subpartition")) {
		partitionKeyword = "SUBPARTITION"
	}
	return fmt.Sprintf("%s(%s)", partitionKeyword, g.expressions(e, exprsOpts{Flat: true}))
}

// properties_sql
func (g *Generator) propertiesSQL(e *exp.Expression) string {
	var rootProperties, withProperties []*exp.Expression

	for _, p := range e.Expressions() {
		pLoc := g.settings.PropertiesLocation[p.Kind()]
		if pLoc == "POST_WITH" {
			withProperties = append(withProperties, p)
		} else if pLoc == "POST_SCHEMA" {
			rootProperties = append(rootProperties, p)
		}
	}

	rootPropsAst := exp.New(exp.Properties, "expressions", exp.ToList(rootProperties))
	f1SetParent(rootPropsAst, e.Parent())

	withPropsAst := exp.New(exp.Properties, "expressions", exp.ToList(withProperties))
	f1SetParent(withPropsAst, e.Parent())

	rootProps := g.rootProperties(rootPropsAst)
	withProps := g.withProperties(withPropsAst)

	if rootProps != "" && withProps != "" && !g.Pretty {
		withProps = " " + withProps
	}

	return rootProps + withProps
}

// root_properties
func (g *Generator) rootProperties(properties *exp.Expression) string {
	if len(properties.Expressions()) > 0 {
		return g.expressions(properties, exprsOpts{NoIndent: true, Sep: " "})
	}
	return ""
}

// properties
func (g *Generator) propertiesOpts(properties *exp.Expression, prefix, sep, suffix string, wrapped bool) string {
	if len(properties.Expressions()) > 0 {
		expressions := g.expressions(properties, exprsOpts{Sep: sep, SepEmpty: sep == "", NoIndent: true})
		if expressions != "" {
			if wrapped {
				expressions = g.wrap(expressions)
			}
			space := ""
			if strings.TrimSpace(prefix) != "" {
				space = " "
			}
			return prefix + space + expressions + suffix
		}
	}
	return ""
}

// with_properties
func (g *Generator) withPropertiesBase(properties *exp.Expression) string {
	return g.propertiesOpts(properties, g.seg(g.settings.WithPropertiesPrefix, ""), ", ", "", true)
}

// locate_properties
func (g *Generator) locatePropertiesBase(properties *exp.Expression) map[string][]*exp.Expression {
	propertiesLocs := map[string][]*exp.Expression{}
	for _, p := range properties.Expressions() {
		pLoc, ok := g.settings.PropertiesLocation[p.Kind()]
		if !ok {
			pLoc = "UNSUPPORTED"
		}
		if pLoc != "UNSUPPORTED" {
			propertiesLocs[pLoc] = append(propertiesLocs[pLoc], p)
		} else {
			g.unsupported(fmt.Sprintf("Unsupported property %s", p.Kind().Key()))
		}
	}
	return propertiesLocs
}

// property_name
func (g *Generator) propertyName(e *exp.Expression, stringKey bool) string {
	if e.This().Is(exp.Dot) {
		return g.sql(e, "this")
	}
	if stringKey {
		return "'" + e.Name() + "'"
	}
	return e.Name()
}

// property_sql
func (g *Generator) propertySQL(e *exp.Expression) string {
	if e.IsExactly(exp.Property) {
		return fmt.Sprintf("%s=%s", g.propertyName(e, false), g.sql(e, "value"))
	}

	propertyName, ok := f1PropertyToName[e.Kind()]
	if !ok || propertyName == "" {
		g.unsupported(fmt.Sprintf("Unsupported property %s", e.Kind().Key()))
		propertyName = "None"
	}

	return fmt.Sprintf("%s=%s", propertyName, g.sql(e, "this"))
}

// uuidproperty_sql
func (g *Generator) uuidpropertySQL(e *exp.Expression) string {
	return "UUID " + g.sql(e, "this")
}

// likeproperty_sql
func (g *Generator) likepropertySQL(e *exp.Expression) string {
	if g.settings.SupportsCreateTableLike {
		var optionParts []string
		for _, x := range e.Expressions() {
			optionParts = append(optionParts, fmt.Sprintf("%s %s", x.Name(), g.sql(x, "value")))
		}
		options := strings.Join(optionParts, " ")
		if options != "" {
			options = " " + options
		}

		like := fmt.Sprintf("LIKE %s%s", g.sql(e, "this"), options)
		if g.settings.LikePropertyInsideSchema && !e.Parent().Is(exp.Schema) {
			like = "(" + like + ")"
		}

		return like
	}

	if len(e.Expressions()) > 0 {
		g.unsupported("Transpilation of LIKE property options is unsupported")
	}

	// exp.select("*").from_(expression.this).limit(0)
	sel := exp.New(exp.Select)
	sel.Set("expressions", exp.NewList(exp.New(exp.Star)))
	sel.Set("from_", exp.New(exp.From, "this", e.This()))
	sel.Set("limit", exp.New(exp.Limit, "expression", f1LiteralNumber(0)))
	return "AS " + g.sql(sel)
}

// fallbackproperty_sql
func (g *Generator) fallbackpropertySQL(e *exp.Expression) string {
	no := ""
	if truthyValue(e.Get("no")) {
		no = "NO "
	}
	protection := ""
	if truthyValue(e.Get("protection")) {
		protection = " PROTECTION"
	}
	return no + "FALLBACK" + protection
}

// journalproperty_sql
func (g *Generator) journalpropertySQL(e *exp.Expression) string {
	no := ""
	if truthyValue(e.Get("no")) {
		no = "NO "
	}
	local := ""
	if v := e.Get("local"); truthyValue(v) {
		local = g.f1Str(v) + " "
	}
	dual := ""
	if truthyValue(e.Get("dual")) {
		dual = "DUAL "
	}
	before := ""
	if truthyValue(e.Get("before")) {
		before = "BEFORE "
	}
	after := ""
	if truthyValue(e.Get("after")) {
		after = "AFTER "
	}
	return no + local + dual + before + after + "JOURNAL"
}

// freespaceproperty_sql
func (g *Generator) freespacepropertySQL(e *exp.Expression) string {
	freespace := g.sql(e, "this")
	percent := ""
	if truthyValue(e.Get("percent")) {
		percent = " PERCENT"
	}
	return "FREESPACE=" + freespace + percent
}

// checksumproperty_sql
func (g *Generator) checksumpropertySQL(e *exp.Expression) string {
	var property string
	if truthyValue(e.Get("default")) {
		property = "DEFAULT"
	} else if truthyValue(e.Get("on")) {
		property = "ON"
	} else {
		property = "OFF"
	}
	return "CHECKSUM=" + property
}

// mergeblockratioproperty_sql
func (g *Generator) mergeblockratiopropertySQL(e *exp.Expression) string {
	if truthyValue(e.Get("no")) {
		return "NO MERGEBLOCKRATIO"
	}
	if truthyValue(e.Get("default")) {
		return "DEFAULT MERGEBLOCKRATIO"
	}

	percent := ""
	if truthyValue(e.Get("percent")) {
		percent = " PERCENT"
	}
	return fmt.Sprintf("MERGEBLOCKRATIO=%s%s", g.sql(e, "this"), percent)
}

// moduleproperty_sql
func (g *Generator) modulepropertySQL(e *exp.Expression) string {
	expressions := g.expressions(e, exprsOpts{Flat: true})
	if expressions != "" {
		expressions = "(" + expressions + ")"
	}
	return fmt.Sprintf("USING %s%s", g.sql(e, "this"), expressions)
}

// datablocksizeproperty_sql
func (g *Generator) datablocksizepropertySQL(e *exp.Expression) string {
	def := truthyValue(e.Get("default"))
	minimum := truthyValue(e.Get("minimum"))
	maximum := truthyValue(e.Get("maximum"))
	if def || minimum || maximum {
		var prop string
		if def {
			prop = "DEFAULT"
		} else if minimum {
			prop = "MINIMUM"
		} else {
			prop = "MAXIMUM"
		}
		return prop + " DATABLOCKSIZE"
	}
	units := ""
	if v := e.Get("units"); truthyValue(v) {
		units = " " + g.f1Str(v)
	}
	return fmt.Sprintf("DATABLOCKSIZE=%s%s", g.sql(e, "size"), units)
}

// blockcompressionproperty_sql
func (g *Generator) blockcompressionpropertySQL(e *exp.Expression) string {
	autotemp := e.Get("autotemp")
	always := truthyValue(e.Get("always"))
	def := truthyValue(e.Get("default"))
	manual := truthyValue(e.Get("manual"))
	never := truthyValue(e.Get("never"))

	var prop string
	if autotemp != nil {
		autotempExpr, _ := autotemp.(*exp.Expression)
		prop = fmt.Sprintf("AUTOTEMP(%s)", g.expressions(autotempExpr, exprsOpts{}))
	} else if always {
		prop = "ALWAYS"
	} else if def {
		prop = "DEFAULT"
	} else if manual {
		prop = "MANUAL"
	} else if never {
		prop = "NEVER"
	}
	return "BLOCKCOMPRESSION=" + prop
}

// isolatedloadingproperty_sql
func (g *Generator) isolatedloadingpropertySQL(e *exp.Expression) string {
	no := ""
	if truthyValue(e.Get("no")) {
		no = " NO"
	}
	concurrent := ""
	if truthyValue(e.Get("concurrent")) {
		concurrent = " CONCURRENT"
	}
	target := g.sql(e, "target")
	if target != "" {
		target = " " + target
	}
	return fmt.Sprintf("WITH%s%s ISOLATED LOADING%s", no, concurrent, target)
}

// partitionboundspec_sql
func (g *Generator) partitionboundspecSQL(e *exp.Expression) string {
	if _, isList := e.Get("this").([]any); isList {
		return fmt.Sprintf("IN (%s)", g.expressions(e, exprsOpts{Key: "this", Flat: true}))
	}
	if truthyValue(e.Get("this")) {
		modulus := g.sql(e, "this")
		remainder := g.sql(e, "expression")
		return fmt.Sprintf("WITH (MODULUS %s, REMAINDER %s)", modulus, remainder)
	}

	fromExpressions := g.expressions(e, exprsOpts{Key: "from_expressions", Flat: true})
	toExpressions := g.expressions(e, exprsOpts{Key: "to_expressions", Flat: true})
	return fmt.Sprintf("FROM (%s) TO (%s)", fromExpressions, toExpressions)
}

// partitionedofproperty_sql
func (g *Generator) partitionedofpropertySQL(e *exp.Expression) string {
	this := g.sql(e, "this")

	forValuesOrDefault := " DEFAULT"
	if e.Expr().Is(exp.PartitionBoundSpec) {
		forValuesOrDefault = " FOR VALUES " + g.sql(e.Expr())
	}

	return fmt.Sprintf("PARTITION OF %s%s", this, forValuesOrDefault)
}

// lockingproperty_sql
func (g *Generator) lockingpropertySQL(e *exp.Expression) string {
	kind := g.f1StrOrEmpty(e.Get("kind"))
	this := ""
	if e.This() != nil {
		this = " " + g.sql(e, "this")
	}
	forOrIn := ""
	if v := e.Get("for_or_in"); truthyValue(v) {
		forOrIn = " " + g.f1Str(v)
	}
	lockType := g.f1StrOrEmpty(e.Get("lock_type"))
	override := ""
	if truthyValue(e.Get("override")) {
		override = " OVERRIDE"
	}
	return fmt.Sprintf("LOCKING %s%s%s %s%s", kind, this, forOrIn, lockType, override)
}

// withdataproperty_sql
func (g *Generator) withdatapropertySQL(e *exp.Expression) string {
	no := ""
	if truthyValue(e.Get("no")) {
		no = "NO "
	}
	dataSQL := "WITH " + no + "DATA"
	statisticsSQL := ""
	if statistics, ok := e.Get("statistics").(bool); ok {
		noStats := ""
		if !statistics {
			noStats = "NO "
		}
		statisticsSQL = " AND " + noStats + "STATISTICS"
	}
	return dataSQL + statisticsSQL
}

// withsystemversioningproperty_sql
func (g *Generator) withsystemversioningpropertySQL(e *exp.Expression) string {
	this := g.sql(e, "this")
	if this != "" {
		this = "HISTORY_TABLE=" + this
	}
	dataConsistency := g.sql(e, "data_consistency")
	var dataConsistencyArg any
	if dataConsistency != "" {
		dataConsistencyArg = "DATA_CONSISTENCY_CHECK=" + dataConsistency
	}
	retentionPeriod := g.sql(e, "retention_period")
	var retentionPeriodArg any
	if retentionPeriod != "" {
		retentionPeriodArg = "HISTORY_RETENTION_PERIOD=" + retentionPeriod
	}

	var onSQL string
	if this != "" {
		onSQL = g.funcSQL("ON", this, dataConsistencyArg, retentionPeriodArg)
	} else if truthyValue(e.Get("on")) {
		onSQL = "ON"
	} else {
		onSQL = "OFF"
	}

	sql := "SYSTEM_VERSIONING=" + onSQL

	if truthyValue(e.Get("with_")) {
		return fmt.Sprintf("WITH(%s)", sql)
	}
	return sql
}

// insert_sql
func (g *Generator) insertSQL(e *exp.Expression) string {
	hint := g.sql(e, "hint")
	overwrite := truthyValue(e.Get("overwrite"))

	var this string
	if e.This().Is(exp.Directory) {
		if overwrite {
			this = " OVERWRITE"
		} else {
			this = " INTO"
		}
	} else {
		if overwrite {
			this = g.settings.InsertOverwrite
		} else {
			this = " INTO"
		}
	}

	stored := g.sql(e, "stored")
	if stored != "" {
		stored = " " + stored
	}
	alternative := ""
	if v := e.Get("alternative"); truthyValue(v) {
		alternative = " OR " + g.f1Str(v)
	}
	ignore := ""
	if truthyValue(e.Get("ignore")) {
		ignore = " IGNORE"
	}
	if truthyValue(e.Get("is_function")) {
		this = this + " FUNCTION"
	}
	this = this + " " + g.sql(e, "this")

	exists := ""
	if truthyValue(e.Get("exists")) {
		exists = " IF EXISTS"
	}
	where := g.sql(e, "where")
	if where != "" {
		where = g.sep(" ") + "REPLACE WHERE " + where
	}
	expressionSQL := g.sep(" ") + g.sql(e, "expression")
	onConflict := g.sql(e, "conflict")
	if onConflict != "" {
		onConflict = " " + onConflict
	}
	byName := ""
	if truthyValue(e.Get("by_name")) {
		byName = " BY NAME"
	}
	defaultValues := ""
	if truthyValue(e.Get("default")) {
		defaultValues = "DEFAULT VALUES"
	}
	returning := g.sql(e, "returning")

	if g.settings.ReturningEnd {
		expressionSQL = expressionSQL + onConflict + defaultValues + returning
	} else {
		expressionSQL = returning + expressionSQL + onConflict
	}

	partitionBy := g.sql(e, "partition")
	if partitionBy != "" {
		partitionBy = " " + partitionBy
	}
	settings := g.sql(e, "settings")
	if settings != "" {
		settings = " " + settings
	}

	source := g.sql(e, "source")
	if source != "" {
		source = "TABLE " + source
	}

	sql := fmt.Sprintf("INSERT%s%s%s%s%s%s%s%s%s%s%s%s",
		hint, alternative, ignore, this, stored, byName, exists, partitionBy,
		settings, where, expressionSQL, source)
	return g.prependCTEs(e, sql)
}

// introducer_sql
func (g *Generator) introducerSQL(e *exp.Expression) string {
	return fmt.Sprintf("%s %s", g.sql(e, "this"), g.sql(e, "expression"))
}

// kill_sql
func (g *Generator) killSQL(e *exp.Expression) string {
	kind := g.sql(e, "kind")
	if kind != "" {
		kind = " " + kind
	}
	this := g.sql(e, "this")
	if this != "" {
		this = " " + this
	}
	return "KILL" + kind + this
}

// pseudotype_sql
func (g *Generator) pseudotypeSQL(e *exp.Expression) string {
	return e.Name()
}

// objectidentifier_sql
func (g *Generator) objectidentifierSQL(e *exp.Expression) string {
	return e.Name()
}

// onconflict_sql
func (g *Generator) onconflictSQL(e *exp.Expression) string {
	conflict := "ON CONFLICT"
	if truthyValue(e.Get("duplicate")) {
		conflict = "ON DUPLICATE KEY"
	}

	constraint := g.sql(e, "constraint")
	if constraint != "" {
		constraint = " ON CONSTRAINT " + constraint
	}

	conflictKeys := g.expressions(e, exprsOpts{Key: "conflict_keys", Flat: true})
	if conflictKeys != "" {
		conflictKeys = "(" + conflictKeys + ")"
	}

	indexPredicate := g.sql(e, "index_predicate")
	conflictKeys = conflictKeys + indexPredicate + " "

	action := g.sql(e, "action")

	expressions := g.expressions(e, exprsOpts{Flat: true})
	if expressions != "" {
		setKeyword := ""
		if g.settings.DuplicateKeyUpdateWithSet {
			setKeyword = "SET "
		}
		expressions = " " + setKeyword + expressions
	}

	where := g.sql(e, "where")
	return conflict + constraint + conflictKeys + action + expressions + where
}

// returning_sql
func (g *Generator) returningSQL(e *exp.Expression) string {
	return fmt.Sprintf("%s %s", g.seg("RETURNING", " "), g.expressions(e, exprsOpts{Flat: true}))
}

// rowformatdelimitedproperty_sql
func (g *Generator) rowformatdelimitedpropertySQL(e *exp.Expression) string {
	fields := g.sql(e, "fields")
	if fields != "" {
		fields = " FIELDS TERMINATED BY " + fields
	}
	escaped := g.sql(e, "escaped")
	if escaped != "" {
		escaped = " ESCAPED BY " + escaped
	}
	items := g.sql(e, "collection_items")
	if items != "" {
		items = " COLLECTION ITEMS TERMINATED BY " + items
	}
	keys := g.sql(e, "map_keys")
	if keys != "" {
		keys = " MAP KEYS TERMINATED BY " + keys
	}
	lines := g.sql(e, "lines")
	if lines != "" {
		lines = " LINES TERMINATED BY " + lines
	}
	null := g.sql(e, "null")
	if null != "" {
		null = " NULL DEFINED AS " + null
	}
	return "ROW FORMAT DELIMITED" + fields + escaped + items + keys + lines + null
}

// withtablehint_sql
func (g *Generator) withtablehintSQL(e *exp.Expression) string {
	return fmt.Sprintf("WITH (%s)", g.expressions(e, exprsOpts{Flat: true}))
}

// indextablehint_sql
func (g *Generator) indextablehintSQL(e *exp.Expression) string {
	this := g.sql(e, "this") + " INDEX"
	target := g.sql(e, "target")
	if target != "" {
		target = " FOR " + target
	}
	return fmt.Sprintf("%s%s (%s)", this, target, g.expressions(e, exprsOpts{Flat: true}))
}

// historicaldata_sql
func (g *Generator) historicaldataSQL(e *exp.Expression) string {
	this := g.sql(e, "this")
	kind := g.sql(e, "kind")
	expr := g.sql(e, "expression")
	return fmt.Sprintf("%s (%s => %s)", this, kind, expr)
}

// table_parts
func (g *Generator) tablePartsBase(e *exp.Expression) string {
	var parts []string
	for _, key := range []string{"catalog", "db", "this"} {
		part := e.Get(key)
		if part != nil {
			parts = append(parts, g.sql(part))
		}
	}
	return strings.Join(parts, ".")
}

// table_sql
func (g *Generator) tableSQL(e *exp.Expression) string {
	return g.tableSQLSep(e, " AS ")
}

func (g *Generator) tableSQLSep(e *exp.Expression, sep string) string {
	table := g.tableParts(e)
	only := ""
	if truthyValue(e.Get("only")) {
		only = "ONLY "
	}
	partition := g.sql(e, "partition")
	if partition != "" {
		partition = " " + partition
	}
	version := g.sql(e, "version")
	if version != "" {
		version = " " + version
	}
	alias := g.sql(e, "alias")
	if alias != "" {
		alias = sep + alias
	}

	sample := g.sql(e, "sample")
	postAlias := ""
	preAlias := ""

	if g.flags.AliasPostTablesample {
		preAlias = sample
	} else {
		postAlias = sample
	}

	if g.flags.AliasPostVersion {
		preAlias = preAlias + version
	} else {
		postAlias = postAlias + version
	}

	hints := g.expressions(e, exprsOpts{Key: "hints", Sep: " "})
	if hints != "" && g.settings.TableHints {
		hints = " " + hints
	} else {
		hints = ""
	}
	pivots := g.expressions(e, exprsOpts{Key: "pivots", SepEmpty: true, Flat: true})
	joins := g.indentSQL(
		g.expressions(e, exprsOpts{Key: "joins", SepEmpty: true, Flat: true}), 0, nil, true, false)
	laterals := g.expressions(e, exprsOpts{Key: "laterals", SepEmpty: true})

	fileFormat := g.sql(e, "format")
	if fileFormat != "" {
		pattern := g.sql(e, "pattern")
		if pattern != "" {
			pattern = ", PATTERN => " + pattern
		}
		fileFormat = fmt.Sprintf(" (FILE_FORMAT => %s%s)", fileFormat, pattern)
	}

	ordinality := ""
	if truthyValue(e.Get("ordinality")) {
		ordinality = " WITH ORDINALITY" + alias
		alias = ""
	}

	when := g.sql(e, "when")
	if when != "" {
		table = table + " " + when
	}

	changes := g.sql(e, "changes")
	if changes != "" {
		changes = " " + changes
	}

	rowsFrom := g.expressions(e, exprsOpts{Key: "rows_from"})
	if rowsFrom != "" {
		table = "ROWS FROM " + g.wrap(rowsFrom)
	}

	indexed := ""
	if v := e.Get("indexed"); v != nil {
		if truthyValue(v) {
			indexed = " INDEXED BY " + g.sql(v)
		} else {
			indexed = " NOT INDEXED"
		}
	}

	return only + table + changes + partition + fileFormat + preAlias + alias + indexed +
		hints + pivots + postAlias + joins + laterals + ordinality
}

// tablefromrows_sql
func (g *Generator) tablefromrowsSQL(e *exp.Expression) string {
	table := g.funcSQL("TABLE", e.This())
	alias := g.sql(e, "alias")
	if alias != "" {
		alias = " AS " + alias
	}
	sample := g.sql(e, "sample")
	pivots := g.expressions(e, exprsOpts{Key: "pivots", SepEmpty: true, Flat: true})
	joins := g.indentSQL(
		g.expressions(e, exprsOpts{Key: "joins", SepEmpty: true, Flat: true}), 0, nil, true, false)
	return table + alias + pivots + sample + joins
}

// tablesample_sql
func (g *Generator) tablesampleSQL(e *exp.Expression) string {
	return g.tablesampleSQLKeyword(e, "")
}

func (g *Generator) tablesampleSQLKeyword(e *exp.Expression, tablesampleKeyword string) string {
	method := g.sql(e, "method")
	if method != "" && g.settings.TablesampleWithMethod {
		method = method + " "
	} else {
		method = ""
	}
	numerator := g.sql(e, "bucket_numerator")
	denominator := g.sql(e, "bucket_denominator")
	field := g.sql(e, "bucket_field")
	if field != "" {
		field = " ON " + field
	}
	bucket := ""
	if numerator != "" {
		bucket = fmt.Sprintf("BUCKET %s OUT OF %s%s", numerator, denominator, field)
	}
	seed := g.sql(e, "seed")
	if seed != "" {
		seed = fmt.Sprintf(" %s (%s)", g.settings.TablesampleSeedKeyword, seed)
	}

	size := g.sql(e, "size")
	if size != "" && g.settings.TablesampleSizeIsRows {
		size = size + " ROWS"
	}

	percent := g.sql(e, "percent")
	if percent != "" && !g.flags.TablesampleSizeIsPercent {
		percent = percent + " PERCENT"
	}

	expr := bucket + percent + size
	if g.settings.TablesampleRequiresParens {
		expr = "(" + expr + ")"
	}

	keyword := tablesampleKeyword
	if keyword == "" {
		keyword = g.settings.TablesampleKeywords
	}
	return fmt.Sprintf(" %s %s%s%s", keyword, method, expr, seed)
}

// _pivot_in_value_aliases
func (g *Generator) pivotInValueAliases(e *exp.Expression) []*exp.Expression {
	// Returns the rewritten field.expressions list with PivotAlias wrappers injected where
	// the stored column name differs from the target dialect's natural output.
	columns := exp.ExprList(e.GetList("columns"))
	fields := exp.ExprList(e.GetList("fields"))
	if len(columns) == 0 || len(fields) != 1 {
		return nil
	}

	// Target-dialect parser attributes, supplied per dialect via GenVirtual
	// (zero values are the base parser defaults).
	tgtIdentifyPivotStrings := g.virtual.IdentifyPivotStrings
	tgtPrefixedPivotColumns := g.virtual.PrefixedPivotColumns
	tgtPivotColumnNaming := g.virtual.PivotColumnNaming
	if tgtPivotColumnNaming == "" {
		tgtPivotColumnNaming = "agg_name_if_aliased"
	}

	srcIdentifyPivotStrings := tgtIdentifyPivotStrings
	if v, ok := e.Get("identify_pivot_strings").(bool); ok {
		srcIdentifyPivotStrings = v
	}
	srcPrefixedPivotColumns := tgtPrefixedPivotColumns
	if v, ok := e.Get("prefixed_pivot_columns").(bool); ok {
		srcPrefixedPivotColumns = v
	}
	srcPivotColumnNaming := tgtPivotColumnNaming
	if v, ok := e.Get("pivot_column_naming").(string); ok {
		srcPivotColumnNaming = v
	}

	if srcIdentifyPivotStrings == tgtIdentifyPivotStrings &&
		srcPrefixedPivotColumns == tgtPrefixedPivotColumns &&
		srcPivotColumnNaming == tgtPivotColumnNaming {
		return nil
	}

	inExprs := fields[0].Expressions()
	if len(inExprs) == 0 {
		return nil
	}
	step := len(columns) / len(inExprs)

	// Derive the per-value suffix from the first stored column vs the first IN-list value.
	// This correctly handles dialects (e.g. Spark single-agg) that ignore agg aliases.
	var firstBase string
	if srcIdentifyPivotStrings {
		firstBase = f1DefaultSQL(inExprs[0])
	} else {
		firstBase = inExprs[0].AliasOrName()
	}
	firstStored := columns[0].Name()

	// exit if only suffix matches, not prefix. (e.g. BigQuery, which cannot be fixed)
	if !strings.HasPrefix(firstStored, firstBase) {
		return nil
	}

	suffix := firstStored[len(firstBase):]

	// Whether the target dialect would append an agg-name suffix for this pivot.
	// Spark single-agg uniquely drops the agg alias entirely.
	targetHasSuffix := false
	if len(e.Expressions()) > 1 || tgtPivotColumnNaming != "agg_name_if_multiple" {
		for _, a := range e.Expressions() {
			if a.Alias() != "" {
				targetHasSuffix = true
				break
			}
		}
	}
	sourceHasSuffix := suffix != ""

	var newExprs []*exp.Expression
	modified := false
	quoted := true
	for valIdx, x := range inExprs {
		if x.Is(exp.PivotAlias) {
			newExprs = append(newExprs, x)
			continue
		}

		i := valIdx * step
		if i >= len(columns) {
			newExprs = append(newExprs, x)
			continue
		}
		storedFull := columns[i].Name()
		storedValue := storedFull
		if suffix != "" && len(storedFull) >= len(suffix) {
			storedValue = storedFull[:len(storedFull)-len(suffix)]
		}
		var targetValue string
		if tgtIdentifyPivotStrings {
			targetValue = f1DefaultSQL(x)
		} else {
			targetValue = x.AliasOrName()
		}

		// Source had a suffix, but target won't apply one
		if sourceHasSuffix && !targetHasSuffix {
			newExprs = append(newExprs,
				exp.New(exp.PivotAlias, "this", x, "alias", exp.ToIdentifier(storedFull, &quoted)))
			modified = true
		} else if storedValue != targetValue {
			// Value-part mismatch (e.g. Snowflake's literal-style values vs others).
			newExprs = append(newExprs,
				exp.New(exp.PivotAlias, "this", x, "alias", exp.ToIdentifier(storedValue, &quoted)))
			modified = true
		} else {
			newExprs = append(newExprs, x)
		}
	}

	if modified {
		return newExprs
	}
	return nil
}

// pivot_sql
func (g *Generator) pivotSQL(e *exp.Expression) string {
	expressions := g.expressions(e, exprsOpts{Flat: true})
	direction := "PIVOT"
	if truthyValue(e.Get("unpivot")) {
		direction = "UNPIVOT"
	}

	group := g.sql(e, "group")

	if truthyValue(e.Get("this")) {
		this := g.sql(e, "this")
		var sql string
		if expressions == "" {
			sql = "UNPIVOT " + this
		} else {
			on := fmt.Sprintf("%s %s", g.seg("ON", " "), expressions)
			into := g.sql(e, "into")
			if into != "" {
				into = fmt.Sprintf("%s %s", g.seg("INTO", " "), into)
			}
			using := g.expressions(e, exprsOpts{Key: "using", Flat: true})
			if using != "" {
				using = fmt.Sprintf("%s %s", g.seg("USING", " "), using)
			}
			sql = fmt.Sprintf("%s %s%s%s%s%s", direction, this, on, into, using, group)
		}
		return g.prependCTEs(e, sql)
	}

	if !truthyValue(e.Get("unpivot")) {
		// Wrap IN-list values with explicit aliases where the target dialect would differ
		newFieldExprs := g.pivotInValueAliases(e)
		if newFieldExprs != nil {
			fields := exp.ExprList(e.GetList("fields"))
			fields[0].Set("expressions", exp.ToList(newFieldExprs))
		}
	}

	alias := g.sql(e, "alias")
	if alias != "" {
		alias = " AS " + alias
	}

	fields := g.expressions(e, exprsOpts{
		Key: "fields", Sep: " ", Dynamic: true, NewLine: true, SkipFirst: true, SkipLast: true,
	})

	nulls := ""
	if includeNulls, ok := e.Get("include_nulls").(bool); ok {
		if includeNulls {
			nulls = " INCLUDE NULLS "
		} else {
			nulls = " EXCLUDE NULLS "
		}
	}

	defaultOnNull := g.sql(e, "default_on_null")
	if defaultOnNull != "" {
		defaultOnNull = fmt.Sprintf(" DEFAULT ON NULL (%s)", defaultOnNull)
	}
	sql := fmt.Sprintf("%s%s(%s FOR %s%s%s)%s",
		g.seg(direction, " "), nulls, expressions, fields, defaultOnNull, group, alias)
	return g.prependCTEs(e, sql)
}

// version_sql
func (g *Generator) versionSQL(e *exp.Expression) string {
	this := "FOR " + e.Name()
	kind := e.Text("kind")
	expr := g.sql(e, "expression")
	return fmt.Sprintf("%s %s %s", this, kind, expr)
}

// tuple_sql
func (g *Generator) tupleSQL(e *exp.Expression) string {
	return fmt.Sprintf("(%s)", g.expressions(e, exprsOpts{
		Dynamic: true, NewLine: true, SkipFirst: true, SkipLast: true,
	}))
}

// _update_from_joins_sql returns (join_sql, from_sql) for UPDATE statements.
//   - join_sql: placed after UPDATE table, before SET
//   - from_sql: placed after SET clause (standard position)
//
// Dialects like MySQL need to convert FROM to JOIN syntax.
func (g *Generator) updateFromJoinsSQL(e *exp.Expression) (string, string) {
	fromExpr := e.GetExpr("from_")
	if g.settings.UpdateStatementSupportsFrom || fromExpr == nil {
		return "", g.sql(e, "from_")
	}

	// Qualify unqualified columns in SET clause with the target table
	// MySQL requires qualified column names in multi-table UPDATE to avoid ambiguity
	targetTable := e.This()
	if targetTable.Is(exp.Table) {
		targetName := exp.ToIdentifier(targetTable.AliasOrName(), nil)
		for _, eq := range e.Expressions() {
			col := eq.This()
			if col.Is(exp.Column) && col.Text("table") == "" {
				col.Set("table", targetName)
			}
		}
	}

	table := fromExpr.This()
	nestedJoins := exp.ExprList(table.GetList("joins"))
	if len(nestedJoins) > 0 {
		table.Set("joins", nil)
	}

	joinSQL := g.sql(exp.New(exp.Join, "this", table, "on", exp.NewTrue()))
	for _, nested := range nestedJoins {
		if !truthyValue(nested.Get("on")) && !truthyValue(nested.Get("using")) {
			nested.Set("on", exp.NewTrue())
		}
		joinSQL += g.sql(nested)
	}

	return joinSQL, ""
}

// ---------------------------------------------------------------------------
// f1-prefixed helpers: ports of helpers that live OUTSIDE the 1108-2599 line
// range (owned by other families as plain methods), defined locally to avoid
// merge collisions, plus small data tables that aren't generated yet.
// ---------------------------------------------------------------------------

// f1EscapedUnicodeRe mirrors ESCAPED_UNICODE_RE (generator.py line 26).
var f1EscapedUnicodeRe = regexp.MustCompile(`\\(\d+)`)

// binary (generator.py ~4516)
func (g *Generator) f1Binary(e *exp.Expression, op string) string {
	var sqls []string
	stack := []any{e}
	binaryKind := e.Kind()

	for len(stack) > 0 {
		node := stack[len(stack)-1]
		stack = stack[:len(stack)-1]

		if n, ok := node.(*exp.Expression); ok && n != nil && n.IsExactly(binaryKind) {
			if opFunc := n.Get("operator"); truthyValue(opFunc) {
				op = fmt.Sprintf("OPERATOR(%s)", g.sql(opFunc))
			}

			stack = append(stack, n.Get("expression"))
			stack = append(stack, " "+g.maybeComment(op, nil, n.Comments(), false)+" ")
			stack = append(stack, n.Get("this"))
		} else {
			sqls = append(sqls, g.sql(node))
		}
	}

	return strings.Join(sqls, "")
}

// ceil_floor (generator.py ~4537)
func (g *Generator) f1CeilFloor(e *exp.Expression) string {
	toClause := g.sql(e, "to")
	if toClause != "" {
		name := ""
		if names := e.Kind().FuncSQLNames(); len(names) > 0 {
			name = names[0]
		}
		return fmt.Sprintf("%s(%s TO %s)", name, g.sql(e, "this"), toClause)
	}
	return g.functionFallbackSQL(e)
}

// naked_property (generator.py ~4662)
func (g *Generator) f1NakedProperty(e *exp.Expression) string {
	propertyName, ok := f1PropertyToName[e.Kind()]
	if !ok || propertyName == "" {
		g.unsupported(fmt.Sprintf("Unsupported property %s", e.Kind().String()))
		propertyName = "None"
	}
	return fmt.Sprintf("%s %s", propertyName, g.sql(e, "this"))
}

// get_put_sql (generator.py ~5984)
// Snowflake GET/PUT statements:
//
//	PUT <file> <internalStage> <properties>
//	GET <internalStage> <file> <properties>
func (g *Generator) f1GetPutSQL(e *exp.Expression) string {
	props := e.GetExpr("properties")
	propsSQL := ""
	if props != nil {
		propsSQL = g.propertiesOpts(props, " ", " ", "", false)
	}
	this := g.sql(e, "this")
	target := g.sql(e, "target")

	if e.Is(exp.Put) {
		return fmt.Sprintf("PUT %s %s%s", this, target, propsSQL)
	}
	return fmt.Sprintf("GET %s %s%s", target, this, propsSQL)
}

// _jsonobject_sql (generator.py ~3761)
func (g *Generator) f1JSONObjectSQL(e *exp.Expression, name string) string {
	nullHandling := ""
	if v := e.Get("null_handling"); truthyValue(v) {
		nullHandling = " " + g.f1Str(v)
	}

	uniqueKeys := ""
	if v, ok := e.Get("unique_keys").(bool); ok {
		if v {
			uniqueKeys = " WITH UNIQUE KEYS"
		} else {
			uniqueKeys = " WITHOUT UNIQUE KEYS"
		}
	}

	returnType := g.sql(e, "return_type")
	if returnType != "" {
		returnType = " RETURNING " + returnType
	}
	encoding := g.sql(e, "encoding")
	if encoding != "" {
		encoding = " ENCODING " + encoding
	}

	if name == "" {
		if e.Is(exp.JSONObject) {
			name = "JSON_OBJECT"
		} else {
			name = "JSON_OBJECTAGG"
		}
	}

	var args []any
	for _, x := range e.Expressions() {
		args = append(args, x)
	}
	return g.funcSQLOpts(name, "(", nullHandling+uniqueKeys+returnType+encoding+")", true, args...)
}

// json_path_part (generator.py ~3730)
func (g *Generator) f1JSONPathPart(v any) string {
	switch x := v.(type) {
	case *exp.Expression:
		if x.Is(exp.JSONPathPart) {
			h, ok := baseHandlers[x.Kind()]
			if !ok {
				g.unsupported(fmt.Sprintf("Unsupported JSONPathPart type %s", x.Kind().String()))
				return ""
			}
			return h(g, x)
		}
		return g.sql(x)
	case int:
		return strconv.Itoa(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case json.Number:
		return x.String()
	case float64:
		return strconv.Itoa(int(x))
	case string:
		if g.quoteJSONPathKeyUsingBrackets && g.settings.JsonPathSingleQuoteEscape {
			// Mirrors the Python code, which formats the unescaped value.
			return `\'` + x + `\'`
		}
		escaped := strings.ReplaceAll(x, `"`, `\"`)
		return `"` + escaped + `"`
	}
	return fmt.Sprintf("%v", v)
}

// _jsonpathkey_sql (generator.py ~5225)
func (g *Generator) f1JSONPathKeySQL(e *exp.Expression) string {
	thisVal := e.Get("this")
	if expr, ok := thisVal.(*exp.Expression); ok && expr.Is(exp.JSONPathWildcard) {
		thisSQL := g.f1JSONPathPart(expr)
		if thisSQL != "" {
			return "." + thisSQL
		}
		return ""
	}

	thisStr, isStr := thisVal.(string)
	if isStr {
		safe := f1SafeIdentifier(thisStr)
		if f := g.virtual.SafeJSONPathKey; f != nil {
			safe = f(thisStr)
		}
		if safe {
			return "." + thisStr
		}
	}

	thisSQL := g.f1JSONPathPart(thisVal)
	if g.quoteJSONPathKeyUsingBrackets && g.settings.JsonPathBracketedKeySupported {
		return "[" + thisSQL + "]"
	}
	return "." + thisSQL
}

// _jsonpathsubscript_sql (generator.py ~5241)
func (g *Generator) f1JSONPathSubscriptSQL(e *exp.Expression) string {
	this := g.f1JSONPathPart(e.Get("this"))
	if this != "" {
		return "[" + this + "]"
	}
	return ""
}

// escape_str (generator.py ~2955)
func (g *Generator) f1EscapeStr(text string, escapeBackslash bool, delimiter, escapedDelimiter string, isByteString bool) string {
	var supportsEscapeSequences bool
	if isByteString {
		supportsEscapeSequences = g.flags.ByteStringsSupportEscapedSequences
	} else {
		supportsEscapeSequences = g.flags.StringsSupportEscapedSequences
	}

	if supportsEscapeSequences {
		var b strings.Builder
		for _, ch := range text {
			s := string(ch)
			if escapeBackslash || s != "\\" {
				if rep, ok := g.flags.EscapedSequences[s]; ok {
					b.WriteString(rep)
					continue
				}
			}
			b.WriteString(s)
		}
		text = b.String()
	}

	if delimiter == "" {
		delimiter = g.flags.QuoteEnd
	}
	if escapedDelimiter == "" {
		escapedDelimiter = g.escapedQuoteEnd
	}

	return strings.ReplaceAll(g.replaceLineBreaks(text), delimiter, escapedDelimiter)
}

// query_modifiers (generator.py ~3214); needed by set_operations.
func (g *Generator) f1QueryModifiers(e *exp.Expression, sqls ...string) string {
	limit := e.GetExpr("limit")

	if g.settings.LimitFetch == "LIMIT" && limit.Is(exp.Fetch) {
		limit = exp.New(exp.Limit, "expression", limit.GetExpr("count").Copy())
	} else if g.settings.LimitFetch == "FETCH" && limit.Is(exp.Limit) {
		limit = exp.New(exp.Fetch, "direction", "FIRST", "count", limit.Expr().Copy())
	}

	fetch := limit.Is(exp.Fetch)

	var parts []string
	parts = append(parts, sqls...)
	for _, join := range exp.ExprList(e.GetList("joins")) {
		parts = append(parts, g.sql(join))
	}
	parts = append(parts, g.sql(e, "match"))
	for _, lateral := range exp.ExprList(e.GetList("laterals")) {
		parts = append(parts, g.sql(lateral))
	}
	parts = append(parts,
		g.sql(e, "prewhere"),
		g.sql(e, "where"),
		g.sql(e, "connect"),
		g.sql(e, "group"),
		g.sql(e, "having"),
	)
	// AFTER_HAVING_MODIFIER_TRANSFORMS (dialect-overridable).
	parts = append(parts, g.afterHavingModifiers(e)...)
	parts = append(parts, g.sql(e, "order"))
	parts = append(parts, g.f1OffsetLimitModifiers(e, fetch, limit)...)
	parts = append(parts, g.f1AfterLimitModifiers(e)...)
	parts = append(parts, g.f1OptionsModifier(e))
	parts = append(parts, g.sql(e, "for_"))

	var nonEmpty []string
	for _, part := range parts {
		if part != "" {
			nonEmpty = append(nonEmpty, part)
		}
	}
	return strings.Join(nonEmpty, "")
}

// options_modifier (generator.py ~3241)
func (g *Generator) f1OptionsModifier(e *exp.Expression) string {
	options := g.expressions(e, exprsOpts{Key: "options"})
	if options != "" {
		return " " + options
	}
	return ""
}

// offset_limit_modifiers (generator.py ~3260)
func (g *Generator) f1OffsetLimitModifiers(e *exp.Expression, fetch bool, limit *exp.Expression) []string {
	if fetch {
		return []string{g.sql(e, "offset"), g.sql(limit)}
	}
	return []string{g.sql(limit), g.sql(e, "offset")}
}

// after_limit_modifiers (generator.py ~3268)
func (g *Generator) f1AfterLimitModifiers(e *exp.Expression) []string {
	locks := g.expressions(e, exprsOpts{Key: "locks", Sep: " "})
	if locks != "" {
		locks = " " + locks
	}
	return []string{locks, g.sql(e, "sample")}
}

// Dialect.can_quote (dialects/dialect.py ~1062)
func (g *Generator) f1CanQuote(identifier *exp.Expression, identify string) bool {
	if f := g.virtual.CanQuote; f != nil {
		return f(g, identifier, identify)
	}
	return g.f1CanQuoteBase(identifier, identify)
}

// Dialect.can_quote base implementation (super() for dialect overrides).
func (g *Generator) f1CanQuoteBase(identifier *exp.Expression, identify string) bool {
	if truthyValue(identifier.Get("quoted")) {
		return true
	}
	if identify == "" {
		return false
	}
	if identifier.Parent().Is(exp.Func) {
		return false
	}
	if identify == "true" {
		return true
	}

	isSafe := !g.f1CaseSensitive(identifier.Name()) && f1SafeIdentifier(identifier.Name())

	if identify == "safe" {
		return isSafe
	}
	if identify == "unsafe" {
		return !isSafe
	}
	return false
}

// Dialect.case_sensitive (dialects/dialect.py ~1050): checks if text contains
// any case sensitive characters, based on the dialect's rules.
func (g *Generator) f1CaseSensitive(text string) bool {
	if g.flags.NormalizationStrategy == "CASE_INSENSITIVE" {
		return false
	}
	upper := g.flags.NormalizationStrategy == "UPPERCASE"
	for _, ch := range text {
		if upper {
			if unicode.IsLower(ch) {
				return true
			}
		} else if unicode.IsUpper(ch) {
			return true
		}
	}
	return false
}

// f1SafeIdentifier mirrors exp.SAFE_IDENTIFIER_RE: ^[_a-zA-Z][\w]*$ with
// unicode \w semantics (same as exp's private safeIdentifier).
func f1SafeIdentifier(name string) bool {
	if name == "" {
		return false
	}
	for i, r := range name {
		if i == 0 {
			if r != '_' && !(r >= 'a' && r <= 'z') && !(r >= 'A' && r <= 'Z') {
				return false
			}
		} else if r != '_' && !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			return false
		}
	}
	return true
}

// f1FirstCharIsDigit mirrors Python text[:1].isdigit().
func f1FirstCharIsDigit(text string) bool {
	for _, r := range text {
		return unicode.IsDigit(r)
	}
	return false
}

// f1Str mirrors Python str(value) for raw arg values interpolated into
// f-strings: expressions render via the default ("") dialect like
// Expression.__str__, bools render as True/False.
func (g *Generator) f1Str(v any) string {
	switch x := v.(type) {
	case nil:
		return "None"
	case *exp.Expression:
		return f1DefaultSQL(x)
	case bool:
		if x {
			return "True"
		}
		return "False"
	}
	return fmt.Sprintf("%v", v)
}

// f1StrOrEmpty is f1Str with Python's args.get(key, "") default.
func (g *Generator) f1StrOrEmpty(v any) string {
	if v == nil {
		return ""
	}
	return g.f1Str(v)
}

// f1DefaultSQL mirrors Expression.sql() with no dialect (used by Python
// str(expression) and e.sql() calls inside the generator).
func f1DefaultSQL(e *exp.Expression) string {
	g2, err := New("", Options{})
	if err != nil {
		return ""
	}
	sql, err := g2.Generate(e, true)
	if err != nil {
		return ""
	}
	return sql
}

// f1SetParent mirrors Python's `node.parent = parent` assignments on
// synthesized nodes: attaching and detaching under a throwaway key leaves the
// child's parent pointer set without changing the parent's args.
func f1SetParent(child, parent *exp.Expression) {
	if child == nil || parent == nil {
		return
	}
	const tmpKey = "_f1_parent_tmp"
	parent.Set(tmpKey, child)
	parent.Set(tmpKey, nil)
}

// f1CastText renders Python's `self.sql(exp.cast(<sql string>, <type>))` for
// already-rendered operands (no parser is available to re-parse the string).
func (g *Generator) f1CastText(sqlText string, dt exp.DType) string {
	return fmt.Sprintf("CAST(%s AS %s)", sqlText, g.sql(exp.New(exp.DataType, "this", dt)))
}

// f1StrPtr dereferences an optional flag string ("" when nil).
func f1StrPtr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// f1IntString mirrors Python's f"{int(s, base)}" using big integers.
func f1IntString(s string, base int) string {
	n := new(big.Int)
	if _, ok := n.SetString(s, base); !ok {
		return s
	}
	return n.String()
}

// f1SetOpDistinctByDefault mirrors Dialect.SET_OP_DISTINCT_BY_DEFAULT. The
// per-dialect overrides aren't part of the generated flags tables yet, so
// the dialect mapping is hand-maintained here (matching the parser's
// setOpDistinctByDefault).
func (g *Generator) f1SetOpDistinctByDefault(kind exp.Kind) *bool {
	switch g.DialectName {
	case "bigquery":
		return nil
	case "clickhouse":
		if kind == exp.Union {
			return nil
		}
		b := false
		return &b
	}
	b := true
	return &b
}

// f1TriBoolEqual mirrors Python `a is b` for True/False/None tri-states.
func f1TriBoolEqual(a, b *bool) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

// f1DialectClassName returns the Python dialect class name used in
// unsupported-messages (e.g. "Dialect" for the base dialect).
func (g *Generator) f1DialectClassName() string {
	if name, ok := f1DialectClassNames[g.DialectName]; ok {
		return name
	}
	return "Dialect"
}

var f1DialectClassNames = map[string]string{
	"athena":      "Athena",
	"bigquery":    "BigQuery",
	"clickhouse":  "ClickHouse",
	"databricks":  "Databricks",
	"doris":       "Doris",
	"dremio":      "Dremio",
	"drill":       "Drill",
	"druid":       "Druid",
	"duckdb":      "DuckDB",
	"dune":        "Dune",
	"exasol":      "Exasol",
	"fabric":      "Fabric",
	"hive":        "Hive",
	"materialize": "Materialize",
	"mysql":       "MySQL",
	"oracle":      "Oracle",
	"postgres":    "Postgres",
	"presto":      "Presto",
	"prql":        "PRQL",
	"redshift":    "Redshift",
	"risingwave":  "RisingWave",
	"singlestore": "SingleStore",
	"snowflake":   "Snowflake",
	"solr":        "Solr",
	"spark":       "Spark",
	"spark2":      "Spark2",
	"sqlite":      "SQLite",
	"starrocks":   "StarRocks",
	"tableau":     "Tableau",
	"teradata":    "Teradata",
	"trino":       "Trino",
	"tsql":        "TSQL",
}

// f1PropertyToName hand-ports exp.Properties.PROPERTY_TO_NAME.
var f1PropertyToName = map[exp.Kind]string{
	exp.AlgorithmProperty:     "ALGORITHM",
	exp.AutoIncrementProperty: "AUTO_INCREMENT",
	exp.CharacterSetProperty:  "CHARACTER SET",
	exp.ClusteredByProperty:   "CLUSTERED_BY",
	exp.CollateProperty:       "COLLATE",
	exp.SchemaCommentProperty: "COMMENT",
	exp.CredentialsProperty:   "CREDENTIALS",
	exp.DefinerProperty:       "DEFINER",
	exp.DistKeyProperty:       "DISTKEY",
	exp.DistributedByProperty: "DISTRIBUTED_BY",
	exp.DistStyleProperty:     "DISTSTYLE",
	exp.EngineProperty:        "ENGINE",
	exp.ExecuteAsProperty:     "EXECUTE AS",
	exp.FileFormatProperty:    "FORMAT",
	exp.LanguageProperty:      "LANGUAGE",
	exp.LocationProperty:      "LOCATION",
	exp.LockProperty:          "LOCK",
	exp.PartitionedByProperty: "PARTITIONED_BY",
	exp.ReturnsProperty:       "RETURNS",
	exp.RowFormatProperty:     "ROW_FORMAT",
	exp.SortKeyProperty:       "SORTKEY",
	exp.EncodeProperty:        "ENCODE",
	exp.IncludeProperty:       "INCLUDE",
}

// columnParts dispatches to a dialect override or the base implementation.
func (g *Generator) columnParts(e *exp.Expression) string {
	if f := g.virtual.ColumnParts; f != nil {
		return f(g, e)
	}
	return g.columnPartsBase(e)
}

// withProperties dispatches to a dialect override or the base implementation.
func (g *Generator) withProperties(properties *exp.Expression) string {
	if f := g.virtual.WithProperties; f != nil {
		return f(g, properties)
	}
	return g.withPropertiesBase(properties)
}

// locateProperties dispatches to a dialect override or the base implementation.
func (g *Generator) locateProperties(properties *exp.Expression) map[string][]*exp.Expression {
	if f := g.virtual.LocateProperties; f != nil {
		return f(g, properties)
	}
	return g.locatePropertiesBase(properties)
}

// tableParts dispatches to a dialect override or the base implementation.
func (g *Generator) tableParts(e *exp.Expression) string {
	if f := g.virtual.TableParts; f != nil {
		return f(g, e)
	}
	return g.tablePartsBase(e)
}
