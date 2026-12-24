package api_test

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

type fsList struct {
	Path        string `json:"path"`
	Parent      string `json:"parent"`
	Directories []struct {
		Name string `json:"name"`
		Path string `json:"path"`
	} `json:"directories"`
}

func TestBrowseFilesystem(t *testing.T) {
	e := setup(t)
	root := t.TempDir()
	mustMkdir := func(p string) {
		t.Helper()
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	mustMkdir(filepath.Join(root, "Comics"))
	mustMkdir(filepath.Join(root, "albums"))
	mustMkdir(filepath.Join(root, ".hidden"))
	if err := os.WriteFile(filepath.Join(root, "note.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Only admins may list server directories.
	status, _, _ := e.do(&http.Client{}, "GET", "/api/v1/filesystem?path="+root, nil)
	if status != http.StatusUnauthorized {
		t.Fatalf("anonymous filesystem = %d, want 401", status)
	}
	status, _, _ = e.do(e.alice, "GET", "/api/v1/filesystem?path="+root, nil)
	if status != http.StatusForbidden {
		t.Fatalf("reader filesystem = %d, want 403", status)
	}

	status, body, _ := e.do(e.admin, "GET", "/api/v1/filesystem?path="+root, nil)
	if status != http.StatusOK {
		t.Fatalf("admin filesystem = %d %s, want 200", status, body)
	}
	var out fsList
	checkJSON(t, body, &out)
	if out.Path != root {
		t.Fatalf("path = %q, want %q", out.Path, root)
	}
	if out.Parent != filepath.Dir(root) {
		t.Fatalf("parent = %q, want %q", out.Parent, filepath.Dir(root))
	}
	if len(out.Directories) != 2 || out.Directories[0].Name != "albums" || out.Directories[1].Name != "Comics" {
		t.Fatalf("directories = %+v, want [albums Comics]", out.Directories)
	}
	if out.Directories[0].Path != filepath.Join(root, "albums") {
		t.Fatalf("child path = %q", out.Directories[0].Path)
	}

	// Non-directories and missing paths are rejected.
	status, _, _ = e.do(e.admin, "GET", "/api/v1/filesystem?path="+filepath.Join(root, "note.txt"), nil)
	if status != http.StatusNotFound {
		t.Fatalf("file path = %d, want 404", status)
	}
	status, _, _ = e.do(e.admin, "GET", "/api/v1/filesystem?path="+filepath.Join(root, "missing"), nil)
	if status != http.StatusNotFound {
		t.Fatalf("missing path = %d, want 404", status)
	}

	// The selected directory can be used as a library root right away.
	var lib struct {
		ID string `json:"id"`
	}
	status, body, _ = e.do(e.admin, "POST", "/api/v1/libraries", map[string]any{"name": "选择器测试", "root": filepath.Join(root, "Comics")})
	if status != http.StatusOK {
		t.Fatalf("create library from picked folder = %d %s", status, body)
	}
	checkJSON(t, body, &lib)
	if lib.ID == "" {
		t.Fatalf("missing library id")
	}
}
