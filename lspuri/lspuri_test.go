package lspuri

import (
	"path/filepath"
	"runtime"
	"testing"
)

// The drive-letter / separator handling is the OS-independent core of the
// Windows bug, exercised here via the pure helpers so these assertions run
// (and would have caught the bug) on the Linux/macOS CI runners — Windows
// only builds in CI, it does not run the test suite.

func TestSlashAbsToURI(t *testing.T) {
	t.Parallel()
	cases := []struct{ in, want string }{
		{"/repo/Main.java", "file:///repo/Main.java"},          // POSIX
		{"C:/repo/Main.java", "file:///C:/repo/Main.java"},     // Windows drive (forward-slashed)
		{"/repo/a b.java", "file:///repo/a%20b.java"},          // space is percent-encoded
		{"D:/proj/src/X.java", "file:///D:/proj/src/X.java"},   // another drive
		{"", ""},
	}
	for _, c := range cases {
		if got := slashAbsToURI(c.in); got != c.want {
			t.Errorf("slashAbsToURI(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestURIToSlashAbs(t *testing.T) {
	t.Parallel()
	cases := []struct{ in, want string }{
		{"file:///repo/Main.java", "/repo/Main.java"},            // POSIX
		{"file:///C:/repo/Main.java", "C:/repo/Main.java"},       // Windows: strip leading slash before drive
		{"file:///c:/repo/Main.java", "c:/repo/Main.java"},       // lowercase drive
		{"file:///repo/a%20b.java", "/repo/a b.java"},            // percent-decoded
		{"http://example.com/x", ""},                             // non-file scheme rejected
		{"", ""},
	}
	for _, c := range cases {
		if got := uriToSlashAbs(c.in); got != c.want {
			t.Errorf("uriToSlashAbs(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// TestURIToSlashAbs_WindowsDriveRoundTrip 证明导致 Windows 上 jdtls 崩溃的确切错误现已修复：
// Windows 文件 URI 映射回仓库相对路径。使用操作系统无关的斜杠形式断言，以便在 Linux CI 上运行。
func TestURIToSlashAbs_WindowsDriveRoundTrip(t *testing.T) {
	t.Parallel()
	uri := slashAbsToURI("C:/repo/pkg/Service.java")
	if uri != "file:///C:/repo/pkg/Service.java" {
		t.Fatalf("built URI = %q", uri)
	}
	back := uriToSlashAbs(uri)
	if back != "C:/repo/pkg/Service.java" {
		t.Fatalf("round-trip = %q, want C:/repo/pkg/Service.java", back)
	}
}

// TestPathToURI_RoundTrip_NativeOS 在测试运行的任何操作系统上端到端地执行公开函数，
// 保护 POSIX 路径不受回归影响（以及在 Windows 上运行时保护完整 Windows 路径）。
func TestPathToURI_RoundTrip_NativeOS(t *testing.T) {
	t.Parallel()
	abs, err := filepath.Abs(filepath.Join("repo", "pkg", "File.java"))
	if err != nil {
		t.Fatal(err)
	}
	uri := PathToURI(abs)
	got := URIToAbsPath(uri)
	if got != abs {
		t.Errorf("round-trip on %s: PathToURI(%q) -> %q -> %q", runtime.GOOS, abs, uri, got)
	}
}

func TestURIToRepoRel(t *testing.T) {
	t.Parallel()
	repo, _ := filepath.Abs("myrepo")
	inside, _ := filepath.Abs(filepath.Join("myrepo", "src", "Main.java"))
	if got := URIToRepoRel(PathToURI(inside), repo); got != "src/Main.java" {
		t.Errorf("URIToRepoRel inside = %q, want src/Main.java", got)
	}
	outside, _ := filepath.Abs(filepath.Join("other", "X.java"))
	if got := URIToRepoRel(PathToURI(outside), repo); got != "" {
		t.Errorf("URIToRepoRel outside = %q, want \"\"", got)
	}
}
