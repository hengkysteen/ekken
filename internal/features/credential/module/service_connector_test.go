package module

import (
	"testing"

	"ekken/internal/features/credential"
)

func TestConnectorSessionSnapshot(t *testing.T) {
	if ids, complete := connectorSessions("fixture", nil); !complete || ids == nil || len(ids) != 0 {
		t.Fatal("empty snapshot must encode as an array")
	}
	items := []credential.Credential{
		{Type: "generic"},
		{Type: "connector", Meta: map[string]any{"provider": "other", "session_id": "unrelated"}},
		{Type: "connector", Meta: map[string]any{"provider": "fixture", "session_id": "owned"}},
	}
	if ids, ok := connectorSessions("fixture", items); !ok || len(ids) != 1 || ids[0] != "owned" {
		t.Fatalf("invalid scoped snapshot: %v", ids)
	}
	for _, meta := range []map[string]any{nil, {"provider": "fixture"}, {"provider": "fixture", "session_id": 123}} {
		ids, ok := connectorSessions("fixture", append(items, credential.Credential{Type: "connector", Meta: meta}))
		if ok || len(ids) != 1 || ids[0] != "owned" {
			t.Fatal("incomplete ownership must prevent cleanup without losing known claims")
		}
	}
}
