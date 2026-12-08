package server

import "testing"

func TestCodexACPWorkerIsOptIn(t *testing.T) {
	t.Setenv("ARTEX_CODEX_ACP_WORKER", "")
	if codexACPWorkerEnabled() {
		t.Fatal("Codex ACP worker must be disabled by default")
	}
	t.Setenv("ARTEX_CODEX_ACP_WORKER", "1")
	if !codexACPWorkerEnabled() {
		t.Fatal("Codex ACP worker opt-in was not recognized")
	}
}
