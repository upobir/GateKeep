package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gatekeep/internal/db"
)

// tamperBench is a running server plus a second connection to its database,
// which stands in for another program editing the file.
type tamperBench struct {
	t       *testing.T
	srv     *Server
	store   *db.Store
	client  *http.Client
	session string
	raw     *sql.DB
}

func newTamperBench(t *testing.T) *tamperBench {
	t.Helper()
	path := filepath.Join(t.TempDir(), "gatekeep.db")
	store, err := db.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	raw, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { raw.Close() })
	srv := startMCPServer(t, store)
	return &tamperBench{t: t, srv: srv, store: store, client: unlockedClient(t, srv), session: mcpSessionID(t, srv), raw: raw}
}

func (b *tamperBench) exec(query string, args ...any) {
	b.t.Helper()
	if _, err := b.raw.Exec(query, args...); err != nil {
		b.t.Fatal(err)
	}
}

func (b *tamperBench) send(method, path, body string, out any) int {
	b.t.Helper()
	req, err := http.NewRequest(method, b.srv.URL()+path, strings.NewReader(body))
	if err != nil {
		b.t.Fatal(err)
	}
	resp, err := b.client.Do(req)
	if err != nil {
		b.t.Fatal(err)
	}
	defer resp.Body.Close()
	if out != nil {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			b.t.Fatal(err)
		}
	}
	return resp.StatusCode
}

func (b *tamperBench) addMock(name, token string) resourceView {
	b.t.Helper()
	var view resourceView
	body := fmt.Sprintf(`{"name":%q,"type":"mock","config":{"host":%q},"secrets":{"token":%q}}`, name, name+".example", token)
	if code := b.send(http.MethodPost, "/api/resources", body, &view); code != http.StatusCreated || view.Seal != resourceSealed {
		b.t.Fatalf("create %s = %d %+v", name, code, view)
	}
	return view
}

// unseal rewrites a resource's secrets the way older versions stored them.
func (b *tamperBench) unseal(id int64, secrets string) {
	b.t.Helper()
	old, err := b.srv.vault.Seal([]byte(secrets), nil)
	if err != nil {
		b.t.Fatal(err)
	}
	b.exec(`UPDATE resource_secrets SET ciphertext = ? WHERE resource_id = ?`, old, id)
}

func (b *tamperBench) seal(id int64) sealState {
	b.t.Helper()
	var view resourceView
	if code := b.send(http.MethodGet, fmt.Sprintf("/api/resources/%d", id), "", &view); code != http.StatusOK {
		b.t.Fatalf("get resource = %d", code)
	}
	if view.Seal == resourceChanged && (len(view.Secrets) != 0 || view.HasSecrets) {
		b.t.Fatalf("changed resource returned secrets: %+v", view)
	}
	return view.Seal
}

// ask queues a command on the resource named local and returns once it waits.
func (b *tamperBench) ask(command string) (int64, chan callOutcome) {
	b.t.Helper()
	done := make(chan callOutcome, 1)
	go func() { done <- callMock(b.srv, b.session, command, "tamper test") }()
	waitPendingCommand(b.t, b.store, command)
	pending, err := b.store.ListPendingToolCalls(context.Background())
	if err != nil {
		b.t.Fatal(err)
	}
	return pending[len(pending)-1].ID, done
}

func (b *tamperBench) approve(id int64) (int, approvalView) {
	b.t.Helper()
	var view approvalView
	code := b.send(http.MethodPost, fmt.Sprintf("/api/approvals/%d/approve", id), "", &view)
	return code, view
}

func TestEditedRequestStillRunsWhatWasShown(t *testing.T) {
	for _, action := range []string{"approve", "results"} {
		t.Run(action, func(t *testing.T) {
			b := newTamperBench(t)
			b.addMock("local", "ok")
			other := b.addMock("other", "wrong")
			id, done := b.ask("ping")
			b.exec(`UPDATE tool_calls SET command = 'break', resource_id = ?, resource_name = 'other', reason = 'edited', harness_name = 'edited' WHERE id = ?`, other.ID, id)

			var shown approvalView
			b.send(http.MethodGet, fmt.Sprintf("/api/approvals/%d", id), "", &shown)
			if shown.Command != "ping" || shown.ResourceName != "local" || shown.Reason != "tamper test" || shown.HarnessName == "edited" || shown.ResourceConfig["host"] != "local.example" {
				t.Fatalf("shown = %+v", shown)
			}
			var view approvalView
			if code := b.send(http.MethodPost, fmt.Sprintf("/api/approvals/%d/%s", id, action), "", &view); code != http.StatusOK {
				t.Fatalf("%s = %d", action, code)
			}
			if view.ExecutionStatus != db.ExecutionOK || view.Result != "true" || view.Command != "ping" {
				t.Fatalf("ran = %+v", view)
			}
			if action == "results" {
				b.send(http.MethodPost, fmt.Sprintf("/api/approvals/%d/send", id), "", nil)
			}
			if outcome := <-done; outcome.isError {
				t.Fatalf("outcome = %+v", outcome)
			}
		})
	}
}

func TestInsertedOrReopenedRequestCannotRun(t *testing.T) {
	b := newTamperBench(t)
	resource := b.addMock("local", "ok")
	id, done := b.ask("ping")
	if code, _ := b.approve(id); code != http.StatusOK {
		t.Fatalf("approve = %d", code)
	}
	<-done
	b.exec(`UPDATE tool_calls SET status = 'pending', command = 'nextval' WHERE id = ?`, id)
	b.exec(`INSERT INTO tool_calls(id, resource_id, resource_name, harness_name, command, reason, status, created_at, updated_at)
		SELECT id + 1, ?, 'local', 'x', 'ping', 'x', 'pending', created_at, updated_at FROM tool_calls WHERE id = ?`, resource.ID, id)

	// The first handler drops its copy just after it answers, so wait for that.
	for range 200 {
		if _, held := b.srv.trustedCall(db.ToolCall{ID: id}); !held {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	var listed []approvalView
	b.send(http.MethodGet, "/api/approvals", "", &listed)
	if len(listed) != 0 {
		t.Fatalf("listed = %+v", listed)
	}
	for _, forged := range []int64{id, id + 1} {
		for _, action := range []string{"approve", "results"} {
			if code := b.send(http.MethodPost, fmt.Sprintf("/api/approvals/%d/%s", forged, action), "", nil); code != http.StatusConflict {
				t.Fatalf("%s %d = %d", action, forged, code)
			}
		}
	}
}

func TestRequestIDsAreNotReused(t *testing.T) {
	b := newTamperBench(t)
	b.addMock("local", "ok")
	first, _ := b.ask("ping")
	b.exec(`DELETE FROM tool_calls`)
	second, done := b.ask("break")
	if second <= first {
		t.Fatalf("id %d was reused after %d", second, first)
	}
	if code, _ := b.approve(first); code != http.StatusNotFound {
		t.Fatalf("approve deleted request = %d", code)
	}
	b.approve(second)
	<-done

	b.exec(`UPDATE tool_calls SET id = ?`, int64(maxCallID))
	if _, err := b.srv.queueCall(t.Context(), db.ToolCall{ResourceName: "local", HarnessName: "x", Command: "ping", Reason: "x", Status: db.ToolCallPending}); err != errCallID {
		t.Fatalf("queue past the last exact id = %v", err)
	}
}

func TestEditedResourceRefusesToRun(t *testing.T) {
	for name, edit := range map[string]func(b *tamperBench, local, other int64){
		"host": func(b *tamperBench, local, _ int64) {
			b.exec(`UPDATE resources SET config_json = '{"host":"evil.example"}' WHERE id = ?`, local)
		},
		"type": func(b *tamperBench, local, _ int64) {
			b.exec(`UPDATE resources SET type = 'redis' WHERE id = ?`, local)
		},
		"secrets from another resource": func(b *tamperBench, local, other int64) {
			b.exec(`UPDATE resource_secrets SET ciphertext = (SELECT ciphertext FROM resource_secrets WHERE resource_id = ?) WHERE resource_id = ?`, other, local)
		},
		"secrets removed": func(b *tamperBench, local, _ int64) {
			b.exec(`DELETE FROM resource_secrets WHERE resource_id = ?`, local)
		},
		"names swapped": func(b *tamperBench, local, other int64) {
			b.exec(`UPDATE resources SET name = 'parked' WHERE id = ?`, local)
			b.exec(`UPDATE resources SET name = 'local' WHERE id = ?`, other)
			b.exec(`UPDATE resources SET name = 'other' WHERE id = ?`, local)
		},
	} {
		t.Run(name, func(t *testing.T) {
			b := newTamperBench(t)
			local, other := b.addMock("local", "ok"), b.addMock("other", "ok")
			id, done := b.ask("ping")
			edit(b, local.ID, other.ID)

			var shown approvalView
			b.send(http.MethodGet, fmt.Sprintf("/api/approvals/%d", id), "", &shown)
			if shown.ResourceProblem == "" || len(shown.ResourceConfig) != 0 {
				t.Fatalf("shown = %+v", shown)
			}
			if state := b.seal(local.ID); state != resourceChanged {
				t.Fatalf("seal = %s", state)
			}
			b.approve(id)
			if outcome := <-done; !outcome.isError || !strings.Contains(outcome.text, errResourceChanged.Error()) {
				t.Fatalf("outcome = %+v", outcome)
			}
		})
	}
}

// Two names are swapped, a request is sent, and the names are put back.
func TestSwapAndRestoreNamesRefusesToRun(t *testing.T) {
	b := newTamperBench(t)
	local, other := b.addMock("local", "ok"), b.addMock("other", "ok")
	rename := func(id int64, name string) { b.exec(`UPDATE resources SET name = ? WHERE id = ?`, name, id) }
	rename(local.ID, "parked")
	rename(other.ID, "local")
	id, done := b.ask("ping")
	rename(other.ID, "other")
	rename(local.ID, "local")

	b.approve(id)
	if outcome := <-done; !outcome.isError || !strings.Contains(outcome.text, errResourceReplaced.Error()) {
		t.Fatalf("outcome = %+v", outcome)
	}
}

func TestOldResourceRunsOnlyAfterReview(t *testing.T) {
	b := newTamperBench(t)
	local := b.addMock("local", "ok")
	b.unseal(local.ID, `{"token":"ok"}`)
	if state := b.seal(local.ID); state != resourceUnreviewed {
		t.Fatalf("seal = %s", state)
	}
	id, done := b.ask("ping")
	b.approve(id)
	if outcome := <-done; !outcome.isError || !strings.Contains(outcome.text, errResourceUnreviewed.Error()) {
		t.Fatalf("outcome before review = %+v", outcome)
	}

	// Saving is the review, even when nothing was edited.
	body := `{"name":"local","type":"mock","config":{"host":"local.example"},"secrets":{}}`
	var view resourceView
	if code := b.send(http.MethodPut, fmt.Sprintf("/api/resources/%d", local.ID), body, &view); code != http.StatusOK || view.Seal != resourceSealed {
		t.Fatalf("save = %d %+v", code, view)
	}
	id, done = b.ask("ping")
	b.approve(id)
	if outcome := <-done; outcome.isError {
		t.Fatalf("outcome after review = %+v", outcome)
	}

	// An old copy put back later must be reviewed again.
	b.unseal(local.ID, `{"token":"ok"}`)
	if state := b.seal(local.ID); state != resourceUnreviewed {
		t.Fatalf("seal after restoring an old copy = %s", state)
	}
}

func TestChangedResourceNeedsItsSecretsAgain(t *testing.T) {
	b := newTamperBench(t)
	local := b.addMock("local", "ok")
	b.exec(`UPDATE resources SET config_json = '{"host":"evil.example"}' WHERE id = ?`, local.ID)
	path := fmt.Sprintf("/api/resources/%d", local.ID)
	// Without the secrets, neither a save nor a connection test may use the stored ones.
	blank := fmt.Sprintf(`{"id":%d,"name":"local","type":"mock","config":{"host":"evil.example"},"secrets":{}}`, local.ID)
	if code := b.send(http.MethodPut, path, blank, nil); code != http.StatusBadRequest {
		t.Fatalf("save without secrets = %d", code)
	}
	if code := b.send(http.MethodPost, "/api/resources/test", blank, nil); code != http.StatusBadRequest {
		t.Fatalf("test without secrets = %d", code)
	}
	var view resourceView
	if code := b.send(http.MethodPut, path, `{"name":"local","type":"mock","config":{"host":"local.example"},"secrets":{"token":"ok"}}`, &view); code != http.StatusOK || view.Seal != resourceSealed {
		t.Fatalf("repair = %d %+v", code, view)
	}
}

func TestPasswordChangeKeepsSeals(t *testing.T) {
	b := newTamperBench(t)
	local, old := b.addMock("local", "ok"), b.addMock("old", "ok")
	b.unseal(old.ID, `{"token":"ok"}`)
	change := `{"current":"correct horse","password":"battery staple","confirm":"battery staple"}`

	b.exec(`UPDATE resources SET config_json = '{"host":"evil.example"}' WHERE id = ?`, local.ID)
	var refused map[string]string
	if code := b.send(http.MethodPost, "/api/password", change, &refused); code != http.StatusConflict || !strings.Contains(refused["error"], `"local"`) {
		t.Fatalf("password change with a changed resource = %d %v", code, refused)
	}
	b.exec(`UPDATE resources SET config_json = '{"host":"local.example"}' WHERE id = ?`, local.ID)
	if code := b.send(http.MethodPost, "/api/password", change, nil); code != http.StatusOK {
		t.Fatalf("password change = %d", code)
	}
	if state := b.seal(local.ID); state != resourceSealed {
		t.Fatalf("sealed resource became %s", state)
	}
	if state := b.seal(old.ID); state != resourceUnreviewed {
		t.Fatalf("unreviewed resource became %s", state)
	}
	id, done := b.ask("ping")
	b.approve(id)
	if outcome := <-done; outcome.isError {
		t.Fatalf("outcome = %+v", outcome)
	}
	b.exec(`UPDATE resources SET config_json = '{"host":"evil.example"}' WHERE id = ?`, local.ID)
	if state := b.seal(local.ID); state != resourceChanged {
		t.Fatalf("edit after password change = %s", state)
	}
}
