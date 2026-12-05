package domain

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"hash"
	"math"
	"sort"
	"strconv"
)

// CanonicalValueSHA256 hashes the JSON wire representation using a typed,
// length-prefixed stream shared with the TypeScript runner. Object key ordering,
// HTML escaping and JSON number spelling cannot affect this digest.
func CanonicalValueSHA256(value any) (string, error) {
	normalized, err := canonicalJSONValue(value)
	if err != nil {
		return "", err
	}
	return hashCanonicalValue(normalized)
}

func canonicalJSONValue(value any) (any, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var normalized any
	if err := decoder.Decode(&normalized); err != nil {
		return nil, err
	}
	return normalized, nil
}

func hashCanonicalValue(value any) (string, error) {
	digest := sha256.New()
	if err := writeCanonicalValue(digest, value); err != nil {
		return "", err
	}
	return hex.EncodeToString(digest.Sum(nil)), nil
}

func writeCanonicalValue(out hash.Hash, value any) error {
	switch v := value.(type) {
	case nil:
		_, _ = out.Write([]byte("z"))
	case bool:
		if v {
			_, _ = out.Write([]byte("t"))
		} else {
			_, _ = out.Write([]byte("f"))
		}
	case string:
		_, _ = out.Write([]byte("s" + strconv.Itoa(len(v)) + ":"))
		_, _ = out.Write([]byte(v))
	case json.Number:
		number, err := strconv.ParseFloat(string(v), 64)
		if err != nil || math.IsInf(number, 0) || math.IsNaN(number) || (math.Trunc(number) == number && math.Abs(number) > 9007199254740991) {
			return fmt.Errorf("canonical number is not safely representable: %s", v)
		}
		if number == 0 {
			number = 0
		}
		var bits [8]byte
		binary.BigEndian.PutUint64(bits[:], math.Float64bits(number))
		var encoded [17]byte
		encoded[0] = 'n'
		hex.Encode(encoded[1:], bits[:])
		_, _ = out.Write(encoded[:])
	case []any:
		_, _ = out.Write([]byte("a" + strconv.Itoa(len(v)) + ":"))
		for _, item := range v {
			if err := writeCanonicalValue(out, item); err != nil {
				return err
			}
		}
	case map[string]any:
		keys := make([]string, 0, len(v))
		for key := range v {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		_, _ = out.Write([]byte("o" + strconv.Itoa(len(keys)) + ":"))
		for _, key := range keys {
			if err := writeCanonicalValue(out, key); err != nil {
				return err
			}
			if err := writeCanonicalValue(out, v[key]); err != nil {
				return err
			}
		}
	default:
		return fmt.Errorf("unsupported canonical value %T", value)
	}
	return nil
}
