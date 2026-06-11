// Port of sqlglot/generators/fabric.py (FabricGenerator extends
// TSQLGenerator).

package generator

import (
	"strconv"
	"strings"

	"github.com/jonathan-fulton/sqlglot-go/exp"
)

// fabricTemporalTypes mirrors exp.DataType.TEMPORAL_TYPES.
var fabricTemporalTypes = map[exp.DType]bool{
	exp.DTypeDATE: true, exp.DTypeDATE32: true, exp.DTypeDATETIME: true,
	exp.DTypeDATETIME2: true, exp.DTypeDATETIME64: true, exp.DTypeSMALLDATETIME: true,
	exp.DTypeTIME: true, exp.DTypeTIMESTAMP: true, exp.DTypeTIMESTAMPNTZ: true,
	exp.DTypeTIMESTAMPLTZ: true, exp.DTypeTIMESTAMPTZ: true, exp.DTypeTIMESTAMP_MS: true,
	exp.DTypeTIMESTAMP_NS: true, exp.DTypeTIMESTAMP_S: true, exp.DTypeTIMETZ: true,
}

// _cap_data_type_precision: cap the precision of a DataType to a maximum of
// maxPrecision digits. If no precision is specified, default to maxPrecision.
func fabricCapDataTypePrecision(expression *exp.Expression, maxPrecision int) *exp.Expression {
	precisionParam := expression.Find(exp.DataTypeParam)

	targetPrecision := maxPrecision
	if precisionParam != nil && precisionParam.This() != nil {
		if current, err := strconv.Atoi(precisionParam.This().Name()); err == nil && !precisionParam.This().IsString() {
			if current < maxPrecision {
				targetPrecision = current
			}
		}
	}

	return exp.New(exp.DataType,
		"this", expression.Get("this"),
		"expressions", []any{exp.New(exp.DataTypeParam, "this", dlhNum(strconv.Itoa(targetPrecision)))},
	)
}

// _add_default_precision_to_varchar: transform function to add VARCHAR(MAX)
// or CHAR(MAX) for cross-dialect conversion.
func fabricAddDefaultPrecisionToVarchar(expression *exp.Expression) *exp.Expression {
	if expression.Is(exp.Create) &&
		strings.ToUpper(expression.Text("kind")) == "TABLE" &&
		expression.This() != nil && expression.This().Is(exp.Schema) {
		for _, column := range expression.This().Expressions() {
			if !column.Is(exp.ColumnDef) {
				continue
			}
			columnType := column.GetExpr("kind")
			if columnType != nil && columnType.Is(exp.DataType) &&
				(columnType.Get("this") == exp.DTypeVARCHAR || columnType.Get("this") == exp.DTypeCHAR) &&
				len(columnType.Expressions()) == 0 {
				// For transpilation, VARCHAR/CHAR without precision becomes VARCHAR(MAX)/CHAR(MAX)
				columnType.Set("expressions", []any{exp.NewVar("MAX")})
			}
		}
	}

	return expression
}

// datatype_sql
func fabricDatatypeSQL(g *Generator, e *exp.Expression) string {
	// Check if this is a temporal type that needs precision handling. Fabric limits temporal
	// types to max 6 digits precision. When no precision is specified, we default to 6 digits.
	if dt, ok := e.Get("this").(exp.DType); ok && fabricTemporalTypes[dt] && dt != exp.DTypeDATE {
		// Create a new expression with the capped precision
		e = fabricCapDataTypePrecision(e, 6)
	}

	return g.datatypeSQL(e)
}

// cast_sql
func fabricCastSQL(g *Generator, e *exp.Expression, safePrefix string) string {
	// Cast to DATETIMEOFFSET if inside an AT TIME ZONE expression
	// https://learn.microsoft.com/en-us/sql/t-sql/data-types/datetimeoffset-transact-sql#microsoft-fabric-support
	if f3IsType(e, exp.DTypeTIMESTAMPTZ) {
		atTimeZone := e.FindAncestor(exp.AtTimeZone, exp.Select)

		// Return normal cast, if the expression is not in an AT TIME ZONE context
		if atTimeZone == nil || !atTimeZone.Is(exp.AtTimeZone) {
			return g.castSQLPrefix(e, safePrefix)
		}

		// Get the precision from the original TIMESTAMPTZ cast and cap it to 6
		cappedDataType := fabricCapDataTypePrecision(e.GetExpr("to"), 6)
		precisionValue := 6
		if precision := cappedDataType.Find(exp.DataTypeParam); precision != nil && precision.This() != nil {
			if v, err := strconv.Atoi(precision.This().Name()); err == nil && !precision.This().IsString() {
				precisionValue = v
			}
		}

		// Do the cast explicitly to bypass sqlglot's default handling
		return "CAST(" + dlhPyStr(e.This()) + " AS DATETIMEOFFSET(" + strconv.Itoa(precisionValue) + "))"
	}

	return g.castSQLPrefix(e, safePrefix)
}

// attimezone_sql
func fabricAtTimeZoneSQL(g *Generator, e *exp.Expression) string {
	// Wrap the AT TIME ZONE expression in a cast to DATETIME2 if it contains a TIMESTAMPTZ
	// https://learn.microsoft.com/en-us/sql/t-sql/data-types/datetimeoffset-transact-sql#microsoft-fabric-support
	timestamptzCast := e.Find(exp.Cast)
	if timestamptzCast != nil && f3IsType(timestamptzCast.GetExpr("to"), exp.DTypeTIMESTAMPTZ) {
		// Get the precision from the original TIMESTAMPTZ cast and cap it to 6
		dataType := timestamptzCast.GetExpr("to")
		cappedDataType := fabricCapDataTypePrecision(dataType, 6)
		precision := 6
		if precisionParam := cappedDataType.Find(exp.DataTypeParam); precisionParam != nil {
			if v, err := strconv.Atoi(precisionParam.This().Name()); err == nil {
				precision = v
			}
		}

		// Generate the AT TIME ZONE expression (which will handle the inner cast conversion)
		atTimeZoneSQL := g.attimezoneSQL(e)

		// Wrap it in an outer cast to DATETIME2
		return "CAST(" + atTimeZoneSQL + " AS DATETIME2(" + strconv.Itoa(precision) + "))"
	}

	return g.attimezoneSQL(e)
}

// unixtotime_sql
func fabricUnixToTimeSQL(g *Generator, e *exp.Expression) string {
	scale := e.GetExpr("scale")
	timestamp := e.This()

	// scale in (None, exp.UnixToTime.SECONDS) — SECONDS is Literal.number(0)
	if scale != nil && !postgresPyEq(scale, dlhNum("0")) {
		g.unsupported("UnixToTime scale " + dlhPyStr(scale) + " is not supported by Fabric")
		return ""
	}

	// Convert unix timestamp (seconds) to microseconds and round to avoid decimals
	microseconds := exp.New(exp.Mul, "this", timestamp, "expression", dlhNum("1e6"))
	rounded := exp.New(exp.Round, "this", microseconds, "decimals", dlhNum("0"))
	roundedMsAsBigint := dlhCastType(rounded, exp.DTypeBIGINT, nil, false)

	// Create the base datetime as '1970-01-01' cast to DATETIME2(6)
	epochStart := dlhCast(dlhStr("1970-01-01"), exp.New(exp.DataType,
		"this", exp.DTypeDATETIME2,
		"expressions", []any{exp.New(exp.DataTypeParam, "this", dlhNum("6"))},
		"nested", false,
	), nil, false)

	dateadd := exp.New(exp.DateAdd,
		"this", epochStart,
		"expression", roundedMsAsBigint,
		"unit", dlhStr("MICROSECONDS"),
	)
	return g.sql(dateadd)
}

func init() {
	RegisterDialectExtending("fabric", "tsql", map[exp.Kind]handler{
		// TRANSFORMS
		exp.Create: preprocessThen(tsqlCreateSQL, fabricAddDefaultPrecisionToVarchar),

		// Method overrides
		exp.DataType: fabricDatatypeSQL,
		exp.Cast: func(g *Generator, e *exp.Expression) string {
			return fabricCastSQL(g, e, "")
		},
		exp.TryCast: func(g *Generator, e *exp.Expression) string {
			return fabricCastSQL(g, e, "TRY_")
		},
		exp.AtTimeZone: fabricAtTimeZoneSQL,
		exp.UnixToTime: fabricUnixToTimeSQL,
	}, GenVirtual{})
}
