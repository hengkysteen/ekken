package workflow

import (
	"testing"

	"ekken/internal/db"
)

func TestRepository_DeleteWorkflowCleansNodeTables(t *testing.T) {
	database, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("db.Open failed: %v", err)
	}
	defer database.Close()

	repo := NewRepository(database)
	if err := repo.SaveWorkflow("wf-1", "WF 1", `{}`, ""); err != nil {
		t.Fatalf("SaveWorkflow wf-1: %v", err)
	}
	if err := repo.SaveWorkflow("wf-2", "WF 2", `{}`, ""); err != nil {
		t.Fatalf("SaveWorkflow wf-2: %v", err)
	}

	// Create workflow-scoped node_* tables, a non-scoped node_* table, and an unrelated table.
	setupSQL := []string{
		`CREATE TABLE node_llm (id INTEGER PRIMARY KEY AUTOINCREMENT, workflow_id TEXT NOT NULL, content TEXT NOT NULL)`,
		`CREATE TABLE node_cache (id INTEGER PRIMARY KEY AUTOINCREMENT, workflow_id TEXT NOT NULL, val TEXT NOT NULL)`,
		`CREATE TABLE node_global (id INTEGER PRIMARY KEY AUTOINCREMENT, key TEXT NOT NULL)`,
		`CREATE TABLE other_records (id INTEGER PRIMARY KEY AUTOINCREMENT, workflow_id TEXT NOT NULL)`,
		`INSERT INTO node_llm (workflow_id, content) VALUES ('wf-1', 'a'), ('wf-1', 'b'), ('wf-2', 'c')`,
		`INSERT INTO node_cache (workflow_id, val) VALUES ('wf-1', 'x'), ('wf-2', 'y')`,
		`INSERT INTO node_global (key) VALUES ('keep-me')`,
		`INSERT INTO other_records (workflow_id) VALUES ('wf-1')`,
	}
	for _, q := range setupSQL {
		if _, err := database.Conn().Exec(q); err != nil {
			t.Fatalf("exec %q: %v", q, err)
		}
	}

	// Deleting a missing workflow must fail and leave tables intact.
	if err := repo.DeleteWorkflow("wf-missing"); err == nil {
		t.Fatal("expected error when deleting non-existent workflow")
	}

	// Delete wf-1: must clean node_llm and node_cache for wf-1 only.
	if err := repo.DeleteWorkflow("wf-1"); err != nil {
		t.Fatalf("DeleteWorkflow wf-1: %v", err)
	}

	countRows := func(table string) int {
		t.Helper()
		var n int
		if err := database.Conn().QueryRow(`SELECT COUNT(*) FROM ` + table).Scan(&n); err != nil {
			t.Fatalf("count %s: %v", table, err)
		}
		return n
	}

	if got := countRows("node_llm"); got != 1 {
		t.Fatalf("node_llm count after deleting wf-1 = %d, want 1 (wf-2 only)", got)
	}
	if got := countRows("node_cache"); got != 1 {
		t.Fatalf("node_cache count after deleting wf-1 = %d, want 1 (wf-2 only)", got)
	}
	if got := countRows("node_global"); got != 1 {
		t.Fatalf("node_global count = %d, want 1 (untouched)", got)
	}
	if got := countRows("other_records"); got != 1 {
		t.Fatalf("other_records count = %d, want 1 (untouched)", got)
	}

	// DeleteAllWorkflows: must clean remaining workflow-scoped node_* tables too.
	if err := repo.DeleteAllWorkflows(); err != nil {
		t.Fatalf("DeleteAllWorkflows: %v", err)
	}
	if got := countRows("workflows"); got != 0 {
		t.Fatalf("workflows count after DeleteAll = %d, want 0", got)
	}
	if got := countRows("node_llm"); got != 0 {
		t.Fatalf("node_llm count after DeleteAll = %d, want 0", got)
	}
	if got := countRows("node_cache"); got != 0 {
		t.Fatalf("node_cache count after DeleteAll = %d, want 0", got)
	}
	if got := countRows("node_global"); got != 1 {
		t.Fatalf("node_global count after DeleteAll = %d, want 1 (untouched)", got)
	}
	if got := countRows("other_records"); got != 1 {
		t.Fatalf("other_records count after DeleteAll = %d, want 1 (untouched)", got)
	}
}
