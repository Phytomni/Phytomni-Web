package citation

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"math/big"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

const (
	// C3ReasonInvalidFormat reports schema, syntax, digest, count, or FK errors.
	C3ReasonInvalidFormat = "invalid_format"
	// C3ReasonIdentifierConflict reports duplicate or contradictory identities.
	C3ReasonIdentifierConflict = "identifier_conflict"

	c3MaxJSONDepth = 128
)

// C3Error is a typed validation error matching the claim-evidence/v2 taxonomy.
type C3Error struct {
	ReasonCode string
	FieldPath  string
	Message    string
}

func (e *C3Error) Error() string {
	return fmt.Sprintf("%s at %s: %s", e.ReasonCode, e.FieldPath, e.Message)
}

func newC3Error(reasonCode, fieldPath, format string, args ...any) error {
	return &C3Error{
		ReasonCode: reasonCode,
		FieldPath:  fieldPath,
		Message:    fmt.Sprintf(format, args...),
	}
}

type c3CanonicalObjectProvider interface {
	c3CanonicalObject() (map[string]any, error)
}

// DecodeStrictC3JSON parses raw UTF-8 JSON bytes into Go values while rejecting
// UTF-8 BOM, malformed UTF-8, lone UTF-16 surrogates, duplicate object keys
// (after unescaping), NaN/Infinity literals, overflowing floats, leading zeros,
// excessive nesting, and trailing tokens. Integer tokens decode to int64 (or
// *big.Int when outside int64 range); float tokens decode to float64.
func DecodeStrictC3JSON(raw []byte, rootPath string) (any, error) {
	if rootPath == "" {
		rootPath = "root"
	}
	if len(raw) >= 3 && raw[0] == 0xEF && raw[1] == 0xBB && raw[2] == 0xBF {
		return nil, newC3Error(C3ReasonInvalidFormat, rootPath, "UTF-8 BOM is forbidden")
	}
	if !utf8.Valid(raw) {
		return nil, newC3Error(C3ReasonInvalidFormat, rootPath, "input is not valid UTF-8")
	}
	p := &c3JSONParser{src: raw, rootPath: rootPath}
	p.skipWS()
	if p.pos >= len(p.src) {
		return nil, p.err("empty JSON input")
	}
	val, err := p.parseValue(0)
	if err != nil {
		return nil, err
	}
	p.skipWS()
	if p.pos != len(p.src) {
		return nil, p.err("unexpected trailing content at byte %d", p.pos)
	}
	return val, nil
}

type c3JSONParser struct {
	src      []byte
	pos      int
	rootPath string
}

func (p *c3JSONParser) err(format string, args ...any) error {
	return newC3Error(C3ReasonInvalidFormat, p.rootPath, format, args...)
}

func (p *c3JSONParser) skipWS() {
	for p.pos < len(p.src) {
		switch p.src[p.pos] {
		case ' ', '\t', '\r', '\n':
			p.pos++
		default:
			return
		}
	}
}

func (p *c3JSONParser) parseValue(depth int) (any, error) {
	if depth > c3MaxJSONDepth {
		return nil, p.err("JSON nesting exceeds %d", c3MaxJSONDepth)
	}
	p.skipWS()
	if p.pos >= len(p.src) {
		return nil, p.err("unexpected end of JSON input")
	}
	switch p.src[p.pos] {
	case '{':
		return p.parseObject(depth + 1)
	case '[':
		return p.parseArray(depth + 1)
	case '"':
		return p.parseString()
	case 't':
		return p.parseLiteral("true", true)
	case 'f':
		return p.parseLiteral("false", false)
	case 'n':
		return p.parseLiteral("null", nil)
	case '-', '0', '1', '2', '3', '4', '5', '6', '7', '8', '9':
		return p.parseNumber()
	default:
		return nil, p.err("invalid JSON token at byte %d", p.pos)
	}
}

func (p *c3JSONParser) parseLiteral(lit string, val any) (any, error) {
	if p.pos+len(lit) > len(p.src) || string(p.src[p.pos:p.pos+len(lit)]) != lit {
		return nil, p.err("invalid JSON literal at byte %d", p.pos)
	}
	p.pos += len(lit)
	return val, nil
}

func (p *c3JSONParser) parseObject(depth int) (map[string]any, error) {
	p.pos++ // skip '{'
	obj := make(map[string]any)
	p.skipWS()
	if p.pos < len(p.src) && p.src[p.pos] == '}' {
		p.pos++
		return obj, nil
	}
	for {
		p.skipWS()
		if p.pos >= len(p.src) || p.src[p.pos] != '"' {
			return nil, p.err("expected object key string at byte %d", p.pos)
		}
		key, err := p.parseString()
		if err != nil {
			return nil, err
		}
		if _, exists := obj[key]; exists {
			return nil, p.err("duplicate JSON object key %q", key)
		}
		p.skipWS()
		if p.pos >= len(p.src) || p.src[p.pos] != ':' {
			return nil, p.err("expected ':' after object key at byte %d", p.pos)
		}
		p.pos++
		val, err := p.parseValue(depth)
		if err != nil {
			return nil, err
		}
		obj[key] = val
		p.skipWS()
		if p.pos >= len(p.src) {
			return nil, p.err("unterminated JSON object")
		}
		if p.src[p.pos] == '}' {
			p.pos++
			return obj, nil
		}
		if p.src[p.pos] != ',' {
			return nil, p.err("expected ',' or '}' in object at byte %d", p.pos)
		}
		p.pos++
	}
}

func (p *c3JSONParser) parseArray(depth int) ([]any, error) {
	p.pos++ // skip '['
	arr := make([]any, 0)
	p.skipWS()
	if p.pos < len(p.src) && p.src[p.pos] == ']' {
		p.pos++
		return arr, nil
	}
	for {
		val, err := p.parseValue(depth)
		if err != nil {
			return nil, err
		}
		arr = append(arr, val)
		p.skipWS()
		if p.pos >= len(p.src) {
			return nil, p.err("unterminated JSON array")
		}
		if p.src[p.pos] == ']' {
			p.pos++
			return arr, nil
		}
		if p.src[p.pos] != ',' {
			return nil, p.err("expected ',' or ']' in array at byte %d", p.pos)
		}
		p.pos++
	}
}

func (p *c3JSONParser) parseString() (string, error) {
	p.pos++ // skip opening '"'
	var buf strings.Builder
	for p.pos < len(p.src) {
		b := p.src[p.pos]
		if b == '"' {
			p.pos++
			return buf.String(), nil
		}
		if b < 0x20 {
			return "", p.err("unescaped control character 0x%02x in string", b)
		}
		if b == '\\' {
			p.pos++
			if p.pos >= len(p.src) {
				return "", p.err("unterminated escape sequence")
			}
			esc := p.src[p.pos]
			p.pos++
			switch esc {
			case '"', '\\', '/':
				buf.WriteByte(esc)
			case 'b':
				buf.WriteByte('\b')
			case 'f':
				buf.WriteByte('\f')
			case 'n':
				buf.WriteByte('\n')
			case 'r':
				buf.WriteByte('\r')
			case 't':
				buf.WriteByte('\t')
			case 'u':
				r, err := p.parseUnicodeEscape()
				if err != nil {
					return "", err
				}
				buf.WriteRune(r)
			default:
				return "", p.err("invalid escape sequence \\%c", esc)
			}
			continue
		}
		if b < utf8.RuneSelf {
			buf.WriteByte(b)
			p.pos++
			continue
		}
		r, size := utf8.DecodeRune(p.src[p.pos:])
		if r == utf8.RuneError && size == 1 {
			return "", p.err("invalid UTF-8 sequence in string")
		}
		buf.WriteRune(r)
		p.pos += size
	}
	return "", p.err("unterminated JSON string")
}

func (p *c3JSONParser) parseHex4() (uint16, error) {
	if p.pos+4 > len(p.src) {
		return 0, p.err("truncated \\uXXXX escape")
	}
	var out [2]byte
	if _, err := hex.Decode(out[:], p.src[p.pos:p.pos+4]); err != nil {
		return 0, p.err("invalid hex in \\uXXXX escape")
	}
	p.pos += 4
	return uint16(out[0])<<8 | uint16(out[1]), nil
}

func (p *c3JSONParser) parseUnicodeEscape() (rune, error) {
	u1, err := p.parseHex4()
	if err != nil {
		return 0, err
	}
	r := rune(u1)
	if !utf16.IsSurrogate(r) {
		return r, nil
	}
	if r >= 0xDC00 {
		return 0, p.err("unpaired low surrogate \\u%04X", u1)
	}
	if p.pos+2 > len(p.src) || p.src[p.pos] != '\\' || p.src[p.pos+1] != 'u' {
		return 0, p.err("unpaired high surrogate \\u%04X", u1)
	}
	p.pos += 2
	u2, err := p.parseHex4()
	if err != nil {
		return 0, err
	}
	if u2 < 0xDC00 || u2 > 0xDFFF {
		return 0, p.err("invalid low surrogate \\u%04X after \\u%04X", u2, u1)
	}
	return utf16.DecodeRune(r, rune(u2)), nil
}

func (p *c3JSONParser) parseNumber() (any, error) {
	start := p.pos
	if p.src[p.pos] == '-' {
		p.pos++
		if p.pos >= len(p.src) {
			return nil, p.err("invalid number at byte %d", start)
		}
	}
	if p.src[p.pos] == '0' {
		p.pos++
		if p.pos < len(p.src) && p.src[p.pos] >= '0' && p.src[p.pos] <= '9' {
			return nil, p.err("leading zero in number at byte %d", start)
		}
	} else if p.src[p.pos] >= '1' && p.src[p.pos] <= '9' {
		for p.pos < len(p.src) && p.src[p.pos] >= '0' && p.src[p.pos] <= '9' {
			p.pos++
		}
	} else {
		return nil, p.err("invalid number at byte %d", start)
	}

	isFloat := false
	if p.pos < len(p.src) && p.src[p.pos] == '.' {
		isFloat = true
		p.pos++
		if p.pos >= len(p.src) || p.src[p.pos] < '0' || p.src[p.pos] > '9' {
			return nil, p.err("invalid fractional part in number at byte %d", start)
		}
		for p.pos < len(p.src) && p.src[p.pos] >= '0' && p.src[p.pos] <= '9' {
			p.pos++
		}
	}
	if p.pos < len(p.src) && (p.src[p.pos] == 'e' || p.src[p.pos] == 'E') {
		isFloat = true
		p.pos++
		if p.pos < len(p.src) && (p.src[p.pos] == '+' || p.src[p.pos] == '-') {
			p.pos++
		}
		if p.pos >= len(p.src) || p.src[p.pos] < '0' || p.src[p.pos] > '9' {
			return nil, p.err("invalid exponent in number at byte %d", start)
		}
		for p.pos < len(p.src) && p.src[p.pos] >= '0' && p.src[p.pos] <= '9' {
			p.pos++
		}
	}

	token := string(p.src[start:p.pos])
	if !isFloat {
		i, err := strconv.ParseInt(token, 10, 64)
		if err == nil {
			return i, nil
		}
		bi, ok := new(big.Int).SetString(token, 10)
		if !ok {
			return nil, p.err("invalid integer %q", token)
		}
		return bi, nil
	}
	f, err := strconv.ParseFloat(token, 64)
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return nil, p.err("non-finite or overflowing float %q", token)
	}
	if err != nil {
		// Underflow to 0.0 is valid IEEE-754 behavior in RFC 8259 / Python json.
		if errorsNumRange, ok := err.(*strconv.NumError); ok && errorsNumRange.Err == strconv.ErrRange && f == 0 {
			return f, nil
		}
		return nil, p.err("invalid float %q", token)
	}
	return f, nil
}

// CanonicalC3 encodes value as compact UTF-8 canonical JSON per claim-evidence/v2
// S21 rules: keys sorted by Unicode code point, no BOM, no trailing newline,
// RFC 8259 shorthand escapes + lowercase \u00xx for controls 0x00..0x1f, no HTML
// escaping of <, >, &, or /, and explicit integer vs float spelling.
func CanonicalC3(value any) ([]byte, error) {
	var buf bytes.Buffer
	if err := writeCanonicalC3Value(&buf, value); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func writeCanonicalC3Value(buf *bytes.Buffer, value any) error {
	if value == nil {
		buf.WriteString("null")
		return nil
	}
	rv := reflect.ValueOf(value)
	if rv.Kind() == reflect.Pointer && rv.IsNil() {
		buf.WriteString("null")
		return nil
	}
	if provider, ok := value.(c3CanonicalObjectProvider); ok {
		obj, err := provider.c3CanonicalObject()
		if err != nil {
			return err
		}
		return writeCanonicalC3Map(buf, obj)
	}

	switch v := value.(type) {
	case bool:
		if v {
			buf.WriteString("true")
		} else {
			buf.WriteString("false")
		}
		return nil
	case string:
		return writeCanonicalC3String(buf, v)
	case int:
		buf.WriteString(strconv.FormatInt(int64(v), 10))
		return nil
	case int8:
		buf.WriteString(strconv.FormatInt(int64(v), 10))
		return nil
	case int16:
		buf.WriteString(strconv.FormatInt(int64(v), 10))
		return nil
	case int32:
		buf.WriteString(strconv.FormatInt(int64(v), 10))
		return nil
	case int64:
		buf.WriteString(strconv.FormatInt(v, 10))
		return nil
	case uint:
		buf.WriteString(strconv.FormatUint(uint64(v), 10))
		return nil
	case uint8:
		buf.WriteString(strconv.FormatUint(uint64(v), 10))
		return nil
	case uint16:
		buf.WriteString(strconv.FormatUint(uint64(v), 10))
		return nil
	case uint32:
		buf.WriteString(strconv.FormatUint(uint64(v), 10))
		return nil
	case uint64:
		buf.WriteString(strconv.FormatUint(v, 10))
		return nil
	case *big.Int:
		if v == nil {
			buf.WriteString("null")
			return nil
		}
		buf.WriteString(v.String())
		return nil
	case float32:
		return writeCanonicalC3Float(buf, float64(v))
	case float64:
		return writeCanonicalC3Float(buf, v)
	case json.Number:
		return writeCanonicalC3NumberString(buf, string(v))
	case map[string]any:
		if v == nil {
			buf.WriteString("null")
			return nil
		}
		return writeCanonicalC3Map(buf, v)
	case []any:
		if v == nil {
			buf.WriteString("null")
			return nil
		}
		buf.WriteByte('[')
		for i, elem := range v {
			if i > 0 {
				buf.WriteByte(',')
			}
			if err := writeCanonicalC3Value(buf, elem); err != nil {
				return err
			}
		}
		buf.WriteByte(']')
		return nil
	}

	switch rv.Kind() {
	case reflect.Pointer:
		if rv.IsNil() {
			buf.WriteString("null")
			return nil
		}
		return writeCanonicalC3Value(buf, rv.Elem().Interface())
	case reflect.Slice, reflect.Array:
		buf.WriteByte('[')
		for i := 0; i < rv.Len(); i++ {
			if i > 0 {
				buf.WriteByte(',')
			}
			if err := writeCanonicalC3Value(buf, rv.Index(i).Interface()); err != nil {
				return err
			}
		}
		buf.WriteByte(']')
		return nil
	case reflect.Map:
		if rv.IsNil() {
			buf.WriteString("null")
			return nil
		}
		if rv.Type().Key().Kind() != reflect.String {
			return newC3Error(C3ReasonInvalidFormat, "root", "map keys must be strings")
		}
		obj := make(map[string]any, rv.Len())
		iter := rv.MapRange()
		for iter.Next() {
			obj[iter.Key().String()] = iter.Value().Interface()
		}
		return writeCanonicalC3Map(buf, obj)
	case reflect.Struct:
		return writeCanonicalC3Struct(buf, rv)
	default:
		return newC3Error(C3ReasonInvalidFormat, "root", "unsupported canonical JSON type %T", value)
	}
}

func writeCanonicalC3Struct(buf *bytes.Buffer, rv reflect.Value) error {
	rt := rv.Type()
	fields := make(map[string]any, rt.NumField())
	for i := 0; i < rt.NumField(); i++ {
		sf := rt.Field(i)
		if !sf.IsExported() {
			continue
		}
		tag := sf.Tag.Get("json")
		if tag == "-" {
			continue
		}
		name := sf.Name
		if tag != "" {
			if idx := strings.IndexByte(tag, ','); idx >= 0 {
				if idx > 0 {
					name = tag[:idx]
				}
			} else {
				name = tag
			}
		}
		fields[name] = rv.Field(i).Interface()
	}
	return writeCanonicalC3Map(buf, fields)
}

func writeCanonicalC3Map(buf *bytes.Buffer, obj map[string]any) error {
	keys := make([]string, 0, len(obj))
	for k := range obj {
		if !utf8.ValidString(k) {
			return newC3Error(C3ReasonInvalidFormat, "root", "object key is not valid UTF-8")
		}
		keys = append(keys, k)
	}
	// For valid UTF-8 without surrogates, byte order equals Unicode code-point order.
	sort.Strings(keys)
	buf.WriteByte('{')
	for i, k := range keys {
		if i > 0 {
			buf.WriteByte(',')
		}
		if err := writeCanonicalC3String(buf, k); err != nil {
			return err
		}
		buf.WriteByte(':')
		if err := writeCanonicalC3Value(buf, obj[k]); err != nil {
			return err
		}
	}
	buf.WriteByte('}')
	return nil
}

func writeCanonicalC3String(buf *bytes.Buffer, s string) error {
	if !utf8.ValidString(s) {
		return newC3Error(C3ReasonInvalidFormat, "root", "string is not valid UTF-8")
	}
	buf.WriteByte('"')
	for _, r := range s {
		if utf16.IsSurrogate(r) {
			return newC3Error(C3ReasonInvalidFormat, "root", "string contains unpaired surrogate")
		}
		switch r {
		case '"':
			buf.WriteString(`\"`)
		case '\\':
			buf.WriteString(`\\`)
		case '\b':
			buf.WriteString(`\b`)
		case '\f':
			buf.WriteString(`\f`)
		case '\n':
			buf.WriteString(`\n`)
		case '\r':
			buf.WriteString(`\r`)
		case '\t':
			buf.WriteString(`\t`)
		default:
			if r >= 0 && r < 0x20 {
				fmt.Fprintf(buf, `\u%04x`, r)
			} else {
				buf.WriteRune(r)
			}
		}
	}
	buf.WriteByte('"')
	return nil
}

func writeCanonicalC3NumberString(buf *bytes.Buffer, raw string) error {
	parsed, err := DecodeStrictC3JSON([]byte(raw), "root")
	if err != nil {
		return err
	}
	switch parsed.(type) {
	case int64, *big.Int, float64:
		return writeCanonicalC3Value(buf, parsed)
	default:
		return newC3Error(C3ReasonInvalidFormat, "root", "invalid JSON number %q", raw)
	}
}

func writeCanonicalC3Float(buf *bytes.Buffer, f float64) error {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return newC3Error(C3ReasonInvalidFormat, "root", "non-finite float is forbidden")
	}
	if f == 0 {
		if math.Signbit(f) {
			buf.WriteString("-0.0")
		} else {
			buf.WriteString("0.0")
		}
		return nil
	}
	if math.Signbit(f) {
		buf.WriteByte('-')
		f = -f
	}
	// Format shortest decimal mantissa and exponent to match Python float repr.
	sci := strconv.FormatFloat(f, 'e', -1, 64)
	eIdx := strings.IndexByte(sci, 'e')
	mantissa := sci[:eIdx]
	exp, err := strconv.Atoi(sci[eIdx+1:])
	if err != nil {
		return newC3Error(C3ReasonInvalidFormat, "root", "unexpected float exponent %q", sci)
	}
	if exp < -4 || exp >= 16 {
		buf.WriteString(sci)
		return nil
	}
	digits := strings.ReplaceAll(mantissa, ".", "")
	if exp < 0 {
		buf.WriteString("0.")
		buf.WriteString(strings.Repeat("0", -exp-1))
		buf.WriteString(digits)
		return nil
	}
	intLen := exp + 1
	if intLen >= len(digits) {
		buf.WriteString(digits)
		buf.WriteString(strings.Repeat("0", intLen-len(digits)))
		buf.WriteString(".0")
		return nil
	}
	buf.WriteString(digits[:intLen])
	buf.WriteByte('.')
	buf.WriteString(digits[intLen:])
	return nil
}
