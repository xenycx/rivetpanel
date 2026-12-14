package api

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xenycx/rivetpanel/internal/hostfiles"
	"github.com/xenycx/rivetpanel/internal/service"
)

// Host deletions wait for the person even in Autopilot, a rejection deletes
// nothing, and the panel API tool cannot reach the host file routes.
func TestAIHostDeleteAlwaysAsks(t *testing.T) {
	fp := &fakeProvider{}
	e, ai, admin, _, _ := aiEnv(t, fp)
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "home/u/old"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "home/u/old/big.tar"), make([]byte, 4096), 0o644); err != nil {
		t.Fatal(err)
	}
	hf, err := hostfiles.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { hf.Close() })
	ai.Host = &service.HostAdminService{Files: hf}
	fp.steps = []func(http.ResponseWriter){
		toolStep("a", "host_disk_usage", map[string]any{"path": "/home/u"}),
		toolStep("b", "host_delete", map[string]any{"paths": []string{"/home/u/old"}, "reason": "old backups"}),
		toolStep("c", "panel_api", map[string]any{"method": "DELETE", "path": "/Admin/Host-Files?path=/home/u/old"}),
		textStep("done"),
	}
	chat := newChat(t, admin)
	run := sendChat(t, admin, chat, "auto", "free space", map[string]any{"kind": "page", "path": "/admin/files"})
	var id string
	for i := 0; i < 300 && id == ""; i++ {
		e.db.QueryRow(`SELECT id FROM ai_tool_calls WHERE run_id=? AND approval_state='pending'`, run).Scan(&id)
		if id == "" {
			waitBriefly()
		}
	}
	if id == "" {
		t.Fatal("Autopilot deleted host files without asking")
	}
	admin.mustStatus(204, "POST", "/api/v1/ai/tool-calls/"+id+"/decision", map[string]any{"approve": false})
	waitRun(t, admin, run, "completed", "failed")
	if _, err := os.Stat(filepath.Join(root, "home/u/old/big.tar")); err != nil {
		t.Fatal("deleted after a rejection")
	}
	if res := lastToolResult(fp, 1); !strings.Contains(res, "/home/u/old") {
		t.Fatalf("disk usage: %q", res)
	}
	if res := lastToolResult(fp, 3); !strings.Contains(res, "not reachable through the panel API tool") {
		t.Fatalf("panel_api reached the host file routes: %q", res)
	}
}
