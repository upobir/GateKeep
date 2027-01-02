package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"unicode/utf8"

	"gatekeep/internal/db"
	"gatekeep/internal/mcp"
	"gatekeep/internal/plugin/httpapi"
)

func successfulOutput(raw string) db.ToolCall {
	status := db.ExecutionOK
	return db.ToolCall{ID: 42, Status: db.ToolCallApproved, ExecutionStatus: &status, Result: &raw}
}

func TestOutputDelivery(t *testing.T) {
	tempDir := t.TempDir()
	t.Setenv("TMPDIR", tempDir)
	store := openMCPStore(t)
	srv := &Server{store: store}
	cases := []struct {
		name, raw string
		limit     int
		truncated bool
	}{
		{"unlimited", `{"value":"long output"}`, 0, false},
		{"below", `"abc"`, 6, false},
		{"exact", `"abc"`, 5, false},
		{"above", `"abc"`, 4, true},
		{"unicode exact", `"বাংলা🙂"`, 8, false},
		{"unicode prefix", `"বাংলা🙂"`, 3, true},
		{"object", `{"id":1234567890123456789,"nested":[1,true,null]}`, 10, true},
		{"array", `[1,"two",null]`, 2, true},
		{"null", `null`, 1, true},
		{"preview cap", `"` + strings.Repeat("🙂", 1000) + `"`, 800, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := store.PutSetting(context.Background(), outputLimitKey, strconv.Itoa(tc.limit)); err != nil {
				t.Fatal(err)
			}
			call := storedOutput(t, store, tc.raw)
			output := srv.prepareOutput(call)
			call.Output = &output
			if err := store.UpdateToolCall(context.Background(), call); err != nil {
				t.Fatal(err)
			}
			// Exercise both MCP encodings: the JSON text and structured content.
			for _, modern := range []bool{false, true} {
				rec := httptest.NewRecorder()
				srv.writeToolDecision(rec, json.RawMessage(`7`), call, modern)
				var wire struct {
					Result struct {
						ResultType string        `json:"resultType"`
						Content    []toolContent `json:"content"`
						Structured mcp.Outcome   `json:"structuredContent"`
						IsError    bool          `json:"isError"`
					} `json:"result"`
				}
				if err := json.Unmarshal(rec.Body.Bytes(), &wire); err != nil {
					t.Fatal(err)
				}
				got := wire.Result.Structured
				if wire.Result.IsError || !got.OK || got.Truncated != tc.truncated {
					t.Fatalf("outcome = %+v", got)
				}
				if (wire.Result.ResultType == "complete") != modern {
					t.Fatal("incorrect resultType")
				}
				if len(wire.Result.Content) != 1 || wire.Result.Content[0].Text != got.JSON() {
					t.Fatal("text and structured content differ")
				}
				if !tc.truncated {
					if got.FilePath != "" || got.Preview != "" {
						t.Fatal("inline result includes file metadata")
					}
					continue
				}
				if got.Result != nil || got.TotalCharacters != utf8.RuneCountInString(tc.raw) {
					t.Fatalf("truncation = %+v", got)
				}
				wantPreview := string([]rune(tc.raw)[:min(tc.limit, 500)])
				if got.Preview != wantPreview || !utf8.ValidString(got.Preview) {
					t.Fatal("incorrect Unicode prefix")
				}
				if !filepath.IsAbs(got.FilePath) || filepath.Dir(got.FilePath) != filepath.Join(tempDir, "gatekeep", "outputs") || !strings.HasPrefix(filepath.Base(got.FilePath), strconv.FormatInt(call.ID, 10)+"_") || filepath.Ext(got.FilePath) != ".json" {
					t.Fatalf("path = %q", got.FilePath)
				}
				raw, err := os.ReadFile(got.FilePath)
				if err != nil {
					t.Fatal(err)
				}
				if string(raw) != tc.raw || !json.Valid(raw) {
					t.Fatal("file did not preserve the exact inner result")
				}
				info, err := os.Stat(got.FilePath)
				if err != nil || info.Mode().Perm() != 0600 {
					t.Fatalf("file permissions: %v, %v", info, err)
				}
			}
			if *call.Result != tc.raw {
				t.Fatal("stored result changed")
			}
		})
	}
	info, err := os.Stat(filepath.Join(tempDir, "gatekeep", "outputs"))
	if err != nil || info.Mode().Perm() != 0700 {
		t.Fatalf("directory permissions: %v, %v", info, err)
	}
}

func TestOutputNotExportedWithoutSharedSuccess(t *testing.T) {
	tempDir := t.TempDir()
	t.Setenv("TMPDIR", tempDir)
	store := openMCPStore(t)
	srv := &Server{store: store}
	if _, err := store.PutSetting(context.Background(), outputLimitKey, "1"); err != nil {
		t.Fatal(err)
	}
	for _, status := range []string{db.ToolCallReview, db.ToolCallRejected, db.ToolCallCancelled, db.ToolCallExpired} {
		call := successfulOutput(`{"secret":"withheld"}`)
		call.Status = status
		got := srv.clientOutcome(call, decisionOutcome(call))
		if got.Truncated || got.FilePath != "" {
			t.Fatalf("exported status %s", status)
		}
	}
	call := successfulOutput(`long command failure`)
	failed := db.ExecutionError
	call.ExecutionStatus = &failed
	got := srv.clientOutcome(call, decisionOutcome(call))
	if got.Truncated || got.Error != *call.Result {
		t.Fatalf("failure = %+v", got)
	}
	if _, err := os.Stat(filepath.Join(tempDir, "gatekeep")); !os.IsNotExist(err) {
		t.Fatal("unexpected exported output")
	}
}

func TestOutputWriteFailureReturnsFullResult(t *testing.T) {
	tempDir := t.TempDir()
	t.Setenv("TMPDIR", tempDir)
	// A file obstructing the output directory makes export fail deterministically.
	if err := os.WriteFile(filepath.Join(tempDir, "gatekeep"), []byte("blocked"), 0600); err != nil {
		t.Fatal(err)
	}
	store := openMCPStore(t)
	srv := &Server{store: store}
	if _, err := store.PutSetting(context.Background(), outputLimitKey, "1"); err != nil {
		t.Fatal(err)
	}
	call := storedOutput(t, store, `{"number":1234567890123456789}`)
	output := srv.prepareOutput(call)
	call.Output = &output
	got := srv.clientOutcome(call, decisionOutcome(call))
	if got.Truncated || got.FilePath != "" || got.JSON() != `{"ok":true,"kind":"tool_call_successful","result":{"number":1234567890123456789}}` {
		t.Fatalf("fallback = %s", got.JSON())
	}
}

func TestOutputFilesAreUnique(t *testing.T) {
	tempDir := t.TempDir()
	first, err := saveOutput(tempDir, 42, `"one"`)
	if err != nil {
		t.Fatal(err)
	}
	second, err := saveOutput(tempDir, 42, `"two"`)
	if err != nil {
		t.Fatal(err)
	}
	if first == second {
		t.Fatal("output file overwritten")
	}
}

func TestOutputLimitSetting(t *testing.T) {
	store := openMCPStore(t)
	srv := startMCPServer(t, store)
	client := unlockedClient(t, srv)
	endpoint := srv.URL() + "/api/settings/output-limit"
	if getJSON(t, client, endpoint)["characters"] != float64(defaultOutputLimit) {
		t.Fatal("default should be 20,000 characters")
	}
	for _, limit := range []int{1000, 0} {
		body := putJSON(t, client, endpoint, `{"characters":`+strconv.Itoa(limit)+`}`)
		if body["characters"] != float64(limit) || getJSON(t, client, endpoint)["characters"] != float64(limit) {
			t.Fatal("limit not persisted")
		}
	}
	for _, body := range []string{`{}`, `{"characters":null}`, `{"characters":-1}`, `{"characters":1.5}`, `{"characters":"100"}`} {
		req, err := http.NewRequest(http.MethodPut, endpoint, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("accepted %s: %d", body, resp.StatusCode)
		}
	}
}

func storedOutput(t *testing.T, store *db.Store, raw string) db.ToolCall {
	t.Helper()
	call := successfulOutput(raw)
	call.ID = 0
	call.ResourceName, call.HarnessName, call.Command, call.Reason = "local", "test", "query", "test output"
	call, err := store.CreateToolCall(context.Background(), call)
	if err != nil {
		t.Fatal(err)
	}
	return call
}

func TestOutputReviewAndSentViewsUseSamePath(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	ctx := context.Background()
	for _, review := range []bool{true, false} {
		t.Run(strconv.FormatBool(review), func(t *testing.T) {
			store := openMCPStore(t)
			srv := &Server{store: store}
			if _, err := store.PutSetting(ctx, outputLimitKey, "5"); err != nil {
				t.Fatal(err)
			}
			call := storedOutput(t, store, `null`)
			value := map[string]any{"password": "*****", "items": []int{1, 2, 3}}
			var err error
			if review {
				call, err = srv.holdResult(call, value, nil)
			} else {
				call, err = srv.finishExecution(call, value, nil)
			}
			if err != nil {
				t.Fatal(err)
			}
			view := srv.presentApproval(ctx, call)
			if !view.Truncated || view.ResultFilePath == "" || view.Result != *call.Result {
				t.Fatalf("ready view = %+v", view)
			}
			path := view.ResultFilePath
			raw, err := os.ReadFile(path)
			if err != nil || string(raw) != *call.Result {
				t.Fatalf("prepared file = %s, %v", raw, err)
			}
			// Changing settings after review must not change the path the user saw.
			if _, err := store.PutSetting(ctx, outputLimitKey, "0"); err != nil {
				t.Fatal(err)
			}
			if review {
				call, err = store.FinishReview(ctx, call.ID, db.DecisionApprove, "")
				if err != nil {
					t.Fatal(err)
				}
			}
			outcome := srv.clientOutcome(call, decisionOutcome(call))
			if !outcome.Truncated || outcome.FilePath != path {
				t.Fatalf("client = %+v", outcome)
			}
			// A new server instance reads persisted delivery data for queue/history.
			fresh := &Server{store: store}
			persisted, err := store.GetToolCall(ctx, call.ID)
			if err != nil {
				t.Fatal(err)
			}
			sentView := fresh.presentApproval(ctx, persisted)
			if !sentView.Truncated || sentView.ResultFilePath != outcome.FilePath || sentView.Result != *call.Result {
				t.Fatalf("sent view = %+v", sentView)
			}
			// Withheld results must not be labelled as sent/truncated in history.
			call.Status = db.ToolCallRejected
			rejected := fresh.presentApproval(ctx, call)
			if rejected.Truncated || rejected.ResultFilePath != "" {
				t.Fatal("rejected result shown as sent")
			}
		})
	}
}

func TestOutputFilePreservesPluginMasking(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	const secret = "saved-secret-value"
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"auth": r.Header.Get("Authorization"), "payload": strings.Repeat("x", 100)})
	}))
	defer upstream.Close()
	value, err := (httpapi.Plugin{}).Execute(context.Background(), `{"method":"GET","path":"/"}`, map[string]string{"host": strings.TrimPrefix(upstream.URL, "http://"), "auth": "bearer"}, map[string]string{"token": secret}, nil)
	if err != nil {
		t.Fatal(err)
	}
	store := openMCPStore(t)
	srv := &Server{store: store}
	if _, err := store.PutSetting(context.Background(), outputLimitKey, "50"); err != nil {
		t.Fatal(err)
	}
	call := storedOutput(t, store, `null`)
	call, err = srv.finishExecution(call, value, nil)
	if err != nil {
		t.Fatal(err)
	}
	outcome := srv.clientOutcome(call, decisionOutcome(call))
	raw, err := os.ReadFile(outcome.FilePath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), secret) || !strings.Contains(string(raw), "Bearer *****") || strings.Contains(outcome.Preview, secret) {
		t.Fatal("saved output did not preserve plugin masking")
	}
	view := srv.presentApproval(context.Background(), call)
	if strings.Contains(view.Result, secret) || !view.Truncated || view.ResultFilePath != outcome.FilePath {
		t.Fatal("UI did not preserve masked result and delivery path")
	}
}

func TestSavedOutputOpensNativeApp(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	ctx := context.Background()
	store := openMCPStore(t)
	srv := startMCPServer(t, store)
	client := unlockedClient(t, srv)
	opened := make(chan string, 4)
	var failOpen atomic.Bool
	srv.openOutput = func(_ context.Context, path string) error {
		if failOpen.Load() {
			return errors.New("cannot launch app")
		}
		opened <- path
		return nil
	}
	if _, err := store.PutSetting(ctx, outputLimitKey, "1"); err != nil {
		t.Fatal(err)
	}
	call := storedOutput(t, store, `null`)
	call, err := srv.holdResult(call, map[string]string{"value": "বাংলা🙂", "secret": "*****"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	endpoint := srv.URL() + "/api/approvals/" + strconv.FormatInt(call.ID, 10) + "/output/open"
	locked, err := uiClient(0).Post(endpoint, "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	locked.Body.Close()
	if locked.StatusCode != http.StatusUnauthorized {
		t.Fatalf("locked access = %d", locked.StatusCode)
	}
	for _, status := range []string{db.ToolCallReview, db.ToolCallApproved} {
		if status == db.ToolCallApproved {
			call, err = store.FinishReview(ctx, call.ID, db.DecisionApprove, "")
			if err != nil {
				t.Fatal(err)
			}
		}
		resp, err := client.Post(endpoint, "application/json", nil)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusNoContent {
			t.Fatalf("native open (%s): status=%d", status, resp.StatusCode)
		}
		select {
		case path := <-opened:
			if path != call.Output.FilePath {
				t.Fatalf("opened %q instead of %q", path, call.Output.FilePath)
			}
		default:
			t.Fatal("native opener was not called")
		}

	}
	failOpen.Store(true)
	failed, err := client.Post(endpoint, "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	failed.Body.Close()
	if failed.StatusCode != http.StatusInternalServerError {
		t.Fatalf("native opener failure = %d", failed.StatusCode)
	}
	failOpen.Store(false)
	if err := os.Remove(call.Output.FilePath); err != nil {
		t.Fatal(err)
	}
	missing, err := client.Post(endpoint, "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	missing.Body.Close()
	if missing.StatusCode != http.StatusNotFound {
		t.Fatalf("missing file = %d", missing.StatusCode)
	}
	for _, rejected := range []bool{false, true} {
		next := storedOutput(t, store, `"inline"`)
		if rejected {
			next.Status = db.ToolCallRejected
			next.Output = call.Output
			if err := store.UpdateToolCall(ctx, next); err != nil {
				t.Fatal(err)
			}
		}
		resp, err := client.Post(srv.URL()+"/api/approvals/"+strconv.FormatInt(next.ID, 10)+"/output/open", "application/json", nil)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("unavailable result = %d", resp.StatusCode)
		}
	}
}
