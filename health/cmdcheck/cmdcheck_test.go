package cmdcheck

import "testing"

// ── MatchPattern unit tests ──

func TestMatchPattern_DefaultSubstring(t *testing.T) {
	t.Parallel()
	ok, err := MatchPattern("hello world", "world")
	if err != nil || !ok {
		t.Fatalf("MatchPattern default: ok=%v err=%v", ok, err)
	}
}

func TestMatchPattern_DefaultNotFound(t *testing.T) {
	t.Parallel()
	ok, err := MatchPattern("hello world", "xyz")
	if err != nil || ok {
		t.Fatalf("MatchPattern default not found: ok=%v err=%v", ok, err)
	}
}

func TestMatchPattern_StringPrefix(t *testing.T) {
	t.Parallel()
	ok, err := MatchPattern("hello world", "string:world")
	if err != nil || !ok {
		t.Fatalf("MatchPattern string:: ok=%v err=%v", ok, err)
	}
}

func TestMatchPattern_RegexPrefix(t *testing.T) {
	t.Parallel()
	ok, err := MatchPattern("go version go1.22.0", `regex:go\d+\.\d+`)
	if err != nil || !ok {
		t.Fatalf("MatchPattern regex:: ok=%v err=%v", ok, err)
	}
}

func TestMatchPattern_RegexNotFound(t *testing.T) {
	t.Parallel()
	ok, err := MatchPattern("go version go1.22.0", `regex:rustc`)
	if err != nil || ok {
		t.Fatalf("MatchPattern regex not found: ok=%v err=%v", ok, err)
	}
}

func TestMatchPattern_BadRegex(t *testing.T) {
	t.Parallel()
	ok, err := MatchPattern("anything", `regex:[unclosed`)
	if err == nil || ok {
		t.Fatalf("MatchPattern bad regex: ok=%v err=%v", ok, err)
	}
}

