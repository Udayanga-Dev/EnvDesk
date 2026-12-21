package workbench

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"envdesk/internal/webhook"
)

func newTestMux(t *testing.T, defaultDir string) *http.ServeMux {
	t.Helper()
	mux := http.NewServeMux()
	Register(mux, defaultDir, webhook.New(nil))
	return mux
}

func doBrowse(mux *http.ServeMux, rawQuery, host string, headers map[string]string) *httptest.ResponseRecorder {
	target := "/api/browse"
	if rawQuery != "" {
		target += "?" + rawQuery
	}
	req := httptest.NewRequest(http.MethodGet, target, nil)
	if host != "" {
		req.Host = host
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func decodeBrowse(t *testing.T, rec *httptest.ResponseRecorder) browseResponse {
	t.Helper()
	var resp browseResponse
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("decode browse response: %v (body: %s)", err, rec.Body.String())
	}
	return resp
}

func TestBrowseListsDirectoriesAndMarkers(t *testing.T) {
	root := t.TempDir()

	// Create files that must never be returned.
	if err := os.WriteFile(filepath.Join(root, "secret.txt"), []byte("nope"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Subdirectory with .env and .git directory.
	alpha := filepath.Join(root, "Alpha")
	if err := os.MkdirAll(filepath.Join(alpha, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(alpha, ".env"), []byte("KEY=1\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Subdirectory with only .env.example and a .git worktree file.
	beta := filepath.Join(root, "beta")
	if err := os.MkdirAll(beta, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(beta, ".env.example"), []byte("KEY=\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(beta, ".git"), []byte("gitdir: ../main/.git\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Plain subdirectory with neither marker.
	gamma := filepath.Join(root, "gamma")
	if err := os.MkdirAll(gamma, 0o755); err != nil {
		t.Fatal(err)
	}

	// Hidden and noise directories.
	if err := os.MkdirAll(filepath.Join(root, ".hidden"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "node_modules"), 0o755); err != nil {
		t.Fatal(err)
	}

	mux := newTestMux(t, root)
	q := url.Values{"path": {root}}.Encode()
	rec := doBrowse(mux, q, "127.0.0.1:4950", map[string]string{"X-EnvDesk-Request": "1"})
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	resp := decodeBrowse(t, rec)
	if resp.CurrentPath != filepath.Clean(root) {
		t.Fatalf("expected currentPath %q, got %q", filepath.Clean(root), resp.CurrentPath)
	}
	if resp.ParentPath != filepath.Dir(filepath.Clean(root)) {
		t.Fatalf("unexpected parentPath %q", resp.ParentPath)
	}
	if len(resp.Roots) == 0 {
		t.Fatal("expected at least one root")
	}
	if resp.Cwd != filepath.Clean(root) {
		t.Fatalf("expected cwd %q, got %q", filepath.Clean(root), resp.Cwd)
	}

	if len(resp.Directories) != 3 {
		t.Fatalf("expected 3 visible directories, got %d: %+v", len(resp.Directories), resp.Directories)
	}

	// Verify alphabetical case-insensitive order and markers.
	want := []struct {
		name   string
		hasEnv bool
		hasGit bool
	}{
		{"Alpha", true, true},
		{"beta", true, true},
		{"gamma", false, false},
	}
	for i, w := range want {
		got := resp.Directories[i]
		if got.Name != w.name || got.HasEnv != w.hasEnv || got.HasGit != w.hasGit {
			t.Errorf("dir[%d]: got %+v, want %+v", i, got, w)
		}
		if got.Path != filepath.Join(root, w.name) {
			t.Errorf("dir[%d].Path: got %q, want %q", i, got.Path, filepath.Join(root, w.name))
		}
	}
}

func TestBrowseShowHiddenToggle(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{".secret", "app", "node_modules"} {
		if err := os.MkdirAll(filepath.Join(root, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	mux := newTestMux(t, root)
	q := url.Values{"path": {root}, "showHidden": {"true"}}.Encode()
	rec := doBrowse(mux, q, "127.0.0.1:4950", map[string]string{"Sec-Fetch-Site": "same-origin"})
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	resp := decodeBrowse(t, rec)
	if len(resp.Directories) != 3 {
		t.Fatalf("expected 3 directories with showHidden=true, got %d: %+v", len(resp.Directories), resp.Directories)
	}
}

func TestBrowseDefaultsToConfiguredDirectory(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "service"), 0o755); err != nil {
		t.Fatal(err)
	}

	mux := newTestMux(t, root)
	rec := doBrowse(mux, "", "localhost:4950", map[string]string{"X-EnvDesk-Request": "1"})
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	resp := decodeBrowse(t, rec)
	if resp.CurrentPath != filepath.Clean(root) {
		t.Fatalf("expected default currentPath %q, got %q", filepath.Clean(root), resp.CurrentPath)
	}
	if len(resp.Directories) != 1 || resp.Directories[0].Name != "service" {
		t.Fatalf("unexpected directories: %+v", resp.Directories)
	}
}

func TestBrowseInvalidPaths(t *testing.T) {
	root := t.TempDir()
	filePath := filepath.Join(root, "plain.txt")
	if err := os.WriteFile(filePath, []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(root, "does-not-exist")

	mux := newTestMux(t, root)
	headers := map[string]string{"X-EnvDesk-Request": "1"}

	for name, path := range map[string]string{"missing": missing, "file": filePath} {
		t.Run(name, func(t *testing.T) {
			q := url.Values{"path": {path}}.Encode()
			rec := doBrowse(mux, q, "127.0.0.1:4950", headers)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("expected 400 for %s path, got %d: %s", name, rec.Code, rec.Body.String())
			}
		})
	}
}

func TestBrowseSecurityGuard(t *testing.T) {
	root := t.TempDir()
	mux := newTestMux(t, root)

	cases := []struct {
		name    string
		host    string
		headers map[string]string
		want    int
	}{
		{
			name:    "missing header rejected",
			host:    "127.0.0.1:4950",
			headers: nil,
			want:    http.StatusForbidden,
		},
		{
			name:    "wrong custom header rejected",
			host:    "127.0.0.1:4950",
			headers: map[string]string{"X-EnvDesk-Request": "0"},
			want:    http.StatusForbidden,
		},
		{
			name:    "cross-site fetch metadata rejected",
			host:    "127.0.0.1:4950",
			headers: map[string]string{"Sec-Fetch-Site": "cross-site"},
			want:    http.StatusForbidden,
		},
		{
			name:    "non-loopback host rejected",
			host:    "evil.example:4950",
			headers: map[string]string{"X-EnvDesk-Request": "1"},
			want:    http.StatusForbidden,
		},
		{
			name:    "loopback prefix spoof rejected",
			host:    "127.0.0.1.evil.example:4950",
			headers: map[string]string{"X-EnvDesk-Request": "1"},
			want:    http.StatusForbidden,
		},
		{
			name:    "ipv6 loopback allowed",
			host:    "[::1]:4950",
			headers: map[string]string{"X-EnvDesk-Request": "1"},
			want:    http.StatusOK,
		},
		{
			name:    "same-origin sec-fetch-site allowed",
			host:    "localhost:4950",
			headers: map[string]string{"Sec-Fetch-Site": "same-origin"},
			want:    http.StatusOK,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := doBrowse(mux, "", tc.host, tc.headers)
			if rec.Code != tc.want {
				t.Fatalf("got %d, want %d (body: %s)", rec.Code, tc.want, rec.Body.String())
			}
		})
	}
}
