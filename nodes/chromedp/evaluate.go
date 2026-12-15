package chromedpnode

import (
	"context"
	"fmt"

	"ekken/internal/features/workflow/node"

	"github.com/chromedp/chromedp"
)

func (n *BrowserNode) evaluateJS(ctx *node.NodeContext, tabCtx context.Context) (node.NodeExecutionResult, error) {
	script := node.ParseTemplate(stringField(n.Action, "script"), ctx.Variables)
	if script == "" {
		return node.NodeExecutionResult{}, fmt.Errorf("script is required")
	}

	var response any
	if err := chromedp.Run(tabCtx, chromedp.Evaluate(script, &response)); err != nil {
		return node.NodeExecutionResult{}, err
	}
	return jsonResult(response), nil
}

var EvaluateJSAction = node.Action{
	Type:         "evaluate_js",
	Label:        "Evaluate JS",
	Description:  "Evaluate JavaScript in the page",
	HasResponse:  true,
	ResponseType: &node.NodeResponseType{Mime: "application/json", Charset: "utf-8"},
	Fields: []node.NodeField{
		{Key: "script", Type: "string", Required: true, Label: "Script"},
	},
	AutoLayout: [][]node.AutoLayout{
		{
			{Key: "script", Component: "textarea", Flex: 24, Options: map[string]any{"rows": 6, "placeholder": "() => {\n  return document.title;\n}"}},
		},
	},
}
