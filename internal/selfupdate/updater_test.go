package selfupdate_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/mochenya/xwatch/internal/selfupdate"
)

func makeArchive(t *testing.T, name, content string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	body := []byte(content)
	if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(body))}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(body); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func latestRedirect(w http.ResponseWriter, r *http.Request, tag string) {
	http.Redirect(w, r, "/mochenya/xwatch/releases/tag/"+tag, http.StatusFound)
}

func TestCheck(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/mochenya/xwatch/releases/latest":
			latestRedirect(w, r, "v0.2.0")
		case "/mochenya/xwatch/releases/tag/v0.2.0":
			fmt.Fprint(w, "release page")
		default:
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
	}))
	defer server.Close()

	u := &selfupdate.Updater{CurrentVersion: "v0.1.0", GOOS: "linux", GOARCH: "amd64", BaseURL: server.URL, Client: server.Client()}
	got, err := u.Check(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	want := selfupdate.Result{Current: "v0.1.0", Latest: "v0.2.0", Status: selfupdate.StatusUpdateAvailable}
	if got != want {
		t.Fatalf("Check() = %+v, want %+v", got, want)
	}

	u.CurrentVersion = "v0.2.0"
	got, err = u.Check(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != selfupdate.StatusUpToDate {
		t.Fatalf("status = %q, want %q", got.Status, selfupdate.StatusUpToDate)
	}

	u.CurrentVersion = "v0.3.0"
	got, err = u.Check(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != selfupdate.StatusUpToDate {
		t.Fatalf("ahead status = %q, want %q", got.Status, selfupdate.StatusUpToDate)
	}
}

func TestUpdateRejectsDevBuildBeforeNetwork(t *testing.T) {
	u := &selfupdate.Updater{
		CurrentVersion: "dev",
		GOOS:           "linux",
		GOARCH:         "amd64",
		Client:         &http.Client{},
	}
	if _, err := u.Update(t.Context()); err == nil || !strings.Contains(err.Error(), "不是正式发布版本") {
		t.Fatalf("expected dev build rejection, got %v", err)
	}
}

func TestUpdateReplacesBinary(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("更新流程依赖 Unix 可执行脚本")
	}
	archive := makeArchive(t, "xwatch", "#!/bin/sh\nprintf '{\"version\":\"v0.2.0\"}\\n'\n")
	sum := sha256.Sum256(archive)
	checksum := hex.EncodeToString(sum[:]) + "  xwatch_0.2.0_linux_amd64.tar.gz\n"

	var requests []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.URL.Path)
		switch r.URL.Path {
		case "/mochenya/xwatch/releases/latest":
			latestRedirect(w, r, "v0.2.0")
		case "/mochenya/xwatch/releases/tag/v0.2.0":
			fmt.Fprint(w, "release page")
		case "/mochenya/xwatch/releases/download/v0.2.0/checksums.txt":
			fmt.Fprint(w, checksum)
		case "/mochenya/xwatch/releases/download/v0.2.0/xwatch_0.2.0_linux_amd64.tar.gz":
			_, _ = w.Write(archive)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	dir := t.TempDir()
	target := filepath.Join(dir, "xwatch")
	if err := os.WriteFile(target, []byte("#!/bin/sh\necho old\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	u := &selfupdate.Updater{
		CurrentVersion: "v0.1.0",
		GOOS:           "linux",
		GOARCH:         "amd64",
		Executable:     target,
		BaseURL:        server.URL,
		Client:         server.Client(),
	}
	got, err := u.Update(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != selfupdate.StatusUpdated || got.Path != target || got.Latest != "v0.2.0" {
		t.Fatalf("Update() = %+v", got)
	}
	content, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(content), "v0.2.0") {
		t.Fatalf("binary not replaced: %q", content)
	}
	info, err := os.Stat(target)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o755 {
		t.Fatalf("mode = %o, want 755", info.Mode().Perm())
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "xwatch" {
		t.Fatalf("unexpected files left in install dir: %v", entries)
	}
	if len(requests) != 4 {
		t.Fatalf("requests = %v", requests)
	}
}

func TestUpdateChecksumMismatchKeepsOldBinary(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("更新流程依赖 Unix 可执行脚本")
	}
	archive := makeArchive(t, "xwatch", "#!/bin/sh\necho new\n")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/mochenya/xwatch/releases/latest":
			latestRedirect(w, r, "v0.2.0")
		case r.URL.Path == "/mochenya/xwatch/releases/tag/v0.2.0":
			fmt.Fprint(w, "release page")
		case strings.HasSuffix(r.URL.Path, "/checksums.txt"):
			fmt.Fprint(w, strings.Repeat("0", 64)+"  xwatch_0.2.0_linux_amd64.tar.gz\n")
		default:
			_, _ = w.Write(archive)
		}
	}))
	defer server.Close()

	dir := t.TempDir()
	target := filepath.Join(dir, "xwatch")
	if err := os.WriteFile(target, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	u := &selfupdate.Updater{
		CurrentVersion: "v0.1.0",
		GOOS:           "linux",
		GOARCH:         "amd64",
		Executable:     target,
		BaseURL:        server.URL,
		Client:         server.Client(),
	}
	if _, err := u.Update(t.Context()); err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Fatalf("expected checksum error, got %v", err)
	}
	content, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(content) != "old" {
		t.Fatalf("old binary changed: %q", content)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("unexpected temp files: %v", entries)
	}
}

func TestUpdateRejectsUnsafeArchivePath(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("更新流程依赖 Unix 可执行脚本")
	}
	archive := makeArchive(t, "../xwatch", "#!/bin/sh\necho new\n")
	sum := sha256.Sum256(archive)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/mochenya/xwatch/releases/latest":
			latestRedirect(w, r, "v0.2.0")
		case r.URL.Path == "/mochenya/xwatch/releases/tag/v0.2.0":
			fmt.Fprint(w, "release page")
		case strings.HasSuffix(r.URL.Path, "/checksums.txt"):
			fmt.Fprintf(w, "%s  xwatch_0.2.0_linux_amd64.tar.gz\n", hex.EncodeToString(sum[:]))
		default:
			_, _ = w.Write(archive)
		}
	}))
	defer server.Close()

	dir := t.TempDir()
	target := filepath.Join(dir, "xwatch")
	if err := os.WriteFile(target, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	u := &selfupdate.Updater{
		CurrentVersion: "v0.1.0",
		GOOS:           "linux",
		GOARCH:         "amd64",
		Executable:     target,
		BaseURL:        server.URL,
		Client:         server.Client(),
	}
	if _, err := u.Update(t.Context()); err == nil || !strings.Contains(err.Error(), "非法路径") {
		t.Fatalf("expected unsafe path error, got %v", err)
	}
}
