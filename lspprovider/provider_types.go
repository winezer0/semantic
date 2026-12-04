package lspprovider

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os/exec"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/winezer0/parser/basetypes"
	"github.com/winezer0/semantic/health"
	"github.com/winezer0/semantic/health/cmdcheck"
	"github.com/winezer0/semantic/health/lspcheck"
	"github.com/winezer0/semantic/internal/logging"
	"github.com/winezer0/semantic/lspclient"
	"github.com/winezer0/semantic/semtypes"
)

const (
	dialBackoffStart = 100 * time.Millisecond
	maxDialBackoff   = 30 * time.Second
)

// Provider 表示基于 LSP 的语义增强提供者。
type Provider struct {
	command          string                                             // LSP 服务端可执行程序名 (如 "gopls", "rust-analyzer")
	args             []string                                           // 启动 LSP 服务端的命令行参数
	env              []string                                           // 启动 LSP 服务端时的环境变量
	workspaceFolders []string                                           // 额外的工作区目录列表
	languages        []string                                           // 该 Provider 支持的语言列表 (如 ["go"], ["rust"])
	maxParallel      int                                                // 允许的最大并发请求数
	logger           *slog.Logger                                       // 日志记录器
	spec             *semtypes.LSPProviderConfig                        // 该 Provider 的原始配置信息
	client           *lspclient.Client                                  // 底层的 LSP JSON-RPC 客户端实例
	sourceCache      map[string][]byte                                  // 文件源码缓存，避免重复读取磁盘
	openSnapshots    map[string][]byte                                  // Exact immutable text currently sent to each open LSP document.
	docLifecycleMu   sync.Mutex                                         // Serializes acquire/release around per-URI document snapshots.
	docMu            sync.RWMutex                                       // 保护文档状态 (docVersions, openDocs, docRefs, lastDiag) 的读写锁
	docVersions      map[string]int                                     // 记录每个已打开文档的当前版本号
	openDocs         map[string]bool                                    // 记录哪些文档已经向 LSP 服务端发送了 didOpen 通知
	docRefs          map[string]int                                     // 记录文档的引用计数，用于在不需要时发送 didClose
	lastDiag         map[string][]lspclient.Diagnostic                  // 缓存每个文件最新收到的诊断信息
	diagWaitersMu    sync.Mutex                                         // 保护 diagWaiters 的互斥锁
	diagWaiters      map[string][]chan []lspclient.Diagnostic           // 记录正在等待特定文件诊断信息的通道列表
	diagHookMu       sync.RWMutex                                       // 保护 diagHook 的读写锁
	diagHook         func(absPath string, diags []lspclient.Diagnostic) // 全局诊断信息回调钩子
	capsMu           sync.RWMutex                                       // 保护服务端能力 (caps, dynamicCaps) 的读写锁
	caps             lspclient.ServerCapabilities                       // LSP 服务端在 initialize 响应中声明的静态能力
	positionEncoding basetypes.SourcePositionEncoding                   // Negotiated LSP character unit; omitted server value means UTF-16.
	dynamicCaps      map[string]lspclient.Registration                  // LSP 服务端在运行时动态注册的能力
	connect          *semtypes.ConnectConfig                            // 被动连接配置 (如果不为空，则连接现有服务而不是启动新进程)
	dialBackoff      time.Duration                                      // 当前重连退避时间
	dialStart        time.Duration                                      // 初始重连退避时间
	dialMax          time.Duration                                      // 最大重连退避时间
	clientMu         sync.RWMutex
	pendingClient    *lspclient.Client
	lifecycleCtx     context.Context
	lifecycleCancel  context.CancelFunc
	reconnectMu      sync.Mutex // 保护重连逻辑的互斥锁，确保同一时间只有一个重连在进行
	closing          atomic.Bool
	reconnectCount   atomic.Int64               // 记录发生重连的次数
	connectOnce      func(absRoot string) error // 建立连接的函数，可被测试替换以注入 mock 客户端
	healthChecks     []semtypes.HealthCheckSpec // 健康检查配置列表
	initDelay        time.Duration              // 发送 initialized 通知后的强制等待时间 (兜底机制)
	initTimeout      time.Duration              // 等待 LSP 服务端后台任务完成的最大超时时间
	// 以下三个字段用于实现基于 LSP `$/progress` 通知的智能等待机制。
	// 添加原因：像 rust-analyzer、jdtls 这样的重量级 LSP 在启动后需要在后台进行耗时的索引或构建。
	// 如果我们在它们索引完成前发送查询请求，会得到空结果。
	// 通过监听进度通知并使用条件变量阻塞等待，我们可以精确地在服务端真正就绪后再开始查询，
	// 既避免了过早查询导致的失败，又避免了使用硬编码 time.Sleep 带来的时间浪费。
	progressMu     sync.RWMutex    // 保护 activeProgress 状态的读写锁
	activeProgress map[string]bool // 记录当前正在运行的后台任务 Token (收到 begin 时添加，收到 end 时删除)
	readyCond      *sync.Cond      // 条件变量，用于在所有后台任务完成 (activeProgress 为空) 时唤醒等待的协程
}

// NewProvider creates a provider with a cancellable startup lifecycle.
func NewProvider(command string, args []string, languages []string, maxParallel int, logger *slog.Logger) *Provider {
	if maxParallel <= 0 {
		maxParallel = 10
	}
	if logger == nil {
		logger = logging.Nop()
	}
	p := &Provider{
		command:          command,
		args:             append([]string(nil), args...),
		languages:        append([]string(nil), languages...),
		maxParallel:      maxParallel,
		logger:           logging.Normalize(logger),
		sourceCache:      map[string][]byte{},
		openSnapshots:    map[string][]byte{},
		positionEncoding: basetypes.SourcePositionEncodingUTF16,
		docVersions:      map[string]int{},
		openDocs:         map[string]bool{},
		docRefs:          map[string]int{},
		lastDiag:         map[string][]lspclient.Diagnostic{},
		diagWaiters:      map[string][]chan []lspclient.Diagnostic{},
		dynamicCaps:      map[string]lspclient.Registration{},
		dialBackoff:      dialBackoffStart,
		dialStart:        dialBackoffStart,
		dialMax:          maxDialBackoff,
		healthChecks:     nil,
		activeProgress:   map[string]bool{},
	}
	p.lifecycleCtx, p.lifecycleCancel = context.WithCancel(context.Background())
	p.readyCond = sync.NewCond(&p.progressMu)
	p.connectOnce = p.dialOrSpawnAndInit
	return p
}

// NewProviderFromConfig 根据服务配置创建 Provider。
func NewProviderFromConfig(cfg *semtypes.LSPProviderConfig, logger *slog.Logger) *Provider {
	if cfg == nil || !cfg.Enabled {
		return nil
	}
	cmd, args := lookupFinalCmd(cfg.Command, cfg.Args, cfg.AlternativeCommands)
	p := NewProvider(cmd, args, cfg.Languages, cfg.MaxParallel, logger)
	p.env = append([]string(nil), cfg.Env...)
	p.spec = cfg
	p.connect = cfg.Connect
	p.healthChecks = append([]semtypes.HealthCheckSpec(nil), cfg.HealthCheck...)
	p.initDelay = time.Duration(cfg.InitDelay) * time.Second
	if cfg.InitTimeout > 0 {
		p.initTimeout = time.Duration(cfg.InitTimeout) * time.Second
	} else {
		p.initTimeout = 10 * time.Second // 默认 10 秒
	}
	return p
}

// Name 返回当前 Provider 名称。
func (p *Provider) Name() string {
	if p != nil && p.spec != nil && p.spec.Name != "" {
		return p.spec.Name
	}
	if p != nil && p.command != "" {
		return "lsp-" + p.command
	}
	return "lsp"
}

// Languages 返回当前 Provider 支持的语言集合。
func (p *Provider) Languages() []string { return p.languages }

// Available discovers a local executable or a valid external attachment configuration.
func (p *Provider) Available() bool {
	if p.connect != nil {
		return p.connect.Validate() == nil
	}
	_, err := exec.LookPath(p.command)
	return err == nil
}

// HealthCheck validates the configured service and joins temporary-resource cleanup.
// absRoot selects the workspace used by the protocol probe.
func (p *Provider) HealthCheck(absRoot string) error {
	if p.connect != nil {
		if err := p.connect.Validate(); err != nil {
			return err
		}
		spec := &semtypes.LSPHealthCheckSpec{WorkspaceRoot: absRoot}
		if p.spec != nil {
			spec.InitializationOptions = p.spec.InitializationOptions
		}
		err := lspcheck.CheckTimeoutWithTransport(p.command, p.args, p.env, spec, p.logger, 3*time.Second,
			func(string, []string, []string, string) (lspclient.Transport, error) {
				return &lspclient.DialTransport{Network: p.connect.Network, Address: p.connect.Address}, nil
			})
		if err == nil || !p.connect.FallbackSpawn {
			return err
		}
	}
	if _, err := exec.LookPath(p.command); err != nil {
		return err
	}
	// Dependency commands use the same managed command checks.
	var dependencies []semtypes.CMDHealthCheckSpec
	if p.spec != nil {
		dependencies = p.spec.DependsOn
	}
	for _, dep := range dependencies {
		args := dep.Args
		if len(args) == 0 {
			args = []string{"--version"}
		}
		if err := cmdcheck.TryRunCmd(dep.Command, args, dep.ExpectOutput, dep.UnexpectedOutput, 3*time.Second); err != nil {
			return fmt.Errorf("dependency %q not functional: %w", dep.Command, err)
		}
	}
	return health.CheckWithEnvironment(p.command, p.healthChecks, absRoot, p.processEnvironment(absRoot))
}

// Close prevents reconnects and joins initialization and client cleanup.
func (p *Provider) Close() error {
	p.closing.Store(true)
	if p.lifecycleCancel != nil {
		p.lifecycleCancel()
	}
	p.progressMu.Lock()
	if p.readyCond != nil {
		p.readyCond.Broadcast()
	}
	p.progressMu.Unlock()
	p.clientMu.RLock()
	pending := p.pendingClient
	p.clientMu.RUnlock()
	var pendingErr error
	if pending != nil {
		pendingErr = pending.Shutdown()
	}
	p.reconnectMu.Lock()
	defer p.reconnectMu.Unlock()
	if p.Client() == nil {
		return pendingErr
	}
	return errors.Join(pendingErr, p.Client().Shutdown())
}

// Client returns a synchronized snapshot of the published client.
func (p *Provider) Client() *lspclient.Client {
	p.clientMu.RLock()
	defer p.clientMu.RUnlock()
	return p.client
}

// setClient publishes a client independently of read-side request snapshots.
func (p *Provider) setClient(client *lspclient.Client) {
	p.clientMu.Lock()
	p.client = client
	p.clientMu.Unlock()
}

// setPendingClient makes an initializing client available to concurrent Close.
func (p *Provider) setPendingClient(client *lspclient.Client) {
	p.clientMu.Lock()
	p.pendingClient = client
	p.clientMu.Unlock()
}

// lifecycleContext cancels preflight and readiness work when the provider closes.
func (p *Provider) lifecycleContext() context.Context {
	if p != nil && p.lifecycleCtx != nil {
		return p.lifecycleCtx
	}
	return context.Background()
}

// EnsureClient 对外保证客户端连接已建立。
func (p *Provider) EnsureClient(workspaceRoot string) error {
	abs, err := filepath.Abs(workspaceRoot)
	if err != nil {
		return err
	}
	return p.ensureClient(abs)
}

// EnsureFileOpen 对外保证指定文件已在当前会话中打开。
func (p *Provider) EnsureFileOpen(repoRoot, relPath string) error {
	abs, err := filepath.Abs(repoRoot)
	if err != nil {
		return err
	}
	content, err := p.readSource(abs, relPath)
	if err != nil {
		return err
	}
	return p.openDocument(abs, relPath, content)
}

// GetSource 返回指定文件在缓存中的源码内容，并发安全读。
func (p *Provider) GetSource(repoRoot, relPath string) []byte {
	p.docMu.RLock()
	defer p.docMu.RUnlock()
	path := filepath.Join(repoRoot, relPath)
	if p.openDocs[path] {
		if source, ok := p.openSnapshots[path]; ok {
			return cloneSource(source)
		}
	}
	if p.sourceCache == nil {
		return nil
	}
	return cloneSource(p.sourceCache[path])
}

// ReconnectAttempts 返回当前 Provider 在一次流程中的重连计数。
func (p *Provider) ReconnectAttempts() int64 { return p.reconnectCount.Load() }

// SetWorkspaceFolders 设置附加工作区目录列表。
func (p *Provider) SetWorkspaceFolders(folders []string) {
	p.workspaceFolders = append([]string(nil), folders...)
}

// HealthIdentity returns the effective invocation and configuration for probe caching.
func (p *Provider) HealthIdentity() any {
	return []any{p.command, p.args, p.env, p.healthChecks, p.connect, p.spec}
}
