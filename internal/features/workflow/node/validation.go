package node

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
)

// ValidateNodes validates nodes in list order for workflows without connections.
func ValidateNodes(ns []Node, path string, index map[string]Spec, issues *[]string) {
	validateNodes(ns, path, index, issues, nil)
}

// ValidateGraphNodes validates dependencies along the execution paths from the trigger.
func ValidateGraphNodes(ns []Node, edges []Edge, trigger int, path string, index map[string]Spec, issues *[]string) {
	nodeIndex := make(map[string]int, len(ns))
	for i, n := range ns {
		id := n.ID
		if id == "" {
			id = fmt.Sprintf("node-%d", i)
		}
		nodeIndex[id] = i
	}

	// As in the runner, the last edge for a source handle determines its target.
	outgoing := make([]map[string]int, len(ns))
	for _, edge := range edges {
		source, sourceExists := nodeIndex[edge.Source]
		target, targetExists := nodeIndex[edge.Target]
		if !sourceExists || !targetExists || edge.SourceHandle == "" {
			continue
		}
		if outgoing[source] == nil {
			outgoing[source] = make(map[string]int)
		}
		outgoing[source][edge.SourceHandle] = target
	}

	reachable := func(dep *DependsOn) []bool {
		visited := make([]bool, len(ns))
		pending := []int{trigger}
		visited[trigger] = true
		for len(pending) > 0 {
			current := pending[len(pending)-1]
			pending = pending[:len(pending)-1]
			n := ns[current]
			action := n.Action.Type
			if action == "" {
				action = index[n.Type].DefaultAction
			}
			satisfies := dep != nil && (n.Type == "runner" ||
				(n.Type == dep.Node && (dep.Action == "" || dep.Action == action)))
			for handle, target := range outgoing[current] {
				if visited[target] || (satisfies && handle != "error" && handle != "failure") {
					continue
				}
				visited[target] = true
				pending = append(pending, target)
			}
		}
		return visited
	}

	reachableFromTrigger := reachable(nil)
	withoutDependency := make(map[DependsOn][]bool)
	validateNodes(ns, path, index, issues, func(i int, dep DependsOn) bool {
		if !reachableFromTrigger[i] {
			return false
		}
		// A dependency is required on every path that reaches this node. Search
		// for a bypass by stopping at successful outputs of matching nodes.
		if withoutDependency[dep] == nil {
			withoutDependency[dep] = reachable(&dep)
		}
		return !withoutDependency[dep][i]
	})
}

func validateNodes(ns []Node, path string, index map[string]Spec, issues *[]string, graphDependencySatisfied func(int, DependsOn) bool) {
	priorNodes := make(map[DependsOn]bool)

	for i, node := range ns {
		nodePath := fmt.Sprintf("%s[%d]", path, i)
		if strings.TrimSpace(node.Type) == "" {
			*issues = append(*issues, nodePath+".type is required")
			continue
		}

		// Identify node for better error messages
		nodeIdentifier := node.Label
		if nodeIdentifier == "" {
			nodeIdentifier = node.Type
		}

		def, ok := index[node.Type]
		if !ok {
			*issues = append(*issues, nodePath+".type is unknown")
			continue
		}

		// Validate action-specific fields
		action := node.Action.Type
		if action == "" {
			action = def.DefaultAction
			ns[i].Action.Type = action
		}

		var fieldsToValidate []NodeField
		fieldsToValidate = append(fieldsToValidate, def.GlobalFields...)

		if action != "" {
			actionFound := false
			for _, actionDef := range def.Actions {
				if actionDef.Type == action {
					fieldsToValidate = append(fieldsToValidate, actionDef.Fields...)
					actionFound = true
					break
				}
			}
			if !actionFound {
				*issues = append(*issues, fmt.Sprintf("Node \"%s\": action \"%s\" is not valid", nodeIdentifier, action))
			}
		}

		fieldIndex := make(map[string]NodeField, len(fieldsToValidate))
		aliasToCanonical := make(map[string]string)
		for _, field := range fieldsToValidate {
			fieldIndex[field.Key] = field
			for _, alias := range field.Aliases {
				if alias != "" {
					aliasToCanonical[alias] = field.Key
				}
			}
		}

		for _, field := range fieldsToValidate {
			if !field.Required {
				continue
			}
			value := FieldValue(node.Action, field.Key)
			if IsEmptyValue(value) {
				for _, alias := range field.Aliases {
					if aliasVal := FieldValue(node.Action, alias); !IsEmptyValue(aliasVal) {
						value = aliasVal
						break
					}
				}
			}
			if !IsEmptyValue(value) {
				continue
			}
			// Try to auto-populate from default if missing
			if field.Default != nil && !IsEmptyValue(field.Default) {
				setFieldDefault(&ns[i].Action, field.Key, field.Default)
				continue
			}
			*issues = append(*issues, fmt.Sprintf("Node \"%s\" action \"%s\": field \"%s\" is required", nodeIdentifier, action, field.Key))
		}

		// Validate instance fields against catalog schema. The payload only needs key/value;
		// schema metadata from the client is ignored unless it explicitly conflicts.
		for _, userField := range node.Action.Fields {
			catalogField, ok := fieldIndex[userField.Key]
			isAlias := false
			if !ok {
				if canonicalKey, aliasOK := aliasToCanonical[userField.Key]; aliasOK {
					catalogField, ok = fieldIndex[canonicalKey]
					isAlias = ok
				}
			}
			if !ok {
				*issues = append(*issues, fmt.Sprintf("Node \"%s\" field \"%s\": unknown field", nodeIdentifier, userField.Key))
				continue
			}
			if isAlias {
				continue
			}
			if userField.Type != "" && userField.Type != catalogField.Type {
				*issues = append(*issues, fmt.Sprintf("Node \"%s\" field \"%s\": invalid type. Expected \"%s\", got \"%s\"", nodeIdentifier, userField.Key, catalogField.Type, userField.Type))
			}
			if !IsEmptyValue(userField.Value) && !isValidValueType(userField.Value, catalogField.Type) {
				*issues = append(*issues, fmt.Sprintf("Node \"%s\" field \"%s\": invalid value type. Expected \"%s\"", nodeIdentifier, userField.Key, catalogField.Type))
			}
			if !IsEmptyValue(userField.Value) && !isValidOption(userField.Value, catalogField.Options) {
				*issues = append(*issues, fmt.Sprintf("Node \"%s\" field \"%s\": invalid option value", nodeIdentifier, userField.Key))
			}
		}

		for _, dep := range slices.Concat(def.DependsOn, node.DependsOn) {
			// A prior runner may satisfy the dependency through a child workflow at runtime.
			satisfied := priorNodes[dep] || priorNodes[DependsOn{Node: "runner"}]
			if graphDependencySatisfied != nil {
				satisfied = graphDependencySatisfied(i, dep)
			}
			if !satisfied {
				*issues = append(*issues, fmt.Sprintf("Node \"%s\" depends on Node \"%s\" (\"%s\") to be executed before it", nodeIdentifier, dep.Node, dep.Action))
			}
		}

		priorNodes[DependsOn{Node: node.Type, Action: action}] = true
		priorNodes[DependsOn{Node: node.Type}] = true
	}
}

// IsEmptyValue checks if a value is nil, a blank string, or an empty slice/array.
func IsEmptyValue(value interface{}) bool {
	if value == nil {
		return true
	}
	switch v := value.(type) {
	case string:
		return strings.TrimSpace(v) == ""
	case []string:
		return len(v) == 0
	case []any:
		return len(v) == 0
	default:
		rv := reflect.ValueOf(value)
		if rv.Kind() == reflect.Slice || rv.Kind() == reflect.Array {
			return rv.Len() == 0
		}
		return false
	}
}

func setFieldDefault(action *Action, key string, value any) {
	for j := range action.Fields {
		if action.Fields[j].Key == key {
			action.Fields[j].Value = value
			return
		}
	}
	action.Fields = append(action.Fields, NodeField{Key: key, Value: value})
}

func isValidValueType(value any, typ string) bool {
	if typ == "" {
		return true
	}
	switch typ {
	case "string":
		_, ok := value.(string)
		return ok
	case "number":
		switch value.(type) {
		case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64, float32, float64:
			return true
		default:
			return false
		}
	case "boolean":
		_, ok := value.(bool)
		return ok
	case "json":
		switch value.(type) {
		case map[string]any, []any:
			return true
		default:
			return false
		}
	default:
		return true
	}
}

func isValidOption(value any, options any) bool {
	if options == nil {
		return true
	}
	rv := reflect.ValueOf(options)
	if rv.Kind() != reflect.Slice && rv.Kind() != reflect.Array {
		return true
	}
	valueString := fmt.Sprint(value)
	for i := 0; i < rv.Len(); i++ {
		option := rv.Index(i).Interface()
		if fmt.Sprint(option) == valueString {
			return true
		}
		if m, ok := option.(map[string]string); ok {
			if m["value"] == valueString {
				return true
			}
		}
		if m, ok := option.(map[string]any); ok {
			if fmt.Sprint(m["value"]) == valueString {
				return true
			}
		}
	}
	return false
}
