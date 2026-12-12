package wire

// A small reflection-based JSON codec that mirrors encoding/json semantics for
// the subset pogo payloads use. The js/wasm build uses it instead of
// encoding/json (which roughly doubles TinyGo bundles). It has no build tag so
// native tests can diff it against encoding/json byte for byte.
//
// Supported: struct tags (name, omitempty, omitzero, string), embedded struct
// promotion, []byte as base64, full-precision int64/uint64, MarshalJSON /
// UnmarshalJSON and MarshalText / UnmarshalText, string/int/TextMarshaler map
// keys (sorted on output), null zeroing pointers/slices/maps/interfaces, and
// type-mismatch errors. Not supported: Decoder/Encoder streaming, UseNumber,
// DisallowUnknownFields, HTML-escaping inside MarshalJSON output.

import (
	"encoding"
	"errors"
	"math"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unicode/utf16"
	"unicode/utf8"
)

// Duck-typed so the wasm build never imports encoding/json.
type jsonMarshaler interface {
	MarshalJSON() ([]byte, error)
}

type jsonUnmarshaler interface {
	UnmarshalJSON([]byte) error
}

type zeroer interface {
	IsZero() bool
}

// ---------------------------------------------------------------------------
// Struct field metadata

type fieldInfo struct {
	name      string
	index     []int
	omitEmpty bool
	omitZero  bool
	quoted    bool // `json:",string"`
}

var (
	fieldCacheMu sync.Mutex
	fieldCache   = map[reflect.Type][]fieldInfo{}
)

func cachedFields(t reflect.Type) []fieldInfo {
	fieldCacheMu.Lock()
	fs, ok := fieldCache[t]
	fieldCacheMu.Unlock()
	if ok {
		return fs
	}
	fs = typeFields(t)
	fieldCacheMu.Lock()
	fieldCache[t] = fs
	fieldCacheMu.Unlock()
	return fs
}

type candidate struct {
	fieldInfo
	depth  int
	tagged bool
}

// typeFields follows encoding/json's visibility rules: embedded structs
// without a json name are flattened, shallower fields win, and same-depth
// conflicts are resolved by tag or dropped.
func typeFields(t reflect.Type) []fieldInfo {
	var all []candidate
	visiting := map[reflect.Type]bool{}
	var walk func(t reflect.Type, index []int, depth int)
	walk = func(t reflect.Type, index []int, depth int) {
		if visiting[t] {
			return
		}
		visiting[t] = true
		defer delete(visiting, t)
		for i := range t.NumField() {
			sf := t.Field(i)
			tag := sf.Tag.Get("json")
			if tag == "-" {
				continue
			}
			name, opts, _ := strings.Cut(tag, ",")
			idx := append(append(make([]int, 0, len(index)+1), index...), i)
			if sf.Anonymous {
				ft := sf.Type
				if ft.Kind() == reflect.Pointer {
					ft = ft.Elem()
				}
				if !sf.IsExported() && ft.Kind() != reflect.Struct {
					continue
				}
				if name == "" && ft.Kind() == reflect.Struct {
					walk(ft, idx, depth+1)
					continue
				}
			} else if !sf.IsExported() {
				continue
			}
			c := candidate{depth: depth, tagged: name != ""}
			c.name = name
			if c.name == "" {
				c.name = sf.Name
			}
			c.index = idx
			for opts != "" {
				var opt string
				opt, opts, _ = strings.Cut(opts, ",")
				switch opt {
				case "omitempty":
					c.omitEmpty = true
				case "omitzero":
					c.omitZero = true
				case "string":
					ft := sf.Type
					if ft.Name() == "" && ft.Kind() == reflect.Pointer {
						ft = ft.Elem()
					}
					switch ft.Kind() {
					case reflect.Bool, reflect.String,
						reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
						reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr,
						reflect.Float32, reflect.Float64:
						c.quoted = true
					}
				}
			}
			all = append(all, c)
		}
	}
	walk(t, nil, 0)

	out := make([]fieldInfo, 0, len(all))
	for i, c := range all {
		dominant, ok := true, true
		for j, o := range all {
			if i == j || o.name != c.name {
				continue
			}
			switch {
			case o.depth < c.depth:
				dominant = false
			case o.depth == c.depth:
				if o.tagged == c.tagged {
					ok = false // ambiguous: encoding/json drops both
				} else if o.tagged {
					dominant = false
				}
			}
		}
		if dominant && ok {
			out = append(out, c.fieldInfo)
		}
	}
	return out
}

// ---------------------------------------------------------------------------
// Encoding

func encode(v any) ([]byte, error) {
	e := encoder{buf: make([]byte, 0, 128)}
	if err := e.value(reflect.ValueOf(v), false); err != nil {
		return nil, err
	}
	return e.buf, nil
}

type encoder struct {
	buf []byte
}

func asMarshaler(rv reflect.Value) (jsonMarshaler, encoding.TextMarshaler) {
	if rv.CanInterface() {
		iv := rv.Interface()
		if m, ok := iv.(jsonMarshaler); ok {
			return m, nil
		}
		if tm, ok := iv.(encoding.TextMarshaler); ok {
			return nil, tm
		}
	}
	if rv.Kind() != reflect.Pointer && rv.CanAddr() && rv.Addr().CanInterface() {
		iv := rv.Addr().Interface()
		if m, ok := iv.(jsonMarshaler); ok {
			return m, nil
		}
		if tm, ok := iv.(encoding.TextMarshaler); ok {
			return nil, tm
		}
	}
	return nil, nil
}

func (e *encoder) value(rv reflect.Value, quoted bool) error {
	if !rv.IsValid() {
		e.buf = append(e.buf, "null"...)
		return nil
	}
	k := rv.Kind()
	if (k == reflect.Pointer || k == reflect.Interface) && rv.IsNil() {
		e.buf = append(e.buf, "null"...)
		return nil
	}
	if m, tm := asMarshaler(rv); m != nil {
		b, err := m.MarshalJSON()
		if err != nil {
			return err
		}
		if !validJSON(b) {
			return errors.New("wire: MarshalJSON for type " + rv.Type().String() + " returned invalid JSON")
		}
		e.buf = appendCompact(e.buf, b)
		return nil
	} else if tm != nil {
		b, err := tm.MarshalText()
		if err != nil {
			return err
		}
		e.buf = appendString(e.buf, string(b))
		return nil
	}

	switch k {
	case reflect.Bool:
		e.quote(quoted)
		e.buf = strconv.AppendBool(e.buf, rv.Bool())
		e.quote(quoted)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		e.quote(quoted)
		e.buf = strconv.AppendInt(e.buf, rv.Int(), 10)
		e.quote(quoted)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		e.quote(quoted)
		e.buf = strconv.AppendUint(e.buf, rv.Uint(), 10)
		e.quote(quoted)
	case reflect.Float32, reflect.Float64:
		bits := 64
		if k == reflect.Float32 {
			bits = 32
		}
		e.quote(quoted)
		if err := e.float(rv.Float(), bits); err != nil {
			return err
		}
		e.quote(quoted)
	case reflect.String:
		if quoted {
			e.buf = appendString(e.buf, string(appendString(nil, rv.String())))
		} else {
			e.buf = appendString(e.buf, rv.String())
		}
	case reflect.Pointer, reflect.Interface:
		return e.value(rv.Elem(), quoted)
	case reflect.Slice:
		if rv.IsNil() {
			e.buf = append(e.buf, "null"...)
			return nil
		}
		if rv.Type().Elem().Kind() == reflect.Uint8 {
			e.buf = append(e.buf, '"')
			e.buf = appendBase64(e.buf, rv.Bytes())
			e.buf = append(e.buf, '"')
			return nil
		}
		return e.array(rv)
	case reflect.Array:
		return e.array(rv)
	case reflect.Map:
		return e.mapValue(rv)
	case reflect.Struct:
		return e.structValue(rv)
	default:
		return errors.New("wire: unsupported type " + rv.Type().String())
	}
	return nil
}

func (e *encoder) quote(on bool) {
	if on {
		e.buf = append(e.buf, '"')
	}
}

// float matches encoding/json's formatting (ES6 number-to-string).
func (e *encoder) float(f float64, bits int) error {
	if math.IsInf(f, 0) || math.IsNaN(f) {
		return errors.New("wire: unsupported value " + strconv.FormatFloat(f, 'g', -1, bits))
	}
	format := byte('f')
	if abs := math.Abs(f); abs != 0 {
		if bits == 64 && (abs < 1e-6 || abs >= 1e21) || bits == 32 && (float32(abs) < 1e-6 || float32(abs) >= 1e21) {
			format = 'e'
		}
	}
	e.buf = strconv.AppendFloat(e.buf, f, format, -1, bits)
	if format == 'e' {
		// clean up e-09 to e-9
		n := len(e.buf)
		if n >= 4 && e.buf[n-4] == 'e' && e.buf[n-3] == '-' && e.buf[n-2] == '0' {
			e.buf[n-2] = e.buf[n-1]
			e.buf = e.buf[:n-1]
		}
	}
	return nil
}

func (e *encoder) array(rv reflect.Value) error {
	e.buf = append(e.buf, '[')
	for i := range rv.Len() {
		if i > 0 {
			e.buf = append(e.buf, ',')
		}
		if err := e.value(rv.Index(i), false); err != nil {
			return err
		}
	}
	e.buf = append(e.buf, ']')
	return nil
}

func (e *encoder) mapValue(rv reflect.Value) error {
	if rv.IsNil() {
		e.buf = append(e.buf, "null"...)
		return nil
	}
	type kv struct {
		key string
		val reflect.Value
	}
	entries := make([]kv, 0, rv.Len())
	iter := rv.MapRange()
	for iter.Next() {
		key, err := mapKeyString(iter.Key())
		if err != nil {
			return err
		}
		entries = append(entries, kv{key, iter.Value()})
	}
	// sort.Slice rather than slices.SortFunc: it reuses one non-generic sort in TinyGo builds.
	sort.Slice(entries, func(i, j int) bool { return entries[i].key < entries[j].key })
	e.buf = append(e.buf, '{')
	for i, ent := range entries {
		if i > 0 {
			e.buf = append(e.buf, ',')
		}
		e.buf = appendString(e.buf, ent.key)
		e.buf = append(e.buf, ':')
		if err := e.value(ent.val, false); err != nil {
			return err
		}
	}
	e.buf = append(e.buf, '}')
	return nil
}

func mapKeyString(k reflect.Value) (string, error) {
	if k.Kind() == reflect.String {
		return k.String(), nil
	}
	if tm, ok := k.Interface().(encoding.TextMarshaler); ok {
		if k.Kind() == reflect.Pointer && k.IsNil() {
			return "", nil
		}
		b, err := tm.MarshalText()
		return string(b), err
	}
	switch k.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return strconv.FormatInt(k.Int(), 10), nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return strconv.FormatUint(k.Uint(), 10), nil
	}
	return "", errors.New("wire: unsupported map key type " + k.Type().String())
}

func (e *encoder) structValue(rv reflect.Value) error {
	e.buf = append(e.buf, '{')
	first := true
	for _, f := range cachedFields(rv.Type()) {
		fv, ok := fieldByIndex(rv, f.index, false)
		if !ok {
			continue
		}
		if f.omitEmpty && isEmptyValue(fv) {
			continue
		}
		if f.omitZero && isZeroValue(fv) {
			continue
		}
		if !first {
			e.buf = append(e.buf, ',')
		}
		first = false
		e.buf = appendString(e.buf, f.name)
		e.buf = append(e.buf, ':')
		if err := e.value(fv, f.quoted); err != nil {
			return err
		}
	}
	e.buf = append(e.buf, '}')
	return nil
}

// fieldByIndex walks an embedded field path. With alloc=false a nil embedded
// pointer means the field is absent; with alloc=true it gets allocated.
//
//go:noinline
func fieldByIndex(rv reflect.Value, index []int, alloc bool) (reflect.Value, bool) {
	for i, x := range index {
		if i > 0 && rv.Kind() == reflect.Pointer {
			if rv.IsNil() {
				if !alloc || !rv.CanSet() {
					return reflect.Value{}, false
				}
				rv.Set(reflect.New(rv.Type().Elem()))
			}
			rv = rv.Elem()
		}
		rv = rv.Field(x)
	}
	return rv, true
}

func isEmptyValue(v reflect.Value) bool {
	switch v.Kind() {
	case reflect.Array, reflect.Map, reflect.Slice, reflect.String:
		return v.Len() == 0
	case reflect.Bool:
		return !v.Bool()
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return v.Int() == 0
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return v.Uint() == 0
	case reflect.Float32, reflect.Float64:
		return v.Float() == 0
	case reflect.Interface, reflect.Pointer:
		return v.IsNil()
	}
	return false
}

func isZeroValue(v reflect.Value) bool {
	if (v.Kind() == reflect.Pointer || v.Kind() == reflect.Interface) && v.IsNil() {
		return true
	}
	if v.CanInterface() {
		if z, ok := v.Interface().(zeroer); ok {
			return z.IsZero()
		}
	}
	return v.IsZero()
}

const hexDigits = "0123456789abcdef"

// appendString matches encoding/json's default escaping (including HTML-safe
// \u003c, \u003e, \u0026 and U+2028/U+2029).
func appendString(dst []byte, s string) []byte {
	dst = append(dst, '"')
	start := 0
	for i := 0; i < len(s); {
		if b := s[i]; b < utf8.RuneSelf {
			if b >= 0x20 && b != '"' && b != '\\' && b != '<' && b != '>' && b != '&' {
				i++
				continue
			}
			dst = append(dst, s[start:i]...)
			switch b {
			case '\\', '"':
				dst = append(dst, '\\', b)
			case '\b':
				dst = append(dst, '\\', 'b')
			case '\f':
				dst = append(dst, '\\', 'f')
			case '\n':
				dst = append(dst, '\\', 'n')
			case '\r':
				dst = append(dst, '\\', 'r')
			case '\t':
				dst = append(dst, '\\', 't')
			default:
				dst = append(dst, '\\', 'u', '0', '0', hexDigits[b>>4], hexDigits[b&0xF])
			}
			i++
			start = i
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && size == 1 {
			dst = append(dst, s[start:i]...)
			dst = append(dst, "\ufffd"...) // raw U+FFFD, like encoding/json
			i += size
			start = i
			continue
		}
		if r == '\u2028' || r == '\u2029' {
			dst = append(dst, s[start:i]...)
			dst = append(dst, '\\', 'u', '2', '0', '2', hexDigits[r&0xF])
			i += size
			start = i
			continue
		}
		i += size
	}
	dst = append(dst, s[start:]...)
	return append(dst, '"')
}

// appendCompact strips insignificant whitespace from already-valid JSON.
func appendCompact(dst, src []byte) []byte {
	inStr, esc := false, false
	for _, c := range src {
		if inStr {
			dst = append(dst, c)
			switch {
			case esc:
				esc = false
			case c == '\\':
				esc = true
			case c == '"':
				inStr = false
			}
			continue
		}
		switch c {
		case ' ', '\t', '\n', '\r':
			continue
		case '"':
			inStr = true
		}
		dst = append(dst, c)
	}
	return dst
}

func validJSON(b []byte) bool {
	d := decoder{data: b}
	if d.skipValue() != nil {
		return false
	}
	d.skipWS()
	return d.pos == len(d.data)
}

// ---------------------------------------------------------------------------
// base64 (std encoding, padded), hand-rolled to keep encoding/base64 out of
// the wasm bundle.

const b64Alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"

func appendBase64(dst, src []byte) []byte {
	for len(src) >= 3 {
		v := uint(src[0])<<16 | uint(src[1])<<8 | uint(src[2])
		dst = append(dst, b64Alphabet[v>>18&63], b64Alphabet[v>>12&63], b64Alphabet[v>>6&63], b64Alphabet[v&63])
		src = src[3:]
	}
	switch len(src) {
	case 1:
		v := uint(src[0]) << 16
		dst = append(dst, b64Alphabet[v>>18&63], b64Alphabet[v>>12&63], '=', '=')
	case 2:
		v := uint(src[0])<<16 | uint(src[1])<<8
		dst = append(dst, b64Alphabet[v>>18&63], b64Alphabet[v>>12&63], b64Alphabet[v>>6&63], '=')
	}
	return dst
}

var errBase64 = errors.New("wire: illegal base64 data")

func decodeBase64(s string) ([]byte, error) {
	out := make([]byte, 0, len(s)*3/4)
	var acc uint
	n, pad := 0, 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		var v uint
		switch {
		case c == '\r' || c == '\n':
			continue
		case c == '=':
			pad++
			continue
		case pad > 0:
			return nil, errBase64
		case c >= 'A' && c <= 'Z':
			v = uint(c - 'A')
		case c >= 'a' && c <= 'z':
			v = uint(c-'a') + 26
		case c >= '0' && c <= '9':
			v = uint(c-'0') + 52
		case c == '+':
			v = 62
		case c == '/':
			v = 63
		default:
			return nil, errBase64
		}
		acc = acc<<6 | v
		if n++; n == 4 {
			out = append(out, byte(acc>>16), byte(acc>>8), byte(acc))
			acc, n = 0, 0
		}
	}
	switch {
	case n == 0 && pad == 0:
	case n == 2 && pad == 2:
		out = append(out, byte(acc>>4))
	case n == 3 && pad == 1:
		out = append(out, byte(acc>>10), byte(acc>>2))
	default:
		return nil, errBase64
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// Decoding

// typeError mirrors encoding/json.UnmarshalTypeError. Unexported because
// native builds return encoding/json's own error types.
type typeError struct {
	value string // JSON value description: "string", "number 1.5", "object", ...
	typ   string // Go type
	field string // Struct.field, if known
}

func (e *typeError) Error() string {
	if e.field != "" {
		return "wire: cannot unmarshal " + e.value + " into Go struct field " + e.field + " of type " + e.typ
	}
	return "wire: cannot unmarshal " + e.value + " into Go value of type " + e.typ
}

type syntaxError struct {
	msg    string
	offset int
}

func (e *syntaxError) Error() string {
	return "wire: " + e.msg + " at offset " + strconv.Itoa(e.offset)
}

func decode(data []byte, dst any) error {
	rv := reflect.ValueOf(dst)
	if rv.Kind() != reflect.Pointer || rv.IsNil() {
		return errors.New("wire: Unmarshal target must be a non-nil pointer")
	}
	// Validate first (like encoding/json) so syntax errors never leave dst
	// half-populated.
	d := decoder{data: data}
	if err := d.skipValue(); err != nil {
		return err
	}
	d.skipWS()
	if d.pos != len(data) {
		return d.syntaxErr("invalid character " + quoteChar(data[d.pos]) + " after top-level value")
	}
	d.pos = 0
	return d.value(rv.Elem())
}

type decoder struct {
	data  []byte
	pos   int
	depth int
}

func (d *decoder) syntaxErr(msg string) error {
	return &syntaxError{msg: msg, offset: d.pos}
}

func quoteChar(c byte) string {
	if c == '\'' {
		return `'\''`
	}
	if c == '"' {
		return `'"'`
	}
	s := strconv.Quote(string(rune(c)))
	return "'" + s[1:len(s)-1] + "'"
}

func (d *decoder) skipWS() {
	for d.pos < len(d.data) {
		switch d.data[d.pos] {
		case ' ', '\t', '\n', '\r':
			d.pos++
		default:
			return
		}
	}
}

// peek returns the next non-whitespace byte without consuming it.
func (d *decoder) peek() (byte, error) {
	d.skipWS()
	if d.pos >= len(d.data) {
		return 0, d.syntaxErr("unexpected end of JSON input")
	}
	return d.data[d.pos], nil
}

func (d *decoder) expect(c byte) error {
	got, err := d.peek()
	if err != nil {
		return err
	}
	if got != c {
		return d.syntaxErr("invalid character " + quoteChar(got) + ", expected " + quoteChar(c))
	}
	d.pos++
	return nil
}

func (d *decoder) literal(lit string) error {
	if len(d.data)-d.pos < len(lit) || string(d.data[d.pos:d.pos+len(lit)]) != lit {
		return d.syntaxErr("invalid literal, expected " + lit)
	}
	d.pos += len(lit)
	return nil
}

// skipValue consumes one JSON value, validating its syntax and nesting depth.
// It is iterative (open containers live on an explicit stack) so validation
// never recurses, however deep the input.
func (d *decoder) skipValue() error {
	var buf [32]byte
	open := buf[:0] // closing delimiters of the containers we are inside
	for {
		c, err := d.peek()
		if err != nil {
			return err
		}
		switch c {
		case '{', '[':
			if len(open) >= maxDepth {
				return d.syntaxErr("exceeded max depth")
			}
			end := byte('}')
			if c == '[' {
				end = ']'
			}
			empty, err := d.openList(end)
			if err != nil {
				return err
			}
			if !empty {
				open = append(open, end)
				if end == '}' {
					if err := d.skipKey(); err != nil {
						return err
					}
				}
				continue // parse the first member
			}
		case '"':
			if _, err := d.readString(); err != nil {
				return err
			}
		case 't':
			err = d.literal("true")
		case 'f':
			err = d.literal("false")
		case 'n':
			err = d.literal("null")
		default:
			_, err = d.readNumber()
		}
		if err != nil {
			return err
		}
		// A value just ended: close finished containers, or move on to the
		// next member of the innermost one.
		for {
			if len(open) == 0 {
				return nil
			}
			end := open[len(open)-1]
			done, err := d.listNext(end)
			if err != nil {
				return err
			}
			if !done {
				if end == '}' {
					if err := d.skipKey(); err != nil {
						return err
					}
				}
				break
			}
			open = open[:len(open)-1]
		}
	}
}

// skipKey consumes `"key":` inside an object.
func (d *decoder) skipKey() error {
	c, err := d.peek()
	if err != nil {
		return err
	}
	if c != '"' {
		return d.syntaxErr("invalid character " + quoteChar(c) + " looking for beginning of object key string")
	}
	if _, err := d.readString(); err != nil {
		return err
	}
	return d.expect(':')
}

// listNext consumes ',' (returns false) or the closing delimiter (returns true).
func (d *decoder) listNext(end byte) (bool, error) {
	c, err := d.peek()
	if err != nil {
		return false, err
	}
	switch c {
	case ',':
		d.pos++
		return false, nil
	case end:
		d.pos++
		return true, nil
	}
	return false, d.syntaxErr("invalid character " + quoteChar(c) + " after array element or object value")
}

func (d *decoder) readNumber() (string, error) {
	start := d.pos
	data := d.data
	i := d.pos
	digits := func() int {
		n := 0
		for i < len(data) && data[i] >= '0' && data[i] <= '9' {
			i++
			n++
		}
		return n
	}
	if i < len(data) && data[i] == '-' {
		i++
	}
	if i < len(data) && data[i] == '0' {
		i++
	} else if digits() == 0 {
		d.pos = i
		if i < len(data) {
			return "", d.syntaxErr("invalid character " + quoteChar(data[i]) + " looking for beginning of value")
		}
		return "", d.syntaxErr("unexpected end of JSON input")
	}
	if i < len(data) && data[i] == '.' {
		i++
		if digits() == 0 {
			d.pos = i
			return "", d.syntaxErr("invalid number: expected digit after decimal point")
		}
	}
	if i < len(data) && (data[i] == 'e' || data[i] == 'E') {
		i++
		if i < len(data) && (data[i] == '+' || data[i] == '-') {
			i++
		}
		if digits() == 0 {
			d.pos = i
			return "", d.syntaxErr("invalid number: expected digit in exponent")
		}
	}
	d.pos = i
	return string(data[start:i]), nil
}

func (d *decoder) readString() (string, error) {
	d.pos++ // opening quote
	start := d.pos
	// Fast path: no escapes, ASCII or valid UTF-8.
	for i := start; i < len(d.data); i++ {
		c := d.data[i]
		if c == '"' {
			s := d.data[start:i]
			if utf8.Valid(s) {
				d.pos = i + 1
				return string(s), nil
			}
			break
		}
		if c == '\\' || c < 0x20 {
			break
		}
	}
	var sb []byte
	for d.pos < len(d.data) {
		c := d.data[d.pos]
		switch {
		case c == '"':
			d.pos++
			return string(sb), nil
		case c < 0x20:
			return "", d.syntaxErr("invalid control character in string literal")
		case c == '\\':
			d.pos++
			if d.pos >= len(d.data) {
				return "", d.syntaxErr("unexpected end of JSON input")
			}
			esc := d.data[d.pos]
			d.pos++
			switch esc {
			case '"', '\\', '/':
				sb = append(sb, esc)
			case 'b':
				sb = append(sb, '\b')
			case 'f':
				sb = append(sb, '\f')
			case 'n':
				sb = append(sb, '\n')
			case 'r':
				sb = append(sb, '\r')
			case 't':
				sb = append(sb, '\t')
			case 'u':
				r, ok := d.hex4()
				if !ok {
					return "", d.syntaxErr("invalid \\u escape in string literal")
				}
				if utf16.IsSurrogate(r) {
					r2 := rune(-1)
					save := d.pos
					if d.pos+1 < len(d.data) && d.data[d.pos] == '\\' && d.data[d.pos+1] == 'u' {
						d.pos += 2
						if v, ok := d.hex4(); ok {
							r2 = v
						}
					}
					if dec := utf16.DecodeRune(r, r2); dec != utf8.RuneError {
						r = dec
					} else {
						d.pos = save
						r = utf8.RuneError
					}
				}
				sb = utf8.AppendRune(sb, r)
			default:
				return "", d.syntaxErr("invalid escape character " + quoteChar(esc) + " in string literal")
			}
		case c < utf8.RuneSelf:
			sb = append(sb, c)
			d.pos++
		default:
			r, size := utf8.DecodeRune(d.data[d.pos:])
			d.pos += size
			sb = utf8.AppendRune(sb, r) // invalid bytes become U+FFFD
		}
	}
	return "", d.syntaxErr("unexpected end of JSON input")
}

func (d *decoder) hex4() (rune, bool) {
	if d.pos+4 > len(d.data) {
		return 0, false
	}
	var r rune
	for _, c := range d.data[d.pos : d.pos+4] {
		switch {
		case c >= '0' && c <= '9':
			c -= '0'
		case c >= 'a' && c <= 'f':
			c = c - 'a' + 10
		case c >= 'A' && c <= 'F':
			c = c - 'A' + 10
		default:
			return 0, false
		}
		r = r<<4 | rune(c)
	}
	d.pos += 4
	return r, true
}

// indirect walks pointers (allocating nil ones) until it reaches a non-pointer
// value or a type implementing UnmarshalJSON / UnmarshalText.
func indirect(rv reflect.Value) (reflect.Value, jsonUnmarshaler, encoding.TextUnmarshaler) {
	// Start from the address of named values so pointer-receiver methods are found.
	if rv.Kind() != reflect.Pointer && rv.Type().Name() != "" && rv.CanAddr() {
		rv = rv.Addr()
	}
	for {
		if rv.Kind() == reflect.Interface && !rv.IsNil() {
			if e := rv.Elem(); e.Kind() == reflect.Pointer && !e.IsNil() {
				rv = e
				continue
			}
		}
		if rv.Kind() != reflect.Pointer {
			return rv, nil, nil
		}
		if rv.IsNil() {
			rv.Set(reflect.New(rv.Type().Elem()))
		}
		if rv.CanInterface() {
			iv := rv.Interface()
			if u, ok := iv.(jsonUnmarshaler); ok {
				return reflect.Value{}, u, nil
			}
			if tu, ok := iv.(encoding.TextUnmarshaler); ok {
				return reflect.Value{}, nil, tu
			}
		}
		rv = rv.Elem()
	}
}

func typeErr(value string, rv reflect.Value) error {
	return &typeError{value: value, typ: rv.Type().String()}
}

// The decode functions below recurse once per nesting level, so their stack
// frames bound how deep a payload can go. TinyGo's wasm stack is 64KB and LLVM
// happily inlines every helper into value, so value stays a thin dispatcher and
// the non-recursive branches are kept out of line with //go:noinline.

func (d *decoder) value(rv reflect.Value) error {
	c, err := d.peek()
	if err != nil {
		return err
	}
	rv, done, err := d.prepare(rv, c)
	if done {
		return err
	}
	switch c {
	case '{':
		return d.object(rv)
	case '[':
		return d.array(rv)
	}
	return d.scalar(rv, c)
}

// prepare handles null, walks/allocates pointers and dispatches to custom
// unmarshalers. done reports that the value was fully consumed.
//
//go:noinline
func (d *decoder) prepare(rv reflect.Value, c byte) (_ reflect.Value, done bool, _ error) {
	if c == 'n' {
		if err := d.literal("null"); err != nil {
			return rv, true, err
		}
		return rv, true, storeNull(rv)
	}
	start := d.pos
	rv, u, tu := indirect(rv)
	if u != nil {
		if err := d.skipValue(); err != nil {
			return rv, true, err
		}
		return rv, true, u.UnmarshalJSON(d.data[start:d.pos])
	}
	if tu != nil {
		if c != '"' {
			if err := d.skipValue(); err != nil {
				return rv, true, err
			}
			return rv, true, &typeError{value: jsonKind(c), typ: reflect.TypeOf(tu).Elem().String()}
		}
		s, err := d.readString()
		if err != nil {
			return rv, true, err
		}
		return rv, true, tu.UnmarshalText([]byte(s))
	}
	return rv, false, nil
}

// scalar decodes a string, bool or number literal into rv.
//
//go:noinline
func (d *decoder) scalar(rv reflect.Value, c byte) error {
	switch c {
	case '"':
		s, err := d.readString()
		if err != nil {
			return err
		}
		return storeString(rv, s)
	case 't', 'f':
		b := c == 't'
		lit := "false"
		if b {
			lit = "true"
		}
		if err := d.literal(lit); err != nil {
			return err
		}
		switch {
		case rv.Kind() == reflect.Bool:
			rv.SetBool(b)
		case rv.Kind() == reflect.Interface && rv.NumMethod() == 0:
			rv.Set(reflect.ValueOf(b))
		default:
			return typeErr("bool", rv)
		}
		return nil
	default:
		s, err := d.readNumber()
		if err != nil {
			return err
		}
		return storeNumber(rv, s)
	}
}

func jsonKind(c byte) string {
	switch c {
	case '{':
		return "object"
	case '[':
		return "array"
	case '"':
		return "string"
	case 't', 'f':
		return "bool"
	case 'n':
		return "null"
	}
	return "number"
}

func storeNull(rv reflect.Value) error {
	// Non-pointer Unmarshalers (e.g. RawMessage, time.Time) receive the literal,
	// matching encoding/json.
	if rv.Kind() != reflect.Pointer && rv.CanAddr() && rv.Addr().CanInterface() {
		if u, ok := rv.Addr().Interface().(jsonUnmarshaler); ok {
			return u.UnmarshalJSON([]byte("null"))
		}
	}
	switch rv.Kind() {
	case reflect.Pointer, reflect.Map, reflect.Slice, reflect.Interface:
		rv.Set(reflect.Zero(rv.Type()))
	}
	return nil
}

func storeString(rv reflect.Value, s string) error {
	switch rv.Kind() {
	case reflect.String:
		rv.SetString(s)
		return nil
	case reflect.Slice:
		if rv.Type().Elem().Kind() == reflect.Uint8 {
			b, err := decodeBase64(s)
			if err != nil {
				return err
			}
			rv.SetBytes(b)
			return nil
		}
	case reflect.Interface:
		if rv.NumMethod() == 0 {
			rv.Set(reflect.ValueOf(s))
			return nil
		}
	}
	return typeErr("string", rv)
}

func storeNumber(rv reflect.Value, s string) error {
	switch rv.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		n, err := strconv.ParseInt(s, 10, rv.Type().Bits())
		if err != nil {
			return typeErr("number "+s, rv)
		}
		rv.SetInt(n)
		return nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		n, err := strconv.ParseUint(s, 10, rv.Type().Bits())
		if err != nil {
			return typeErr("number "+s, rv)
		}
		rv.SetUint(n)
		return nil
	case reflect.Float32, reflect.Float64:
		f, err := strconv.ParseFloat(s, rv.Type().Bits())
		if err != nil {
			return typeErr("number "+s, rv)
		}
		rv.SetFloat(f)
		return nil
	case reflect.Interface:
		if rv.NumMethod() == 0 {
			f, err := strconv.ParseFloat(s, 64)
			if err != nil {
				return typeErr("number "+s, rv)
			}
			rv.Set(reflect.ValueOf(f))
			return nil
		}
	}
	return typeErr("number", rv)
}

func (d *decoder) object(rv reflect.Value) error {
	switch rv.Kind() {
	case reflect.Struct:
		return d.structObject(rv)
	case reflect.Map:
		return d.mapObject(rv)
	case reflect.Interface:
		if rv.NumMethod() == 0 {
			v, err := d.anyValue()
			if err != nil {
				return err
			}
			rv.Set(reflect.ValueOf(v))
			return nil
		}
	}
	if err := d.skipValue(); err != nil {
		return err
	}
	return typeErr("object", rv)
}

// openList consumes the opening '{' or '[' and reports whether the list is
// immediately closed by end. Object and array decoders loop with openList,
// objectKey and listNext rather than a callback so each nesting level costs a
// single stack frame.
func (d *decoder) openList(end byte) (bool, error) {
	d.pos++
	c, err := d.peek()
	if err != nil {
		return false, err
	}
	if c == end {
		d.pos++
		return true, nil
	}
	return false, nil
}

// objectKey reads `"key":`, leaving the decoder at the member value.
//
//go:noinline
func (d *decoder) objectKey() (string, error) {
	if _, err := d.peek(); err != nil {
		return "", err
	}
	key, err := d.readString()
	if err != nil {
		return "", err
	}
	return key, d.expect(':')
}

//go:noinline
func (d *decoder) structObject(rv reflect.Value) error {
	fields := cachedFields(rv.Type())
	empty, err := d.openList('}')
	if err != nil || empty {
		return err
	}
	for {
		key, err := d.objectKey()
		if err != nil {
			return err
		}
		f := lookupField(fields, key)
		if f == nil {
			err = d.skipValue()
		} else {
			err = d.field(rv, f)
		}
		if err != nil {
			return err
		}
		if done, err := d.listNext('}'); err != nil || done {
			return err
		}
	}
}

func lookupField(fields []fieldInfo, key string) *fieldInfo {
	for i := range fields {
		if fields[i].name == key {
			return &fields[i]
		}
	}
	for i := range fields {
		if strings.EqualFold(fields[i].name, key) {
			return &fields[i]
		}
	}
	return nil
}

func (d *decoder) field(rv reflect.Value, f *fieldInfo) error {
	fv, ok := fieldByIndex(rv, f.index, true)
	if !ok {
		return errors.New("wire: cannot set embedded pointer to unexported struct for field " + f.name)
	}
	var err error
	if f.quoted {
		err = d.quotedValue(fv)
	} else {
		err = d.value(fv)
	}
	if err != nil {
		annotateField(err, rv, f)
	}
	return err
}

//go:noinline
func annotateField(err error, rv reflect.Value, f *fieldInfo) {
	var te *typeError
	if errors.As(err, &te) && te.field == "" {
		te.field = rv.Type().Name() + "." + f.name
	}
}

// quotedValue decodes a `json:",string"` field: the scalar is wrapped in a
// JSON string ("42", "true", "\"text\"").
//
//go:noinline
func (d *decoder) quotedValue(rv reflect.Value) error {
	c, err := d.peek()
	if err != nil {
		return err
	}
	if c == 'n' {
		return d.value(rv)
	}
	if c != '"' {
		if err := d.skipValue(); err != nil {
			return err
		}
		return &typeError{value: jsonKind(c) + " (,string expects a quoted value)", typ: rv.Type().String()}
	}
	s, err := d.readString()
	if err != nil {
		return err
	}
	inner := decoder{data: []byte(s)}
	bad := &typeError{value: "string " + strconv.Quote(s) + " (invalid ,string value)", typ: rv.Type().String()}
	if ic, err := inner.peek(); err != nil || ic == '{' || ic == '[' {
		return bad
	}
	if err := inner.skipValue(); err != nil {
		return bad
	}
	inner.skipWS()
	if inner.pos != len(inner.data) {
		return bad
	}
	inner.pos = 0
	return inner.value(rv)
}

//go:noinline
func (d *decoder) mapObject(rv reflect.Value) error {
	t := rv.Type()
	kt := t.Key()
	switch kt.Kind() {
	case reflect.String,
		reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
	default:
		if _, ok := reflect.New(kt).Interface().(encoding.TextUnmarshaler); !ok {
			if err := d.skipValue(); err != nil {
				return err
			}
			return typeErr("object", rv)
		}
	}
	if rv.IsNil() {
		rv.Set(reflect.MakeMap(t))
	}
	et := t.Elem()
	empty, err := d.openList('}')
	if err != nil || empty {
		return err
	}
	for {
		key, err := d.objectKey()
		if err != nil {
			return err
		}
		ev := reflect.New(et).Elem()
		if err := d.value(ev); err != nil {
			return err
		}
		kv, err := mapKey(kt, key)
		if err != nil {
			return err
		}
		rv.SetMapIndex(kv, ev)
		if done, err := d.listNext('}'); err != nil || done {
			return err
		}
	}
}

// mapKey converts an object key to kt. Precedence follows encoding/json:
// TextUnmarshaler, string, integers.
//
//go:noinline
func mapKey(kt reflect.Type, key string) (reflect.Value, error) {
	kp := reflect.New(kt)
	kv := kp.Elem()
	if tu, ok := kp.Interface().(encoding.TextUnmarshaler); ok {
		if err := tu.UnmarshalText([]byte(key)); err != nil {
			return kv, err
		}
		return kv, nil
	}
	switch kt.Kind() {
	case reflect.String:
		kv.SetString(key)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		n, err := strconv.ParseInt(key, 10, kt.Bits())
		if err != nil {
			return kv, &typeError{value: "number " + key, typ: kt.String()}
		}
		kv.SetInt(n)
	default:
		n, err := strconv.ParseUint(key, 10, kt.Bits())
		if err != nil {
			return kv, &typeError{value: "number " + key, typ: kt.String()}
		}
		kv.SetUint(n)
	}
	return kv, nil
}

//go:noinline
func (d *decoder) array(rv reflect.Value) error {
	switch rv.Kind() {
	case reflect.Slice:
		return d.sliceArray(rv)
	case reflect.Array:
		return d.fixedArray(rv)
	case reflect.Interface:
		if rv.NumMethod() == 0 {
			v, err := d.anyValue()
			if err != nil {
				return err
			}
			rv.Set(reflect.ValueOf(v))
			return nil
		}
	}
	if err := d.skipValue(); err != nil {
		return err
	}
	return typeErr("array", rv)
}

//go:noinline
func (d *decoder) sliceArray(rv reflect.Value) error {
	slice := reflect.MakeSlice(rv.Type(), 0, 0)
	zero := reflect.Zero(rv.Type().Elem())
	empty, err := d.openList(']')
	if err != nil {
		return err
	}
	for i := 0; !empty; i++ {
		slice = reflect.Append(slice, zero)
		if err := d.value(slice.Index(i)); err != nil {
			return err
		}
		if empty, err = d.listNext(']'); err != nil {
			return err
		}
	}
	rv.Set(slice)
	return nil
}

//go:noinline
func (d *decoder) fixedArray(rv reflect.Value) error {
	n := rv.Len()
	count := 0
	empty, err := d.openList(']')
	if err != nil {
		return err
	}
	for ; !empty; count++ {
		if count >= n {
			err = d.skipValue()
		} else {
			err = d.value(rv.Index(count))
		}
		if err != nil {
			return err
		}
		if empty, err = d.listNext(']'); err != nil {
			return err
		}
	}
	for i := count; i < n; i++ {
		rv.Index(i).Set(reflect.Zero(rv.Type().Elem()))
	}
	return nil
}

// anyValue decodes into the same dynamic types encoding/json uses for any:
// map[string]any, []any, string, float64, bool, nil.
func (d *decoder) anyValue() (any, error) {
	c, err := d.peek()
	if err != nil {
		return nil, err
	}
	switch c {
	case '{':
		return d.anyObject()
	case '[':
		return d.anyArray()
	}
	return d.anyScalar(c)
}

//go:noinline
func (d *decoder) anyObject() (any, error) {
	m := map[string]any{}
	empty, err := d.openList('}')
	if err != nil || empty {
		return m, err
	}
	for {
		key, err := d.objectKey()
		if err != nil {
			return m, err
		}
		v, err := d.anyValue()
		m[key] = v
		if err != nil {
			return m, err
		}
		if done, err := d.listNext('}'); err != nil || done {
			return m, err
		}
	}
}

//go:noinline
func (d *decoder) anyArray() (any, error) {
	arr := []any{}
	empty, err := d.openList(']')
	if err != nil {
		return arr, err
	}
	for !empty {
		v, err := d.anyValue()
		arr = append(arr, v)
		if err != nil {
			return arr, err
		}
		if empty, err = d.listNext(']'); err != nil {
			return arr, err
		}
	}
	return arr, nil
}

//go:noinline
func (d *decoder) anyScalar(c byte) (any, error) {
	switch c {
	case '"':
		return d.readString()
	case 't':
		return true, d.literal("true")
	case 'f':
		return false, d.literal("false")
	case 'n':
		return nil, d.literal("null")
	}
	s, err := d.readNumber()
	if err != nil {
		return nil, err
	}
	return strconv.ParseFloat(s, 64)
}
