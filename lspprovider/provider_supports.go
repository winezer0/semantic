package lspprovider

import (
	"github.com/winezer0/semantic/lspclient"
)

// SupportsKind 表示 LSP 能力检查结果类型。
type SupportsKind string

const (
	// SupportsStatic 表示服务端静态声明的能力。
	SupportsStatic SupportsKind = "static"
	// SupportsDynamic 表示通过 dynamic registration 注册的能力。
	SupportsDynamic SupportsKind = "dynamic"
)

// Supports 判断语言服务是否支持指定LSP接口方法，同时校验初始化静态快照 + 运行时动态注册记录
//
// 约定：静态能力校验只覆盖当前框架实际分发处理的接口：
// 悬停提示、跳转定义、查找引用、接口实现、代码修复、执行命令、调用/类型层次相关接口、文档同步通知。
// 不在该列表内的接口会直接进入动态注册表校验；
// 即使框架暂未实现对应功能（如折叠区域、语义高亮），只要服务端动态注册，本方法仍标记为支持，方便后续新增功能直接复用。
//
// 调用方可以在发起LSP请求前用 Supports 做前置判断，但非强制；
// 现有请求分发逻辑能正常处理服务端返回的「方法不存在」错误。
// Supports 主要用于新功能模块，在无对应能力时快速短路、不发起无效请求。
func (p *Provider) Supports(method string) bool {
	if method == "" {
		return false
	}
	p.capsMu.RLock()
	defer p.capsMu.RUnlock()
	if staticServerSupports(&p.caps, method) {
		return true
	}
	for _, r := range p.dynamicCaps {
		if r.Method == method {
			return true
		}
	}
	return false
}

// SupportsWithKind 检查指定能力是否支持，并返回能力来源类型。
func (p *Provider) SupportsWithKind(method string) (bool, SupportsKind) {
	if method == "" {
		return false, ""
	}
	p.capsMu.RLock()
	defer p.capsMu.RUnlock()
	if staticServerSupports(&p.caps, method) {
		return true, SupportsStatic
	}
	for _, r := range p.dynamicCaps {
		if r.Method == method {
			return true, SupportsDynamic
		}
	}
	return false, ""
}

// staticServerSupports 读取初始化握手阶段的服务端静态能力快照，判断是否支持指定接口
// 结构体字段为空/零值代表初始化时未声明该能力，后续动态注册仍可开启该能力
func staticServerSupports(caps *lspclient.ServerCapabilities, method string) bool {
	if caps == nil {
		return false
	}
	switch method {
	case "textDocument/hover":
		return caps.HoverProvider != nil
	case "textDocument/definition":
		return caps.DefinitionProvider != nil
	case "textDocument/references":
		return caps.ReferencesProvider != nil
	case "textDocument/implementation":
		return caps.ImplementationProvider != nil
	case "textDocument/codeAction":
		return caps.CodeActionProvider != nil
	case "workspace/executeCommand":
		return caps.ExecuteCommandProvider != nil
	case "textDocument/prepareCallHierarchy",
		"callHierarchy/incomingCalls",
		"callHierarchy/outgoingCalls":
		return caps.CallHierarchyProvider != nil
	case "textDocument/prepareTypeHierarchy",
		"typeHierarchy/supertypes",
		"typeHierarchy/subtypes":
		return caps.TypeHierarchyProvider != nil
	case "textDocument/didOpen",
		"textDocument/didChange",
		"textDocument/didClose":
		return caps.TextDocumentSync != nil
	}
	// 不在静态匹配列表内的接口，交由上层 Supports 遍历动态注册表判断
	return false
}

// staticCapBool 将 any 类型的静态能力值转换为布尔值。
func staticCapBool(v any) bool {
	if v == nil {
		return false
	}
	if b, ok := v.(bool); ok {
		return b
	}
	return true
}

// dynamicCapRegistered 判断指定方法是否通过动态注册。
func dynamicCapRegistered(dynamicCaps map[string]lspclient.Registration, method string) bool {
	if dynamicCaps == nil {
		return false
	}
	for _, reg := range dynamicCaps {
		if reg.Method == method {
			return true
		}
	}
	return false
}
