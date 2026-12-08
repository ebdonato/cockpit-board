package save

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"
)

// CanonicalizeJSON serializes any valid JSON value into deterministic RFC 8785 (JCS)
// canonical JSON bytes: object keys sorted by UTF-16 code units, zero extra whitespace,
// ES6/RFC 8785 canonical numbers, and unescaped UTF-8 strings (without HTML escaping).
func CanonicalizeJSON(raw []byte) ([]byte, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var val any
	if err := dec.Decode(&val); err != nil {
		return nil, fmt.Errorf("JSON inválido: %w", err)
	}
	var trailing any
	if err := dec.Decode(&trailing); err == nil {
		return nil, fmt.Errorf("dados extras após o objeto JSON")
	}

	var buf bytes.Buffer
	if err := writeCanonicalValue(&buf, val); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// ComputeIntegrityDigest computes the informative SHA-256 hex digest (64 lowercase hex chars)
// over the RFC 8785 canonical JSON of a save object excluding the top-level "integrity" key.
func ComputeIntegrityDigest(raw []byte) (string, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var val any
	if err := dec.Decode(&val); err != nil {
		return "", fmt.Errorf("JSON inválido: %w", err)
	}
	obj, ok := val.(map[string]any)
	if !ok {
		return "", fmt.Errorf("o Arquivo de Partida deve ser um objeto JSON")
	}

	filtered := make(map[string]any, len(obj))
	for k, v := range obj {
		if k == "integrity" {
			continue
		}
		filtered[k] = v
	}

	var buf bytes.Buffer
	if err := writeCanonicalValue(&buf, filtered); err != nil {
		return "", err
	}
	sum := sha256.Sum256(buf.Bytes())
	return hex.EncodeToString(sum[:]), nil
}

func writeCanonicalValue(buf *bytes.Buffer, v any) error {
	switch val := v.(type) {
	case nil:
		buf.WriteString("null")
	case bool:
		if val {
			buf.WriteString("true")
		} else {
			buf.WriteString("false")
		}
	case json.Number:
		f, err := strconv.ParseFloat(val.String(), 64)
		if err != nil {
			return fmt.Errorf("número JSON inválido %q: %w", val.String(), err)
		}
		s, err := formatJCSNumber(f)
		if err != nil {
			return err
		}
		buf.WriteString(s)
	case float64:
		s, err := formatJCSNumber(val)
		if err != nil {
			return err
		}
		buf.WriteString(s)
	case int:
		buf.WriteString(strconv.Itoa(val))
	case int64:
		buf.WriteString(strconv.FormatInt(val, 10))
	case string:
		writeCanonicalString(buf, val)
	case []any:
		buf.WriteByte('[')
		for i, elem := range val {
			if i > 0 {
				buf.WriteByte(',')
			}
			if err := writeCanonicalValue(buf, elem); err != nil {
				return err
			}
		}
		buf.WriteByte(']')
	case map[string]any:
		keys := make([]string, 0, len(val))
		for k := range val {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool {
			return compareUTF16(keys[i], keys[j]) < 0
		})
		buf.WriteByte('{')
		for i, k := range keys {
			if i > 0 {
				buf.WriteByte(',')
			}
			writeCanonicalString(buf, k)
			buf.WriteByte(':')
			if err := writeCanonicalValue(buf, val[k]); err != nil {
				return err
			}
		}
		buf.WriteByte('}')
	default:
		return fmt.Errorf("tipo JSON não suportado: %T", v)
	}
	return nil
}

// compareUTF16 compares two Go UTF-8 strings by their UTF-16 code unit sequence (RFC 8785 §3.2.3).
func compareUTF16(a, b string) int {
	ua := utf16.Encode([]rune(a))
	ub := utf16.Encode([]rune(b))
	minLen := len(ua)
	if len(ub) < minLen {
		minLen = len(ub)
	}
	for i := 0; i < minLen; i++ {
		if ua[i] < ub[i] {
			return -1
		}
		if ua[i] > ub[i] {
			return 1
		}
	}
	if len(ua) < len(ub) {
		return -1
	}
	if len(ua) > len(ub) {
		return 1
	}
	return 0
}

// writeCanonicalString writes a RFC 8785 §3.2.2.2 canonical JSON string.
func writeCanonicalString(buf *bytes.Buffer, s string) {
	buf.WriteByte('"')
	for _, r := range s {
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
}

// formatJCSNumber formats an IEEE-754 float64 using ECMA-262 / RFC 8785 §3.2.2.3 rules.
func formatJCSNumber(f float64) (string, error) {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return "", fmt.Errorf("número JSON não finito não é permitido")
	}
	if f == 0 {
		return "0", nil
	}
	neg := f < 0
	if neg {
		f = -f
	}

	sci := strconv.FormatFloat(f, 'e', -1, 64)
	parts := strings.SplitN(sci, "e", 2)
	mantissa := strings.ReplaceAll(parts[0], ".", "")
	exp, err := strconv.Atoi(parts[1])
	if err != nil {
		return "", err
	}

	k := len(mantissa)
	n := exp + 1

	var out strings.Builder
	if neg {
		out.WriteByte('-')
	}

	switch {
	case k <= n && n <= 21:
		out.WriteString(mantissa)
		for i := 0; i < n-k; i++ {
			out.WriteByte('0')
		}
	case 0 < n && n <= 21:
		out.WriteString(mantissa[:n])
		out.WriteByte('.')
		out.WriteString(mantissa[n:])
	case -6 < n && n <= 0:
		out.WriteString("0.")
		for i := 0; i < -n; i++ {
			out.WriteByte('0')
		}
		out.WriteString(mantissa)
	default:
		if k == 1 {
			out.WriteString(mantissa)
		} else {
			out.WriteByte(mantissa[0])
			out.WriteByte('.')
			out.WriteString(mantissa[1:])
		}
		out.WriteByte('e')
		e := n - 1
		if e >= 0 {
			out.WriteByte('+')
			out.WriteString(strconv.Itoa(e))
		} else {
			out.WriteString(strconv.Itoa(e))
		}
	}
	return out.String(), nil
}
