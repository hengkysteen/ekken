package workflow

import (
	"fmt"
	"strings"

	"ekken/internal/features/workflow/node"
)

// Validate checks a workflow structure against the system's core validation rules.
func Validate(wf Workflow) node.ValidationResult {
	issues := make([]string, 0)
	if wf.ID != "" && !isSafeSingleSegment(wf.ID) {
		issues = append(issues, "workflow.id must be a safe path segment")
	}
	if strings.TrimSpace(wf.Name) == "" {
		issues = append(issues, "workflow.name is required")
	}
	if wf.MaxIterations < 0 {
		issues = append(issues, "workflow.max_iterations must be positive when set")
	}

	index := make(map[string]node.Spec)
	for _, r := range node.GlobalRegistry.AllSpecs() {
		index[r.Type] = r
	}
	// The runner starts at the first trigger in the node list.
	trigger := -1
	for i, n := range wf.Nodes {
		spec, ok := index[n.Type]
		if !ok {
			continue
		}
		for _, tag := range spec.Tags {
			if strings.EqualFold(tag, "trigger") {
				trigger = i
				break
			}
		}
		if trigger != -1 {
			break
		}
	}
	if trigger != -1 && len(wf.Edges) > 0 {
		node.ValidateGraphNodes(wf.Nodes, wf.Edges, trigger, "workflow.nodes", index, &issues)
	} else {
		node.ValidateNodes(wf.Nodes, "workflow.nodes", index, &issues)
	}
	validateEdges(wf, index, &issues)
	if trigger == -1 && len(wf.Nodes) > 0 {
		issues = append(issues, "workflow must contain at least one Trigger node")
	}

	return node.ValidationResult{Valid: len(issues) == 0, Errors: issues}
}

func validateEdges(wf Workflow, index map[string]node.Spec, issues *[]string) {
	nodeByID := make(map[string]node.Node, len(wf.Nodes))
	specByID := make(map[string]node.Spec, len(wf.Nodes))

	for i, n := range wf.Nodes {
		id := n.ID
		if id == "" {
			id = fmt.Sprintf("node-%d", i)
		}
		nodeByID[id] = n
		if spec, ok := index[n.Type]; ok {
			specByID[id] = spec
		}
	}

	for i, edge := range wf.Edges {
		edgePath := fmt.Sprintf("workflow.edges[%d]", i)

		if strings.TrimSpace(edge.Source) == "" {
			*issues = append(*issues, edgePath+".source is required")
			continue
		}
		if strings.TrimSpace(edge.Target) == "" {
			*issues = append(*issues, edgePath+".target is required")
			continue
		}

		if _, ok := nodeByID[edge.Source]; !ok {
			*issues = append(*issues, fmt.Sprintf("%s.source references unknown node %q", edgePath, edge.Source))
		}

		targetNode, targetExists := nodeByID[edge.Target]
		if !targetExists {
			*issues = append(*issues, fmt.Sprintf("%s.target references unknown node %q", edgePath, edge.Target))
			continue
		}

		if targetSpec, ok := specByID[edge.Target]; ok && targetSpec.HideInputHandle {
			targetLabel := targetNode.Label
			if strings.TrimSpace(targetLabel) == "" {
				targetLabel = targetNode.Type
			}
			*issues = append(*issues, fmt.Sprintf("Node %q cannot be an edge target because its input handle is hidden", targetLabel))
		}
	}
}
