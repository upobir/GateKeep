package server

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"gatekeep/internal/db"
)

// uiTransport acts like the UI: it sends its own origin, and it keeps the
// session token from setup or unlock for later requests.
type uiTransport struct {
	mu    sync.Mutex
	token string
}

func (u *uiTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Origin", "http://"+r.URL.Host)
	u.mu.Lock()
	if u.token != "" {
		r.Header.Set("Authorization", "Bearer "+u.token)
	}
	u.mu.Unlock()
	resp, err := http.DefaultTransport.RoundTrip(r)
	if err != nil || resp.StatusCode != http.StatusOK || (r.URL.Path != "/api/setup" && r.URL.Path != "/api/unlock") {
		return resp, err
	}
	raw, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		return nil, err
	}
	resp.Body = io.NopCloser(bytes.NewReader(raw))
	var body struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		return nil, err
	}
	u.mu.Lock()
	u.token = body.Token
	u.mu.Unlock()
	return resp, nil
}

func uiClient(timeout time.Duration) *http.Client {
	return &http.Client{Timeout: timeout, Transport: &uiTransport{}}
}

func clientToken(client *http.Client) string {
	return client.Transport.(*uiTransport).token
}

func TestGuardChecksHostAndOrigin(t *testing.T) {
	store := openMCPStore(t)
	srv := startMCPServer(t, store)
	token := clientToken(unlockedClient(t, srv))
	own := srv.URL()
	address := strings.TrimPrefix(own, "http://")
	local := strings.Replace(address, "127.0.0.1", "localhost", 1)

	for _, tc := range []struct {
		name, method, path, host, origin string
		want                             int
	}{
		{"read without origin", http.MethodGet, "/api/approvals", address, "", http.StatusOK},
		{"read with own origin", http.MethodGet, "/api/approvals", address, own, http.StatusOK},
		{"read from another port", http.MethodGet, "/api/approvals", address, "http://127.0.0.1:3000", http.StatusForbidden},
		{"read from an opaque origin", http.MethodGet, "/api/approvals", address, "null", http.StatusForbidden},
		{"read with rebound host", http.MethodGet, "/api/approvals", "evil.example", "", http.StatusForbidden},
		{"read through localhost", http.MethodGet, "/api/approvals", local, "", http.StatusForbidden},
		{"write with own origin", http.MethodPost, "/api/approvals/999/approve", address, own, http.StatusNotFound},
		{"write without origin", http.MethodPost, "/api/approvals/999/approve", address, "", http.StatusForbidden},
		{"write from another port", http.MethodPost, "/api/approvals/999/approve", address, "http://127.0.0.1:3000", http.StatusForbidden},
		{"write with a longer origin", http.MethodPost, "/api/approvals/999/approve", address, own + "0", http.StatusForbidden},
		{"unlock from another port", http.MethodPost, "/api/unlock", address, "http://127.0.0.1:3000", http.StatusForbidden},
		{"unlock without origin", http.MethodPost, "/api/unlock", address, "", http.StatusForbidden},
		{"version with rebound host", http.MethodGet, "/api/version", "evil.example", "", http.StatusForbidden},
		{"page with rebound host", http.MethodGet, "/", "evil.example", "", http.StatusForbidden},
		{"page", http.MethodGet, "/approval/1", address, "", http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req, err := http.NewRequest(tc.method, own+tc.path, strings.NewReader(`{}`))
			if err != nil {
				t.Fatal(err)
			}
			req.Host = tc.host
			req.Header.Set("Authorization", "Bearer "+token)
			if tc.origin != "" {
				req.Header.Set("Origin", tc.origin)
			}
			resp, err := http.DefaultTransport.RoundTrip(req)
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			if resp.StatusCode != tc.want {
				t.Fatalf("status = %d, want %d", resp.StatusCode, tc.want)
			}
			if resp.Header.Get("X-Frame-Options") != "DENY" || !strings.Contains(resp.Header.Get("Content-Security-Policy"), "frame-ancestors 'none'") {
				t.Fatalf("framing headers = %v", resp.Header)
			}
		})
	}

	req, err := http.NewRequest(http.MethodGet, own+"/approval/7?x=1", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = local
	resp, err := http.DefaultTransport.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusTemporaryRedirect || resp.Header.Get("Location") != own+"/approval/7?x=1" {
		t.Fatalf("localhost page = %d to %q", resp.StatusCode, resp.Header.Get("Location"))
	}
}

func TestSessionNeedsHeaderNotCookie(t *testing.T) {
	store := openMCPStore(t)
	srv := startMCPServer(t, store)
	client := uiClient(5 * time.Second)
	setup, err := client.Post(srv.URL()+"/api/setup", "application/json", strings.NewReader(`{"password":"correct horse","confirm":"correct horse"}`))
	if err != nil {
		t.Fatal(err)
	}
	setup.Body.Close()
	token := clientToken(client)
	if token == "" {
		t.Fatal("setup returned no token")
	}
	if cookies := setup.Cookies(); len(cookies) != 0 {
		t.Fatalf("setup set cookies: %v", cookies)
	}
	for header, want := range map[string]int{
		"Bearer " + token:       http.StatusOK,
		"Bearer " + token + "0": http.StatusUnauthorized,
		"Bearer ":               http.StatusUnauthorized,
		token:                   http.StatusUnauthorized,
		"":                      http.StatusUnauthorized,
	} {
		req, err := http.NewRequest(http.MethodGet, srv.URL()+"/api/approvals", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Cookie", "gatekeep_session="+token)
		if header != "" {
			req.Header.Set("Authorization", header)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != want {
			t.Fatalf("status = %d, want %d", resp.StatusCode, want)
		}
	}
}

// A second unlock must tell the first tab and then stop sending it events.
func TestSecondUnlockEndsFirstStream(t *testing.T) {
	store, err := db.Open(filepath.Join(t.TempDir(), "gatekeep.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	srv := startMCPServer(t, store)
	first := unlockedClient(t, srv)
	stream, err := first.Get(srv.URL() + "/api/events")
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Body.Close()
	reader := bufio.NewReader(stream.Body)
	if _, err := reader.ReadString('\n'); err != nil {
		t.Fatal(err)
	}

	second := uiClient(5 * time.Second)
	unlock, err := second.Post(srv.URL()+"/api/unlock", "application/json", strings.NewReader(`{"password":"correct horse"}`))
	if err != nil {
		t.Fatal(err)
	}
	unlock.Body.Close()
	if unlock.StatusCode != http.StatusOK {
		t.Fatalf("unlock = %d", unlock.StatusCode)
	}
	rest, err := io.ReadAll(reader)
	if err != nil {
		t.Fatalf("first stream stayed open: %v", err)
	}
	if !strings.HasSuffix(string(rest), "event: auth\ndata: {\"state\":\"session\"}\n\n") {
		t.Fatalf("first stream ended with %q", rest)
	}
}
