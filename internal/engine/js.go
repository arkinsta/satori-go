// SPDX-License-Identifier: MPL-2.0

package engine

import (
	"errors"
	"fmt"
	"math"
	"runtime"
	"strconv"
	"strings"
)

// Satori's styles and props are dynamic JavaScript objects. The port keeps that
// shape: a value is nil (undefined), jsNull, bool, float64, string, []any,
// *Obj, *Element, or a Go type of a parsed CSS value.

type nullType struct{}

// jsNull is JavaScript's null, e.g. from JSON. undefined is nil.
var jsNull = nullType{}

func isNullish(v any) bool { return v == nil || v == any(jsNull) }

// Obj is an object that keeps the insertion order of its keys, like in
// JavaScript, which makes the output deterministic. It isn't safe for
// concurrent use; every render builds its own.
type Obj struct {
	entries []objEntry
	index   map[string]int // only for large objects
}

type objEntry struct {
	key string
	val any
}

const objIndexThreshold = 48

// obj builds an object from alternating keys and values.
func obj(kv ...any) *Obj {
	o := &Obj{entries: make([]objEntry, 0, len(kv)/2)}
	for i := 0; i+1 < len(kv); i += 2 {
		o.Set(kv[i].(string), kv[i+1])
	}
	return o
}

func (o *Obj) find(key string) int {
	if o == nil {
		return -1
	}
	if len(o.entries) > objIndexThreshold {
		if o.index == nil {
			o.index = make(map[string]int, len(o.entries)*2)
			for i := range o.entries {
				o.index[o.entries[i].key] = i
			}
		}
		if i, ok := o.index[key]; ok {
			return i
		}
		return -1
	}
	for i := range o.entries {
		if o.entries[i].key == key {
			return i
		}
	}
	return -1
}

// Get returns the value of a key, or nil. It's safe on a nil object.
func (o *Obj) Get(key string) any {
	if i := o.find(key); i >= 0 {
		return o.entries[i].val
	}
	return nil
}

// Has is JavaScript's `key in o`: also true when the value is undefined.
func (o *Obj) Has(key string) bool { return o.find(key) >= 0 }

// Set sets a value. Like in JavaScript, an existing key keeps its position, and
// setting undefined (nil) keeps the key.
func (o *Obj) Set(key string, val any) {
	if i := o.find(key); i >= 0 {
		o.entries[i].val = val
		return
	}
	o.entries = append(o.entries, objEntry{key, val})
	if o.index != nil {
		o.index[key] = len(o.entries) - 1
	}
}

// Delete removes a key.
func (o *Obj) Delete(key string) {
	i := o.find(key)
	if i < 0 {
		return
	}
	o.entries = append(o.entries[:i:i], o.entries[i+1:]...)
	o.index = nil
}

// Keys returns the keys in insertion order, as a copy.
func (o *Obj) Keys() []string {
	if o == nil {
		return nil
	}
	keys := make([]string, len(o.entries))
	for i := range o.entries {
		keys[i] = o.entries[i].key
	}
	return keys
}

// Len is the number of keys.
func (o *Obj) Len() int {
	if o == nil {
		return 0
	}
	return len(o.entries)
}

// Clone is `{ ...o }`.
func (o *Obj) Clone() *Obj {
	c := &Obj{}
	if o != nil {
		c.entries = append(make([]objEntry, 0, len(o.entries)+8), o.entries...)
	}
	return c
}

// Assign is Object.assign(o, ...others). It returns o.
func (o *Obj) Assign(others ...*Obj) *Obj {
	for _, other := range others {
		if other == nil {
			continue
		}
		for _, e := range other.entries {
			o.Set(e.key, e.val)
		}
	}
	return o
}

// Num returns a value if it's a number.
func (o *Obj) Num(key string) (float64, bool) {
	n, ok := o.Get(key).(float64)
	return n, ok
}

// NumOr returns a value if it's a number other than NaN, or else a fallback.
func (o *Obj) NumOr(key string, fallback float64) float64 {
	if n, ok := o.Get(key).(float64); ok && n == n {
		return n
	}
	return fallback
}

// Str returns a value if it's a string, or else "".
func (o *Obj) Str(key string) string {
	s, _ := o.Get(key).(string)
	return s
}

// jsError is a thrown JavaScript Error.
type jsError struct{ msg string }

func (e *jsError) Error() string { return e.msg }

// abortError ends the whole render, e.g. when a limit is exceeded or the
// context is done. tryCatch doesn't catch it.
type abortError struct{ err error }

func (e *abortError) Error() string { return e.err.Error() }
func (e *abortError) Unwrap() error { return e.err }

// throw is `throw new Error(message)`. The engine unwinds with panics, like
// the original does with exceptions. They're recovered by tryCatch and at the
// boundary of the package, and never reach callers.
func throw(format string, args ...any) {
	if len(args) > 0 {
		format = fmt.Sprintf(format, args...)
	}
	panic(&jsError{format})
}

// throwErr throws an existing error.
func throwErr(err error) { panic(err) }

// abort ends the render with an error that can't be caught.
func abort(err error) { panic(&abortError{err}) }

// recoverError converts a recovered value to an error, or panics again if it's
// not one of ours. Runtime errors are the TypeErrors of JavaScript.
func recoverError(r any) error {
	switch r := r.(type) {
	case nil:
		return nil
	case *abortError:
		return r
	case runtime.Error:
		return fmt.Errorf("internal error: %w", r)
	case error:
		return r
	}
	return fmt.Errorf("internal error: %v", r)
}

// tryCatch runs f and returns what it throws. Aborts pass through.
func tryCatch(f func()) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = recoverError(r)
			var a *abortError
			if errors.As(err, &a) {
				panic(a)
			}
		}
	}()
	f()
	return nil
}

// numStr is String(n) for a number.
func numStr(n float64) string {
	switch {
	case n != n:
		return "NaN"
	case math.IsInf(n, 1):
		return "Infinity"
	case math.IsInf(n, -1):
		return "-Infinity"
	case n == 0:
		return "0"
	}
	if n == math.Trunc(n) && math.Abs(n) < 1e15 {
		return strconv.FormatInt(int64(n), 10)
	}
	abs := math.Abs(n)
	if abs >= 1e21 || abs < 1e-6 {
		// 1.5e-07 is written as 1.5e-7.
		s := strconv.FormatFloat(n, 'e', -1, 64)
		mantissa, exp, _ := strings.Cut(s, "e")
		sign := exp[:1]
		exp = strings.TrimLeft(exp[1:], "0")
		return mantissa + "e" + sign + exp
	}
	return strconv.FormatFloat(n, 'f', -1, 64)
}

// str is String(v).
func str(v any) string {
	switch v := v.(type) {
	case nil:
		return "undefined"
	case nullType:
		return "null"
	case string:
		return v
	case float64:
		return numStr(v)
	case int:
		return strconv.Itoa(v)
	case bool:
		return strconv.FormatBool(v)
	case []any:
		parts := make([]string, len(v))
		for i, item := range v {
			if !isNullish(item) {
				parts[i] = str(item)
			}
		}
		return strings.Join(parts, ",")
	case []string:
		return strings.Join(v, ",")
	case fmt.Stringer:
		return v.String()
	}
	return "[object Object]"
}

// truthy is Boolean(v).
func truthy(v any) bool {
	switch v := v.(type) {
	case nil, nullType:
		return false
	case bool:
		return v
	case float64:
		return v != 0 && v == v
	case int:
		return v != 0
	case string:
		return v != ""
	}
	return true
}

func isJSSpace(c byte) bool {
	return c == ' ' || c >= '\t' && c <= '\r'
}

const jsSpaces = " \t\n\v\f\r\u00a0\u1680\u2000\u2001\u2002\u2003\u2004\u2005\u2006\u2007\u2008\u2009\u200a\u2028\u2029\u202f\u205f\u3000\ufeff"

// jsTrim is s.trim().
func jsTrim(s string) string { return strings.Trim(s, jsSpaces) }

// numberPrefix returns the length of the longest decimal number at the start
// of s, without Infinity.
func numberPrefix(s string) int {
	i := 0
	if i < len(s) && (s[i] == '+' || s[i] == '-') {
		i++
	}
	digits := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
		digits++
	}
	if i < len(s) && s[i] == '.' {
		j := i + 1
		for j < len(s) && s[j] >= '0' && s[j] <= '9' {
			j++
		}
		if digits > 0 || j > i+1 {
			digits += j - i - 1
			i = j
		}
	}
	if digits == 0 {
		return 0
	}
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		j := i + 1
		if j < len(s) && (s[j] == '+' || s[j] == '-') {
			j++
		}
		k := j
		for k < len(s) && s[k] >= '0' && s[k] <= '9' {
			k++
		}
		if k > j {
			i = k
		}
	}
	return i
}

// parseFloat is JavaScript's parseFloat(). It returns NaN without a number.
func parseFloat(s string) float64 {
	s = strings.TrimLeft(s, jsSpaces)
	n := numberPrefix(s)
	if n == 0 {
		t := strings.TrimLeft(s, "+-")
		if len(s)-len(t) <= 1 && strings.HasPrefix(t, "Infinity") {
			if s[0] == '-' {
				return math.Inf(-1)
			}
			return math.Inf(1)
		}
		return math.NaN()
	}
	f, err := strconv.ParseFloat(s[:n], 64)
	if err != nil && !math.IsInf(f, 0) {
		return math.NaN()
	}
	return f
}

// parseInt is parseInt(s, 10).
func parseInt(s string) float64 {
	s = strings.TrimLeft(s, jsSpaces)
	i := 0
	if i < len(s) && (s[i] == '+' || s[i] == '-') {
		i++
	}
	j := i
	for j < len(s) && s[j] >= '0' && s[j] <= '9' {
		j++
	}
	if j == i {
		return math.NaN()
	}
	f, _ := strconv.ParseFloat(s[:j], 64)
	return f
}

// toNumber is Number(v).
func toNumber(v any) float64 {
	switch v := v.(type) {
	case float64:
		return v
	case int:
		return float64(v)
	case nullType:
		return 0
	case bool:
		if v {
			return 1
		}
		return 0
	case string:
		s := jsTrim(v)
		if s == "" {
			return 0
		}
		if n := numberPrefix(s); n == len(s) {
			return parseFloat(s)
		}
		switch s {
		case "Infinity", "+Infinity":
			return math.Inf(1)
		case "-Infinity":
			return math.Inf(-1)
		}
		if len(s) > 2 && s[0] == '0' {
			if base := map[byte]int{'x': 16, 'X': 16, 'b': 2, 'B': 2, 'o': 8, 'O': 8}[s[1]]; base != 0 {
				if n, err := strconv.ParseUint(s[2:], base, 64); err == nil {
					return float64(n)
				}
			}
		}
	}
	return math.NaN()
}

// jsRound is Math.round(): halves round up.
func jsRound(n float64) float64 {
	if n != n || math.IsInf(n, 0) {
		return n
	}
	// The conversion stops the compiler from fusing the product of a caller with
	// the subtraction, which gives other results than JavaScript.
	n = float64(n)
	f := math.Floor(n)
	if n-f >= 0.5 {
		return f + 1
	}
	return f
}

// toFixed is n.toFixed(digits), which rounds the exact binary value and halves
// away from zero.
func toFixed(n float64, digits int) string {
	if n != n || math.Abs(n) >= 1e21 {
		return numStr(n)
	}
	// strconv rounds exact ties to even. They have at most digits+1 binary digits
	// after the point.
	if scaled := math.Ldexp(n, digits+1); scaled == math.Trunc(scaled) {
		if s := strconv.FormatFloat(n, 'f', digits+1, 64); s[len(s)-1] == '5' {
			n = math.Nextafter(n, math.Copysign(math.Inf(1), n))
		}
	}
	s := strconv.FormatFloat(n, 'f', digits, 64)
	if strings.HasPrefix(s, "-") && strings.Trim(s, "-0.") == "" && n == 0 {
		return s[1:]
	}
	return s
}

// truncInt is ~~n.
func truncInt(n float64) float64 {
	if n != n || math.IsInf(n, 0) {
		return 0
	}
	return float64(int32(int64(math.Trunc(math.Mod(n, 4294967296)))))
}

func isFinite(n float64) bool { return n == n && !math.IsInf(n, 0) }

// ptr returns a pointer to a value, for optional fields.
func ptr[T any](v T) *T { return &v }

// ternary is `cond ? a : b`, with both sides evaluated.
func ternary[T any](cond bool, a, b T) T {
	if cond {
		return a
	}
	return b
}

// orUndef returns v, or nil if it's the zero value, for optional attributes.
func orUndef(s string) any {
	if s == "" {
		return nil
	}
	return s
}
