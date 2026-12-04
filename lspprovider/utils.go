package lspprovider

import (
	"bytes"
	"github.com/winezer0/semantic/lspclient"
	"github.com/winezer0/semantic/lspuri"
	"github.com/winezer0/semantic/semtypes"
	"os/exec"
	"path/filepath"
	"strings"
)

// pathToURI 将本地路径转换为 file URI。
func pathToURI(path string) string {
	return lspuri.PathToURI(path)
}

// uriToPath 将 URI 转换为仓库内相对路径。
func uriToPath(uri, repoRoot string) string {
	return lspuri.URIToRepoRel(uri, repoRoot)
}

// uriToAbsLocalPath 将 URI 转换为本地绝对路径。
func uriToAbsLocalPath(uri string) string {
	if uri == "" {
		return ""
	}
	if strings.HasPrefix(uri, "file://") {
		return lspuri.URIToAbsPath(uri)
	}
	if filepath.IsAbs(uri) {
		return uri
	}
	return ""
}

// lookupFinalCmd 解析主命令与备用命令中的可执行项。
func lookupFinalCmd(cmd string, args []string, alternatives []semtypes.ServerAlt) (string, []string) {
	if _, err := exec.LookPath(cmd); err == nil {
		return cmd, args
	}
	for _, alt := range alternatives {
		if _, err := exec.LookPath(alt.Command); err == nil {
			return alt.Command, alt.Args
		}
	}
	return cmd, args
}

// buildWorkspaceFolders 构造 initialize 请求所需的工作区列表。
func buildWorkspaceFolders(primary string, additional []string) []lspclient.WorkspaceFolder {
	if len(additional) == 0 {
		return nil
	}
	folders := make([]lspclient.WorkspaceFolder, 0, len(additional)+1)
	folders = append(folders, lspclient.WorkspaceFolder{URI: pathToURI(primary), Name: filepath.Base(primary)})
	for _, item := range additional {
		if item == "" {
			continue
		}
		if abs, err := filepath.Abs(item); err == nil {
			item = abs
		}
		folders = append(folders, lspclient.WorkspaceFolder{URI: pathToURI(item), Name: filepath.Base(item)})
	}
	return folders
}

// identifierColumn 计算指定标识符在一行中的列号。
// startCol 为 parser 提供的精确起始列号（1-based），优先使用；为 0 时回退到文本搜索。
// identifierColumn keeps a parser column only when it still selects the name in this source snapshot.
func identifierColumn(src []byte, oneBasedLine int, name string, startCol int) int {
	// 优先使用 AST 精确列号（parser 在 Node.StartCol 中记录）
	if name == "" || oneBasedLine <= 0 || len(src) == 0 {
		return 0
	}
	target := oneBasedLine - 1
	lineStart := 0
	for index := 0; index < len(src) && target > 0; index++ {
		if src[index] == '\n' {
			target--
			lineStart = index + 1
		}
	}
	if target > 0 {
		return 0
	}
	lineEnd := lineStart
	for lineEnd < len(src) && src[lineEnd] != '\n' {
		lineEnd++
	}
	if lineEnd > lineStart && src[lineEnd-1] == '\r' {
		lineEnd--
	}
	line := src[lineStart:lineEnd]
	if startCol > 0 {
		startOffset := startCol - 1
		if startOffset <= len(line) && len(name) <= len(line)-startOffset && bytes.Equal(line[startOffset:startOffset+len(name)], []byte(name)) {
			return startCol
		}
	}
	column := bytes.Index(line, []byte(name))
	if column < 0 {
		if index := strings.LastIndexAny(name, ".:/"); index >= 0 {
			column = bytes.Index(line, []byte(name[index+1:]))
		}
	}
	if column < 0 {
		return 0
	}
	return column + 1
}

// IdentifierColumn 对外暴露列号计算逻辑。
func IdentifierColumn(src []byte, oneBasedLine int, name string, startCol int) int {
	return identifierColumn(src, oneBasedLine, name, startCol)
}

// ExtractSymbolName 从带有前缀的符号名称中提取出真正的源码标识符。
// 例如：UNRS::[import]::[VulnParent]::... -> VulnParent
// extern::os::system -> system
// pyrel::common/vuln_parent -> vuln_parent
func ExtractSymbolName(name string) string {
	searchName := name
	if idx := strings.LastIndexAny(searchName, ":/."); idx >= 0 {
		searchName = searchName[idx+1:]
	}
	return searchName
}

// URIToAbsLocalPath 对外暴露 URI 到绝对路径的转换逻辑。
func URIToAbsLocalPath(uri string) string {
	return uriToAbsLocalPath(uri)
}
