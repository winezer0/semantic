// Package lspuri provides utilities for converting between filesystem paths and file:// URIs,
// compatible with both POSIX and Windows systems.
//
// Rationale:
// If you simply concatenate "file://" + path, it works on POSIX systems (absolute paths start
// with /, producing the standard triple-slash format), but causes serious issues on Windows:
// C:\repo\Main.java becomes file://C:\repo\Main.java
// Problems include: drive letter being parsed into the URI authority component, backslashes
// not being valid URI separators, and drive letter loss when converting back from URI to path.
// The end result: LSP services (like jdtls) on Windows fail to match opened documents, and
// URIs returned by the service cannot be mapped back to local repository paths, causing all
// definition, reference, and implementation jump results to be silently discarded.
//
// Design goal: Centralize all path-to-URI and URI-to-path conversion logic in one package to
// ensure consistent URI format across document opening, location queries, and result-writing.
// Windows drive letter and path separator handling is maintained and unit-tested in this single
// package, avoiding duplicate implementations and inconsistent bugs at each call site.
//
// Keywords: file URI, Windows drive letter, LSP, path conversion
package lspuri

import (
	"net/url"
	"path/filepath"
	"strings"
)

// PathToURI converts a local filesystem path to a standard file:// URI.
//
//	POSIX example:   /repo/Main.java   -> file:///repo/Main.java
//	Windows example: C:\repo\Main.java -> file:///C:/repo/Main.java
//
// Relative paths are resolved to absolute paths first; empty path returns empty string.
func PathToURI(path string) string {
	if path == "" {
		return ""
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = path
	}
	return slashAbsToURI(filepath.ToSlash(abs))
}

// URIToAbsPath converts a file:// URI back to the current OS-native absolute path.
//
//	file:///C:/repo/Main.java -> Windows: C:\repo\Main.java  / POSIX: C:/repo/Main.java
//	file:///repo/Main.java    -> /repo/Main.java
//
// Returns empty string for non-file schemes or parse failures. Automatically decodes
// URL-escaped characters (e.g., %20 for space).
func URIToAbsPath(uri string) string {
	slash := uriToSlashAbs(uri)
	if slash == "" {
		return ""
	}
	return filepath.FromSlash(slash)
}

// URIToRepoRel converts a file:// URI to a forward-slash relative path from the repository root.
// Returns empty string if the URI is outside the repository or parse fails.
//
// Uses filepath.Rel under the hood (case-insensitive on Windows) rather than simple string
// prefix matching, avoiding failures caused by drive letter case or separator differences.
// This solves LSP jump result loss on Windows.
func URIToRepoRel(uri, repoRoot string) string {
	abs := URIToAbsPath(uri)
	if abs == "" || repoRoot == "" {
		return ""
	}
	rel, err := filepath.Rel(repoRoot, abs)
	if err != nil {
		return ""
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "" // outside the repo
	}
	return filepath.ToSlash(rel)
}

// slashAbsToURI builds a standard file URI from a forward-slash absolute path.
// Pure string processing, does not depend on system file APIs, making it suitable for
// unit testing both POSIX paths (/repo/x) and Windows drive paths (C:/repo/x).
func slashAbsToURI(slashAbs string) string {
	if slashAbs == "" {
		return ""
	}
	if !strings.HasPrefix(slashAbs, "/") {
		slashAbs = "/" + slashAbs // C:/repo -> /C:/repo so the URI gets file:///C:/repo
	}
	return (&url.URL{Scheme: "file", Path: slashAbs}).String()
}

// uriToSlashAbs extracts a forward-slash absolute path from a file URI.
// Pure string logic, unit-testable. Automatically strips the leading slash before
// a Windows drive letter: /C:/.. → C:/..
func uriToSlashAbs(uri string) string {
	if uri == "" {
		return ""
	}
	parsed, err := url.Parse(uri)
	if err != nil {
		return ""
	}
	if parsed.Scheme != "" && parsed.Scheme != "file" {
		return ""
	}
	p := parsed.Path
	if p == "" {
		p = parsed.Opaque // tolerate `file:relative` shapes
	}
	if len(p) >= 3 && p[0] == '/' && isDriveLetter(p[1]) && p[2] == ':' {
		p = p[1:] // /C:/repo -> C:/repo
	}
	return p
}

// isDriveLetter checks if a single byte is a Windows drive letter (A-Z/a-z).
func isDriveLetter(c byte) bool {
	return (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z')
}
