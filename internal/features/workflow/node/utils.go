package node

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"reflect"
	"regexp"
	"strconv"
	"strings"
)

// CredentialResolver is a global hook that can be set by the credential module
// to allow ParseTemplate to resolve sensitive values from the database.
var CredentialResolver func(string) (string, error)

// ConnectorResolver resolves a credential reference for its owning connector.
var ConnectorResolver func(provider, reference string) (string, error)

var templatePlaceholderRe = regexp.MustCompile(`\{\{\s*([^{}]+?)\s*\}\}`)

func ParseTemplate(template string, variables map[string]interface{}) string {
	// Step 1: Evaluate arithmetic expressions FIRST: {{var + 1}}, {{var * 2}}, etc.
	// This must be done BEFORE variable replacement so we can detect {{varName + operator}}
	template = EvaluateArithmetic(template, variables)

	// Step 2: Replace standard variables and nested paths: {{var}}, {{var.field}}, {{var[0]}}, {{var.0.a}}
	if len(variables) > 0 {
		template = templatePlaceholderRe.ReplaceAllStringFunc(template, func(match string) string {
			sub := templatePlaceholderRe.FindStringSubmatch(match)
			if len(sub) != 2 {
				return match
			}
			expr := strings.TrimSpace(sub[1])
			val, ok := resolveVariableExpr(expr, variables)
			if !ok {
				return match
			}
			return formatTemplateValue(val)
		})
	}

	// Step 3: Replace built-in ek_* variables: {{ ek_datetime.dd-mm-yyyy }}, etc.
	if strings.Contains(template, "ek_") {
		template = templatePlaceholderRe.ReplaceAllStringFunc(template, func(match string) string {
			sub := templatePlaceholderRe.FindStringSubmatch(match)
			if len(sub) != 2 {
				return match
			}
			val, ok := ResolveBuiltinTemplate(sub[1])
			if !ok {
				return match
			}
			return val
		})
	}

	// Step 4: Replace environment variables: {{env.KEY}} or {{ env.KEY }}
	for _, e := range os.Environ() {
		pair := strings.SplitN(e, "=", 2)
		if len(pair) == 2 {
			k, v := pair[0], pair[1]
			re := regexp.MustCompile(fmt.Sprintf(`\{\{\s*env\.%s\s*\}\}`, regexp.QuoteMeta(k)))
			template = re.ReplaceAllString(template, v)
		}
	}

	// Step 4: Resolve Credentials using the global resolver (if set)
	if CredentialResolver != nil {
		// Use regex to find {{ cred.KEY }} patterns
		re := regexp.MustCompile(`\{\{\s*(cred\..+?)\s*\}\}`)
		template = re.ReplaceAllStringFunc(template, func(match string) string {
			matches := re.FindStringSubmatch(match)
			if len(matches) < 2 {
				return match
			}
			key := strings.TrimSpace(matches[1])

			// Try to resolve
			val, err := CredentialResolver(key)
			if err != nil {
				// If resolution fails, keep the placeholder
				return match
			}
			return val
		})
	}

	return template
}

type pathToken struct {
	key         string
	index       int
	isBracket   bool
	hasIntIndex bool
}

func formatTemplateValue(v interface{}) string {
	switch val := v.(type) {
	case string:
		return val
	case float64:
		if val >= -(1<<53-1) && val <= 1<<53-1 && val == math.Trunc(val) {
			return strconv.FormatFloat(val, 'f', -1, 64)
		}
		return strconv.FormatFloat(val, 'g', -1, 64)
	case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64, float32, bool:
		return fmt.Sprintf("%v", val)
	case nil:
		return ""
	default:
		if jsonBytes, err := json.Marshal(val); err == nil {
			return string(jsonBytes)
		}
		return fmt.Sprintf("%v", val)
	}
}

func resolveVariableExpr(expr string, variables map[string]interface{}) (interface{}, bool) {
	if val, exists := variables[expr]; exists {
		return val, true
	}

	bestKey := ""
	for k := range variables {
		if len(k) <= len(bestKey) || len(k) >= len(expr) {
			continue
		}
		if strings.HasPrefix(expr, k) {
			next := expr[len(k)]
			if next == '.' || next == '[' {
				bestKey = k
			}
		}
	}
	if bestKey == "" {
		return nil, false
	}

	tokens, ok := parsePathTokens(expr[len(bestKey):])
	if !ok || len(tokens) == 0 {
		return nil, false
	}

	return traversePath(variables[bestKey], tokens)
}

func parsePathTokens(path string) ([]pathToken, bool) {
	var tokens []pathToken
	i := 0
	n := len(path)

	for i < n {
		switch path[i] {
		case '.':
			i++
			if i >= n || path[i] == '.' || path[i] == '[' {
				return nil, false
			}
			start := i
			for i < n && path[i] != '.' && path[i] != '[' {
				if path[i] == ']' {
					return nil, false
				}
				i++
			}
			key := path[start:i]
			if key == "" {
				return nil, false
			}
			tok := pathToken{key: key}
			if idx, err := strconv.Atoi(key); err == nil && idx >= 0 {
				tok.index = idx
				tok.hasIntIndex = true
			}
			tokens = append(tokens, tok)
		case '[':
			i++
			start := i
			for i < n && path[i] != ']' {
				i++
			}
			if i >= n || i == start {
				return nil, false
			}
			idxStr := path[start:i]
			i++ // consume ']'
			if i < n && path[i] != '.' && path[i] != '[' {
				return nil, false
			}
			idx, err := strconv.Atoi(idxStr)
			if err != nil || idx < 0 {
				return nil, false
			}
			tokens = append(tokens, pathToken{
				key:         idxStr,
				index:       idx,
				isBracket:   true,
				hasIntIndex: true,
			})
		default:
			return nil, false
		}
	}

	return tokens, true
}

func traversePath(root interface{}, tokens []pathToken) (interface{}, bool) {
	current := root
	for i := 0; i < len(tokens); i++ {
		tok := tokens[i]
		if current == nil {
			return nil, false
		}

		// Decode JSON strings when traversing into them.
		if s, ok := current.(string); ok {
			trimmed := strings.TrimSpace(s)
			if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
				var decoded interface{}
				if err := json.Unmarshal([]byte(trimmed), &decoded); err == nil {
					current = decoded
				}
			}
		}

		// Normalize structs / pointers to structs via JSON so json tags (e.g. message_text) work.
		rv := reflect.ValueOf(current)
		if rv.Kind() == reflect.Ptr {
			if rv.IsNil() {
				return nil, false
			}
			rv = rv.Elem()
		}
		if rv.Kind() == reflect.Struct {
			b, err := json.Marshal(current)
			if err != nil {
				return nil, false
			}
			var decoded interface{}
			if err := json.Unmarshal(b, &decoded); err != nil {
				return nil, false
			}
			current = decoded
			rv = reflect.ValueOf(current)
		}

		switch rv.Kind() {
		case reflect.Map:
			if tok.isBracket || rv.Type().Key().Kind() != reflect.String {
				return nil, false
			}
			mv := rv.MapIndex(reflect.ValueOf(tok.key))
			if mv.IsValid() {
				current = mv.Interface()
				continue
			}

			// Fallback: match dotted map keys (e.g. "http.request_1") using longest matching prefix.
			bestIdx := -1
			var bestVal reflect.Value
			candidate := tok.key
			for j := i + 1; j < len(tokens) && !tokens[j].isBracket; j++ {
				candidate += "." + tokens[j].key
				if cmv := rv.MapIndex(reflect.ValueOf(candidate)); cmv.IsValid() {
					bestIdx = j
					bestVal = cmv
				}
			}
			if bestIdx == -1 {
				return nil, false
			}
			current = bestVal.Interface()
			i = bestIdx
		case reflect.Slice, reflect.Array:
			if !tok.hasIntIndex || tok.index < 0 || tok.index >= rv.Len() {
				return nil, false
			}
			current = rv.Index(tok.index).Interface()
		default:
			return nil, false
		}
	}

	return current, true
}

// EvaluateArithmetic evaluates arithmetic expressions in the format {{var + 1}}, {{var * 2}}, etc.
func EvaluateArithmetic(template string, variables map[string]interface{}) string {
	// Regex to match {{expression}} where expression contains arithmetic operators
	re := regexp.MustCompile(`\{\{\s*([a-zA-Z_][a-zA-Z0-9_]*)\s*([\+\-\*\/])\s*([a-zA-Z0-9_\.]+)\s*\}\}`)

	return re.ReplaceAllStringFunc(template, func(match string) string {
		matches := re.FindStringSubmatch(match)
		if len(matches) != 4 {
			return match
		}

		varName := matches[1]
		operator := matches[2]
		operand2Str := matches[3]

		// Get variable value
		varVal, exists := variables[varName]
		if !exists {
			return match // Variable not found, return as is
		}

		// Convert varVal to float64
		var1, err := toNumber(varVal)
		if err != nil {
			return match // Cannot convert to number, return as is
		}

		// Get operand2 value (could be a number or variable)
		var var2 float64
		if operand2Val, exists := variables[operand2Str]; exists {
			var2, err = toNumber(operand2Val)
			if err != nil {
				return match
			}
		} else {
			// Try to parse as literal number
			var2, err = strconv.ParseFloat(operand2Str, 64)
			if err != nil {
				return match
			}
		}

		// Perform arithmetic operation
		var result float64
		switch operator {
		case "+":
			result = var1 + var2
		case "-":
			result = var1 - var2
		case "*":
			result = var1 * var2
		case "/":
			if var2 == 0 {
				return match // Division by zero
			}
			result = var1 / var2
		}

		// Return result as integer if it's a whole number
		if result == float64(int64(result)) {
			return fmt.Sprintf("%d", int64(result))
		}
		return fmt.Sprintf("%g", result)
	})
}

// toNumber converts an interface{} to float64
func toNumber(val interface{}) (float64, error) {
	switch v := val.(type) {
	case int:
		return float64(v), nil
	case int8:
		return float64(v), nil
	case int16:
		return float64(v), nil
	case int32:
		return float64(v), nil
	case int64:
		return float64(v), nil
	case float32:
		return float64(v), nil
	case float64:
		return v, nil
	case string:
		return strconv.ParseFloat(v, 64)
	default:
		return 0, fmt.Errorf("cannot convert %T to number", val)
	}
}

// FieldValue returns the Value of a field by key from an Action.
// Falls back to Default if Value is nil.
func FieldValue(action Action, key string) any {
	for _, f := range action.Fields {
		if f.Key == key {
			if f.Value != nil {
				return f.Value
			}
			return f.Default
		}
	}
	return nil
}

// ActionFromMap creates an Action with fields populated from a map (for testing).
func ActionFromMap(m map[string]any) Action {
	action := Action{}

	// Extract action type if present
	if actionType, ok := m["type"].(string); ok {
		action.Type = actionType
	}

	// Convert map to fields
	fields := make([]NodeField, 0, len(m))
	for k, v := range m {
		if k == "type" {
			continue
		}
		fields = append(fields, NodeField{Key: k, Value: v})
	}
	action.Fields = fields

	return action
}
