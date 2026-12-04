package syncapi

import (
	"bytes"
	"encoding/json"
	"io"
	"math"
	"strconv"
	"unicode/utf8"
)

func validJSON(data []byte) bool {
	if !utf8.Valid(data) || !validSurrogates(data) {
		return false
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if !validValue(decoder, 0) {
		return false
	}
	_, err := decoder.Token()
	return err == io.EOF
}

func validValue(decoder *json.Decoder, depth int) bool {
	if depth > 64 {
		return false
	}
	value, err := decoder.Token()
	if err != nil {
		return false
	}
	switch value := value.(type) {
	case json.Number:
		number, err := value.Float64()
		return err == nil && !math.IsInf(number, 0) && !math.IsNaN(number) &&
			(math.Trunc(number) != number || math.Abs(number) <= 9007199254740991)
	case json.Delim:
		keys := map[string]bool{}
		for decoder.More() {
			if value == '{' {
				token, err := decoder.Token()
				key, ok := token.(string)
				if err != nil || !ok || keys[key] {
					return false
				}
				keys[key] = true
			}
			if !validValue(decoder, depth+1) {
				return false
			}
		}
		end, err := decoder.Token()
		return err == nil && (value == '{' && end == json.Delim('}') || value == '[' && end == json.Delim(']'))
	default:
		return true
	}
}

// encoding/json replaces lone surrogate escapes, which are invalid in canonical JSON.
func validSurrogates(data []byte) bool {
	for i := 0; i+1 < len(data); i++ {
		if data[i] != '\\' {
			continue
		}
		i++
		if data[i] != 'u' || i+4 >= len(data) {
			continue
		}
		value, err := strconv.ParseUint(string(data[i+1:i+5]), 16, 16)
		if err != nil {
			return false
		}
		i += 4
		if value == 0 || value >= 0xdc00 && value <= 0xdfff {
			return false
		}
		if value < 0xd800 || value > 0xdbff {
			continue
		}
		if i+6 >= len(data) || data[i+1] != '\\' || data[i+2] != 'u' {
			return false
		}
		low, err := strconv.ParseUint(string(data[i+3:i+7]), 16, 16)
		if err != nil || low < 0xdc00 || low > 0xdfff {
			return false
		}
		i += 6
	}
	return true
}
