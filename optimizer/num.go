package optimizer

// Python-number semantics for optimizer/simplify.py: SQL number literals
// behave like Python ints (arbitrary precision) or decimal.Decimal values
// (exact coefficient*10^exp arithmetic, 28 significant digit division with
// ROUND_HALF_EVEN, and decimal __str__ formatting).

import (
	"math/big"
	"strings"
)

// decimalPrec mirrors decimal.getcontext().prec.
const decimalPrec = 28

var (
	bigZero = big.NewInt(0)
	bigOne  = big.NewInt(1)
	bigTen  = big.NewInt(10)
)

// pyNum is either a Python int (isInt) or a Decimal (coeff * 10^exp).
type pyNum struct {
	isInt bool
	i     *big.Int // int value when isInt
	coeff *big.Int // signed decimal coefficient
	exp   int      // decimal exponent
}

// parsePyInt mirrors Python int(str): optional sign followed by digits.
func parsePyInt(s string) (*big.Int, bool) {
	t := strings.TrimSpace(s)
	if t == "" {
		return nil, false
	}
	body := t
	if body[0] == '+' || body[0] == '-' {
		body = body[1:]
	}
	if body == "" {
		return nil, false
	}
	for _, r := range body {
		if r < '0' || r > '9' {
			return nil, false
		}
	}
	i, ok := new(big.Int).SetString(t, 10)
	return i, ok
}

// parsePyNum mirrors Literal.to_py for number literals: int(this) first,
// falling back to Decimal(this).
func parsePyNum(s string) (pyNum, bool) {
	if i, ok := parsePyInt(s); ok {
		return pyNum{isInt: true, i: i}, true
	}
	return parseDecimal(s)
}

// parseDecimal mirrors decimal.Decimal(str) for finite numbers.
func parseDecimal(s string) (pyNum, bool) {
	t := strings.TrimSpace(s)
	if t == "" {
		return pyNum{}, false
	}
	neg := false
	if t[0] == '+' || t[0] == '-' {
		neg = t[0] == '-'
		t = t[1:]
	}
	mant := t
	exp := 0
	if i := strings.IndexAny(t, "eE"); i >= 0 {
		mant = t[:i]
		expPart := t[i+1:]
		e, ok := parsePyInt(expPart)
		if !ok || !e.IsInt64() {
			return pyNum{}, false
		}
		exp = int(e.Int64())
	}
	intPart := mant
	fracPart := ""
	if i := strings.IndexByte(mant, '.'); i >= 0 {
		intPart = mant[:i]
		fracPart = mant[i+1:]
	}
	if intPart == "" && fracPart == "" {
		return pyNum{}, false
	}
	digits := intPart + fracPart
	for _, r := range digits {
		if r < '0' || r > '9' {
			return pyNum{}, false
		}
	}
	coeff, ok := new(big.Int).SetString(digits, 10)
	if !ok {
		// e.g. "." with no digits
		return pyNum{}, false
	}
	if neg {
		coeff.Neg(coeff)
	}
	return pyNum{coeff: coeff, exp: exp - len(fracPart)}, true
}

func (n pyNum) toDecimal() pyNum {
	if !n.isInt {
		return n
	}
	return pyNum{coeff: new(big.Int).Set(n.i), exp: 0}
}

func (n pyNum) sign() int {
	if n.isInt {
		return n.i.Sign()
	}
	return n.coeff.Sign()
}

func (n pyNum) isZero() bool { return n.sign() == 0 }

func (n pyNum) neg() pyNum {
	if n.isInt {
		return pyNum{isInt: true, i: new(big.Int).Neg(n.i)}
	}
	return pyNum{coeff: new(big.Int).Neg(n.coeff), exp: n.exp}
}

func (n pyNum) abs() pyNum {
	if n.sign() < 0 {
		return n.neg()
	}
	return n
}

func pow10(n int) *big.Int {
	return new(big.Int).Exp(bigTen, big.NewInt(int64(n)), nil)
}

// alignDecimals returns the coefficients of a and b scaled to a common
// (minimum) exponent.
func alignDecimals(a, b pyNum) (ca, cb *big.Int, exp int) {
	a, b = a.toDecimal(), b.toDecimal()
	exp = a.exp
	if b.exp < exp {
		exp = b.exp
	}
	ca = new(big.Int).Mul(a.coeff, pow10(a.exp-exp))
	cb = new(big.Int).Mul(b.coeff, pow10(b.exp-exp))
	return ca, cb, exp
}

func numAdd(a, b pyNum) pyNum {
	if a.isInt && b.isInt {
		return pyNum{isInt: true, i: new(big.Int).Add(a.i, b.i)}
	}
	ca, cb, exp := alignDecimals(a, b)
	return pyNum{coeff: ca.Add(ca, cb), exp: exp}
}

func numSub(a, b pyNum) pyNum {
	if a.isInt && b.isInt {
		return pyNum{isInt: true, i: new(big.Int).Sub(a.i, b.i)}
	}
	ca, cb, exp := alignDecimals(a, b)
	return pyNum{coeff: ca.Sub(ca, cb), exp: exp}
}

func numMul(a, b pyNum) pyNum {
	if a.isInt && b.isInt {
		return pyNum{isInt: true, i: new(big.Int).Mul(a.i, b.i)}
	}
	da, db := a.toDecimal(), b.toDecimal()
	return pyNum{coeff: new(big.Int).Mul(da.coeff, db.coeff), exp: da.exp + db.exp}
}

func decimalDigits(c *big.Int) int {
	if c.Sign() == 0 {
		return 1
	}
	return len(new(big.Int).Abs(c).String())
}

// numDiv mirrors Decimal.__truediv__ (CPython _pydecimal __truediv__ +
// _fix with 28-digit precision and ROUND_HALF_EVEN).
func numDiv(a, b pyNum) (pyNum, bool) {
	da, db := a.toDecimal(), b.toDecimal()
	if db.coeff.Sign() == 0 {
		return pyNum{}, false
	}
	sign := 1
	if da.coeff.Sign()*db.coeff.Sign() < 0 {
		sign = -1
	}
	op1 := new(big.Int).Abs(da.coeff)
	op2 := new(big.Int).Abs(db.coeff)
	idealExp := da.exp - db.exp

	shift := decimalDigits(op2) - decimalDigits(op1) + decimalPrec + 1
	exp := da.exp - db.exp - shift

	var coeff, rem big.Int
	if shift >= 0 {
		coeff.QuoRem(new(big.Int).Mul(op1, pow10(shift)), op2, &rem)
	} else {
		coeff.QuoRem(op1, new(big.Int).Mul(op2, pow10(-shift)), &rem)
	}
	if rem.Sign() != 0 {
		// result is not exact; adjust to ensure correct rounding
		if new(big.Int).Mod(&coeff, big.NewInt(5)).Sign() == 0 {
			coeff.Add(&coeff, bigOne)
		}
	} else {
		// result is exact; get as close to ideal exponent as possible
		for exp < idealExp && new(big.Int).Mod(&coeff, bigTen).Sign() == 0 {
			coeff.Quo(&coeff, bigTen)
			exp++
		}
	}
	res := pyNum{coeff: &coeff, exp: exp}
	res = res.fix()
	if sign < 0 {
		res.coeff.Neg(res.coeff)
	}
	return res, true
}

// fix rounds a (non-negative) decimal to decimalPrec digits, ROUND_HALF_EVEN.
func (n pyNum) fix() pyNum {
	digits := decimalDigits(n.coeff)
	if digits <= decimalPrec {
		return n
	}
	drop := digits - decimalPrec
	scale := pow10(drop)
	var q, r big.Int
	q.QuoRem(n.coeff, scale, &r)
	r2 := new(big.Int).Lsh(new(big.Int).Abs(&r), 1) // 2*|r|
	switch r2.Cmp(scale) {
	case 1:
		q.Add(&q, bigOne)
	case 0:
		if new(big.Int).Mod(&q, big.NewInt(2)).Sign() != 0 {
			q.Add(&q, bigOne)
		}
	}
	exp := n.exp + drop
	if decimalDigits(&q) > decimalPrec {
		// rounding carried over (e.g. 999...9 -> 1000...0)
		q.Quo(&q, bigTen)
		exp++
	}
	return pyNum{coeff: &q, exp: exp}
}

// numCmp compares two numbers (-1, 0, 1), upcasting ints to decimals.
func numCmp(a, b pyNum) int {
	if a.isInt && b.isInt {
		return a.i.Cmp(b.i)
	}
	ca, cb, _ := alignDecimals(a, b)
	return ca.Cmp(cb)
}

// String mirrors str(int) / decimal __str__ (to-scientific-string).
func (n pyNum) String() string {
	if n.isInt {
		return n.i.String()
	}
	sign := ""
	c := n.coeff
	if c.Sign() < 0 {
		sign = "-"
		c = new(big.Int).Neg(c)
	}
	digits := c.String()
	leftdigits := n.exp + len(digits)

	var dotplace int
	if n.exp <= 0 && leftdigits > -6 {
		dotplace = leftdigits
	} else {
		dotplace = 1
	}

	var intpart, fracpart string
	if dotplace <= 0 {
		intpart = "0"
		fracpart = "." + strings.Repeat("0", -dotplace) + digits
	} else if dotplace >= len(digits) {
		intpart = digits + strings.Repeat("0", dotplace-len(digits))
		fracpart = ""
	} else {
		intpart = digits[:dotplace]
		fracpart = "." + digits[dotplace:]
	}

	exppart := ""
	if leftdigits != dotplace {
		e := leftdigits - dotplace
		if e >= 0 {
			exppart = "E+" + itoa(e)
		} else {
			exppart = "E-" + itoa(-e)
		}
	}
	return sign + intpart + fracpart + exppart
}

func itoa(n int) string {
	return big.NewInt(int64(n)).String()
}

// isIntNum mirrors Python isinstance(to_py(), int).
func (n pyNum) isIntKind() bool { return n.isInt }

// int64 returns the value as an int64 when it fits exactly. The decimal case
// mirrors Python int(Decimal): truncation toward zero.
func (n pyNum) int64() (int64, bool) {
	if n.isInt {
		if !n.i.IsInt64() {
			return 0, false
		}
		return n.i.Int64(), true
	}
	d := n
	var v big.Int
	if d.exp >= 0 {
		v.Mul(d.coeff, pow10(d.exp))
	} else {
		v.Quo(d.coeff, pow10(-d.exp))
	}
	if !v.IsInt64() {
		return 0, false
	}
	return v.Int64(), true
}
