package gmail

import (
	"context"
	"fmt"
	"strings"
	"time"

	"ekken/internal/logger"

	"github.com/chromedp/cdproto/accessibility"
	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/dom"
	"github.com/chromedp/chromedp"
)

// SemanticNode represents a simplified accessibility node.
type SemanticNode struct {
	BackendNodeID cdp.BackendNodeID
	Role          string
	Name          string
}

// findNodeBySemantic retrieves the AXTree and finds a node matching any of the roles and any of the names.
func findNodeBySemantic(ctx context.Context, roles []string, names []string) (*SemanticNode, error) {
	logger.DevPrintf("[Semantic] Searching for Roles: %v, Expected Names: %v...\n", roles, names)

	var axNodes []*accessibility.Node
	err := chromedp.Run(ctx,
		accessibility.Enable(),
		chromedp.ActionFunc(func(ctx context.Context) error {
			var err error
			axNodes, err = accessibility.GetFullAXTree().Do(ctx)
			return err
		}),
	)
	if err != nil {
		return nil, fmt.Errorf("failed to get AXTree: %w", err)
	}

	for _, n := range axNodes {
		if n.Role == nil {
			continue
		}
		nRole := strings.Trim(strings.ToLower(string(n.Role.Value)), "\"")
		nName := ""
		if n.Name != nil {
			nName = strings.Trim(strings.ToLower(string(n.Name.Value)), "\"")
		}

		roleMatch := false
		for _, r := range roles {
			if nRole == r {
				roleMatch = true
				break
			}
		}

		if roleMatch {
			for _, targetName := range names {
				if strings.Contains(nName, strings.ToLower(targetName)) {
					logger.DevPrintf("[Semantic] Found Match: Role='%s', Name='%s', BackendNodeID=%d\n", nRole, nName, n.BackendDOMNodeID)
					return &SemanticNode{
						BackendNodeID: n.BackendDOMNodeID,
						Role:          nRole,
						Name:          nName,
					}, nil
				}
			}
		}
	}

	var foundNames []string
	for _, n := range axNodes {
		if n.Role == nil {
			continue
		}
		nRole := strings.Trim(strings.ToLower(string(n.Role.Value)), "\"")
		roleMatch := false
		for _, r := range roles {
			if nRole == r {
				roleMatch = true
				break
			}
		}
		if roleMatch {
			if n.Name != nil {
				foundNames = append(foundNames, strings.Trim(string(n.Name.Value), "\""))
			}
		}
	}
	return nil, fmt.Errorf("element with roles %v not found. Available names for these roles: %v", roles, foundNames)
}

// clickSemantic performs a click on a semantic node.
func clickSemantic(ctx context.Context, target *SemanticNode) error {
	var nodeIDs []cdp.NodeID
	err := chromedp.Run(ctx, chromedp.ActionFunc(func(ctx context.Context) error {
		var err error
		nodeIDs, err = dom.PushNodesByBackendIDsToFrontend([]cdp.BackendNodeID{target.BackendNodeID}).Do(ctx)
		return err
	}))
	if err != nil {
		return fmt.Errorf("failed to sync node to frontend: %w", err)
	}
	if len(nodeIDs) == 0 {
		return fmt.Errorf("could not resolve backend node ID to frontend node ID")
	}

	return chromedp.Run(ctx, chromedp.Click([]cdp.NodeID{nodeIDs[0]}, chromedp.ByNodeID))
}

// typeSemantic focuses and types into a semantic node character by character.
func typeSemantic(ctx context.Context, target *SemanticNode, text string) error {
	var nodeIDs []cdp.NodeID
	err := chromedp.Run(ctx, chromedp.ActionFunc(func(ctx context.Context) error {
		var err error
		nodeIDs, err = dom.PushNodesByBackendIDsToFrontend([]cdp.BackendNodeID{target.BackendNodeID}).Do(ctx)
		return err
	}))
	if err != nil {
		return fmt.Errorf("failed to sync node to frontend: %w", err)
	}
	if len(nodeIDs) == 0 {
		return fmt.Errorf("could not resolve backend node ID to frontend node ID")
	}

	sel := []cdp.NodeID{nodeIDs[0]}

	if err := chromedp.Run(ctx, chromedp.Focus(sel, chromedp.ByNodeID)); err != nil {
		return err
	}

	for _, char := range text {
		if err := chromedp.Run(ctx, chromedp.SendKeys(sel, string(char), chromedp.ByNodeID)); err != nil {
			return err
		}
		if err := sleepCtx(ctx, 100*time.Millisecond); err != nil {
			return err
		}
	}

	return nil
}
