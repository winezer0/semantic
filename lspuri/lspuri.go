// Package lspuri 提供文件系统路径与 file:// 格式URI互相转换的工具，同时兼容 POSIX 与 Windows 系统
//
// 作用说明：
// 如果简单拼接 "file://" + 路径，在 POSIX 系统下可以正常使用（绝对路径以 / 开头，拼接后为标准三斜杠格式），
// 但在 Windows 系统下会出现严重问题：
// C:\repo\Main.java 会被拼接成 file://C:\repo\Main.java
// 问题包括：盘符被解析到URI授权域、反斜杠不是合法URI分隔符、URI转回路径时盘符丢失。
// 最终后果：Windows下LSP服务（如jdtls）无法匹配打开的文档，服务返回的URI也无法映射成本地仓库路径，
// 所有定义、引用、实现跳转结果都会被直接丢弃，语义关联完全失效。
//
// 设计目的：统一收口路径与URI转换逻辑，保证打开文档、位置查询、结果回写等所有流程使用完全一致的URI格式；
// Windows盘符、路径分隔符的特殊处理逻辑仅在此包一处维护、统一单元测试，避免每个业务调用处重复实现、产生不一致bug。
//
// 关键词：文件URI、Windows盘符、LSP、路径转换
package lspuri

import (
	"net/url"
	"path/filepath"
	"strings"
)

// PathToURI 将本地文件系统路径转换为标准 file:// URI
//
//	POSIX 示例：   /repo/Main.java   -> file:///repo/Main.java
//	Windows 示例： C:\repo\Main.java -> file:///C:/repo/Main.java
//
// 传入相对路径会先转为绝对路径；空路径返回空字符串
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

// URIToAbsPath 将 file:// URI 转回当前操作系统原生格式的绝对路径
//
//	file:///C:/repo/Main.java -> Windows: C:\repo\Main.java  / POSIX环境: C:/repo/Main.java
//	file:///repo/Main.java    -> /repo/Main.java
//
// 非file协议、解析失败的URI返回空；自动解码URL转义字符（例如 %20 空格）
func URIToAbsPath(uri string) string {
	slash := uriToSlashAbs(uri)
	if slash == "" {
		return ""
	}
	return filepath.FromSlash(slash)
}

// URIToRepoRel 将file:// URI转为相对于仓库根目录的正斜杠相对路径
// URI不在仓库内、解析失败则返回空字符串
//
// 底层使用filepath.Rel计算相对路径（Windows下大小写不敏感），而非简单字符串前缀匹配；
// 避免因盘符大小写、分隔符差异导致匹配失效，解决Windows下LSP跳转结果丢失问题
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

// slashAbsToURI 基于正斜杠格式的绝对路径构建标准file URI
// 纯字符串处理逻辑，不依赖系统文件API，方便单元测试同时覆盖 POSIX 路径 /repo/x 和 Windows盘符路径 C:/repo/x
func slashAbsToURI(slashAbs string) string {
	if slashAbs == "" {
		return ""
	}
	if !strings.HasPrefix(slashAbs, "/") {
		slashAbs = "/" + slashAbs // C:/repo -> /C:/repo so the URI gets file:///C:/repo
	}
	return (&url.URL{Scheme: "file", Path: slashAbs}).String()
}

// uriToSlashAbs 从file URI中提取正斜杠格式的绝对路径
// 纯字符串逻辑，可单元测试；自动移除Windows盘符前多余的前置斜杠：/C:/.. → C:/..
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

// isDriveLetter 判断单个字节是否为Windows盘符英文字母（大小写A-Z/a-z）
func isDriveLetter(c byte) bool {
	return (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z')
}
