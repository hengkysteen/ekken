package chromedpnode

import (
	"ekken/internal/features/workflow/node"
)

func stringField(action node.Action, key string) string {
	value, _ := node.FieldValue(action, key).(string)
	return value
}

func numberField(action node.Action, key string, fallback float64) float64 {
	switch v := node.FieldValue(action, key).(type) {
	case int:
		return float64(v)
	case int64:
		return float64(v)
	case float64:
		return v
	case float32:
		return float64(v)
	default:
		return fallback
	}
}

func intActionField(action node.Action, key string, fallback int) int {
	return int(numberField(action, key, float64(fallback)))
}

func jsonResult(response any) node.NodeExecutionResult {
	return node.NodeExecutionResult{
		Handle:   "success",
		Response: response,
		Type:     &node.NodeResponseType{Mime: "application/json", Charset: "utf-8"},
	}
}
