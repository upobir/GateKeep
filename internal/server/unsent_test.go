package server

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gatekeep/internal/db"
)

const mockError = "something went wrong"

// reviewBench has a resource named local, and an output limit that makes every
// result large enough to need a file.
func reviewBench(t *testing.T) *tamperBench {
	t.Helper()
	t.Setenv("TMPDIR", t.TempDir())
	b := newTamperBench(t)
	b.addMock("local", "ok")
	if _, err := b.store.PutSetting(context.Background(), outputLimitKey, "1"); err != nil {
		t.Fatal(err)
	}
	return b
}

func (b *tamperBench) seeResults(id int64) approvalView {
	b.t.Helper()
	var view approvalView
	if code := b.send(http.MethodPost, fmt.Sprintf("/api/approvals/%d/results", id), "", &view); code != http.StatusOK || view.Status != db.ToolCallReview {
		b.t.Fatalf("see results = %d %+v", code, view)
	}
	return view
}

func (b *tamperBench) outputFiles() []string {
	b.t.Helper()
	files, err := filepath.Glob(filepath.Join(os.TempDir(), "gatekeep", "outputs", "*"))
	if err != nil {
		b.t.Fatal(err)
	}
	return files
}

// wantNothingStored checks the row, the raw database files and the output folder.
func (b *tamperBench) wantNothingStored(id int64) {
	b.t.Helper()
	var unset bool
	if err := b.raw.QueryRow(`SELECT result IS NULL AND output_file_path IS NULL AND output_preview = '' AND output_characters = 0 FROM tool_calls WHERE id = ?`, id).Scan(&unset); err != nil {
		b.t.Fatal(err)
	}
	if !unset {
		b.t.Fatal("an unsent result was stored")
	}
	var path string
	if err := b.raw.QueryRow(`SELECT file FROM pragma_database_list WHERE name = 'main'`).Scan(&path); err != nil {
		b.t.Fatal(err)
	}
	for _, suffix := range []string{"", "-wal"} {
		raw, err := os.ReadFile(path + suffix)
		if err != nil {
			b.t.Fatal(err)
		}
		if strings.Contains(string(raw), mockError) {
			b.t.Fatalf("an unsent error is in the database file %q", suffix)
		}
	}
	if files := b.outputFiles(); len(files) != 0 {
		b.t.Fatalf("an unsent result was written to %v", files)
	}
}

func TestRejectedResultIsNeverStored(t *testing.T) {
	for _, command := range []string{"ping", "break"} {
		t.Run(command, func(t *testing.T) {
			b := reviewBench(t)
			id, done := b.ask(command)
			view := b.seeResults(id)
			if view.Result == "" || view.ResultFilePath != "" || view.Truncated != (command == "ping") {
				t.Fatalf("review = %+v", view)
			}
			b.wantNothingStored(id)
			var listed []approvalView
			b.send(http.MethodGet, "/api/approvals", "", &listed)
			if len(listed) != 1 || listed[0].Result != view.Result {
				t.Fatalf("the user cannot read the result: %+v", listed)
			}
			if code := b.send(http.MethodPost, fmt.Sprintf("/api/approvals/%d/output/open", id), "", nil); code != http.StatusNotFound {
				t.Fatalf("open during review = %d", code)
			}

			var rejected approvalView
			if code := b.send(http.MethodPost, fmt.Sprintf("/api/approvals/%d/reject", id), `{"reason":"private"}`, &rejected); code != http.StatusOK || rejected.Result != "" || rejected.Decision != db.DecisionReject || rejected.ExecutionStatus == "" {
				t.Fatalf("reject = %d %+v", code, rejected)
			}
			if outcome := <-done; !outcome.isError || strings.Contains(outcome.text, mockError) || !strings.Contains(outcome.text, "private") {
				t.Fatalf("outcome = %+v", outcome)
			}
			b.wantNothingStored(id)
		})
	}
}

func TestSentResultIsStoredOnce(t *testing.T) {
	b := reviewBench(t)
	id, done := b.ask("ping")
	b.seeResults(id)
	// The user was told how the result will be delivered, so a new limit does not apply.
	if _, err := b.store.PutSetting(context.Background(), outputLimitKey, "0"); err != nil {
		t.Fatal(err)
	}
	path := fmt.Sprintf("/api/approvals/%d/send", id)
	codes := make(chan int, 2)
	for range 2 {
		go func() { codes <- b.send(http.MethodPost, path, "", nil) }()
	}
	if first, second := <-codes, <-codes; first+second != http.StatusOK+http.StatusConflict {
		t.Fatalf("two sends = %d, %d", first, second)
	}
	files := b.outputFiles()
	if len(files) != 1 {
		t.Fatalf("files = %v", files)
	}
	if outcome := <-done; outcome.isError || !strings.Contains(outcome.text, files[0]) {
		t.Fatalf("outcome = %+v", outcome)
	}
	stored, err := b.store.GetToolCall(context.Background(), id)
	if err != nil || stored.Result == nil || *stored.Result != "true" || stored.Output == nil || stored.Output.FilePath != files[0] {
		t.Fatalf("stored = %+v, %v", stored, err)
	}
}

func TestSentErrorReachesTheAgent(t *testing.T) {
	b := reviewBench(t)
	id, done := b.ask("break")
	b.seeResults(id)
	if code := b.send(http.MethodPost, fmt.Sprintf("/api/approvals/%d/send", id), "", nil); code != http.StatusOK {
		t.Fatalf("send = %d", code)
	}
	if outcome := <-done; !outcome.isError || !strings.Contains(outcome.text, mockError) {
		t.Fatalf("outcome = %+v", outcome)
	}
}

// Another program cannot change the result the user reads or sends.
func TestEditedReviewKeepsTheRealResult(t *testing.T) {
	b := reviewBench(t)
	id, done := b.ask("ping")
	b.exec(`UPDATE tool_calls SET status = 'review', execution_status = 'ok', result = '"forged"' WHERE id = ?`, id)
	var forged approvalView
	b.send(http.MethodGet, fmt.Sprintf("/api/approvals/%d", id), "", &forged)
	if forged.Result != "" {
		t.Fatalf("forged review = %+v", forged)
	}
	if code := b.send(http.MethodPost, fmt.Sprintf("/api/approvals/%d/send", id), "", nil); code != http.StatusConflict {
		t.Fatalf("send before running = %d", code)
	}
	b.exec(`UPDATE tool_calls SET status = 'pending' WHERE id = ?`, id)

	b.seeResults(id)
	b.exec(`UPDATE tool_calls SET execution_status = 'error', result = '"forged"', output_file_path = '/forged' WHERE id = ?`, id)
	var shown approvalView
	b.send(http.MethodGet, fmt.Sprintf("/api/approvals/%d", id), "", &shown)
	if shown.Result != "true" || shown.ExecutionStatus != db.ExecutionOK {
		t.Fatalf("shown = %+v", shown)
	}
	if code := b.send(http.MethodPost, fmt.Sprintf("/api/approvals/%d/send", id), "", nil); code != http.StatusOK {
		t.Fatalf("send = %d", code)
	}
	if outcome := <-done; outcome.isError || strings.Contains(outcome.text, "forged") {
		t.Fatalf("outcome = %+v", outcome)
	}
}

func TestResultIsDiscardedWhenTheAgentLeaves(t *testing.T) {
	b := reviewBench(t)
	ctx, leave := context.WithCancel(context.Background())
	defer leave()
	body := `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"mock","arguments":{"resource":"local","command":"break","reason":"leaving"}}}`
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, b.srv.URL()+"/mcp", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("MCP-Protocol-Version", "2025-11-25")
	req.Header.Set("Mcp-Session-Id", b.session)
	gone := make(chan struct{})
	go func() {
		defer close(gone)
		if resp, err := http.DefaultClient.Do(req); err == nil {
			resp.Body.Close()
		}
	}()
	waitPendingCommand(t, b.store, "break")
	pending, err := b.store.ListPendingToolCalls(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	id := pending[0].ID
	b.seeResults(id)
	leave()
	<-gone
	waitUntil(t, func() bool {
		_, held := b.srv.heldResult(id)
		return !held
	})
	stored, err := b.store.GetToolCall(context.Background(), id)
	if err != nil || stored.Status != db.ToolCallExpired {
		t.Fatalf("stored = %+v, %v", stored, err)
	}
	b.wantNothingStored(id)
}

// Older versions stored the result before the user decided.
func TestRestartClearsResultsLeftInReview(t *testing.T) {
	store := openMCPStore(t)
	call := storedOutput(t, store, `"left behind"`)
	call.Status = db.ToolCallReview
	call.Output = &db.ToolCallOutput{FilePath: "/old/file", Preview: "left", TotalCharacters: 13}
	if err := store.UpdateToolCall(context.Background(), call); err != nil {
		t.Fatal(err)
	}
	startMCPServer(t, store)
	stored, err := store.GetToolCall(context.Background(), call.ID)
	if err != nil || stored.Status != db.ToolCallExpired || stored.Result != nil || stored.Output != nil {
		t.Fatalf("stored = %+v, %v", stored, err)
	}
}

func waitUntil(t *testing.T, ready func() bool) {
	t.Helper()
	for range 200 {
		if ready() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("timed out")
}
