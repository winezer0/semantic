package scip

import (
	"fmt"
	"os/exec"
	"time"

	"github.com/winezer0/semantic/health"
	"github.com/winezer0/semantic/semtypes"
	"go.uber.org/zap"
)

// Provider 用于执行SCIP索引生成工具，并将生成的索引数据导入全局代码关系图
type Provider struct {
	command   string        // SCIP索引器可执行程序名
	args      []string      // 索引器启动附加参数
	languages []string      // 当前Provider支持的语言标识列表
	timeout   time.Duration // 索引执行超时时间 TODO 暂未实现
	logger    *zap.Logger   // 日志实例
	// healthCheck 健康检查检测项列表。空时走默认三级级联探测。
	healthCheck []semtypes.HealthCheckSpec
	// definitionsOnly 开启快速处理模式：仅导入符号定义记录（符号映射表 + 代码覆盖率数据），
	// 跳过开销极大的引用关系边构建流程。 TODO 暂未实现 考虑移除
	// 用于C#/.NET覆盖率辅助场景：仅需要编译器级别的符号覆盖统计，无需完整引用解析能力。
	definitionsOnly bool
}

// NewProvider 根据指定命令、参数、支持语言创建SCIP索引处理器
// timeoutSec：索引执行超时秒数，小于等于0时默认120秒
func NewProvider(command string, args []string, languages []string, timeoutSec int, logger *zap.Logger) *Provider {
	if timeoutSec <= 0 {
		timeoutSec = 120
	}
	return &Provider{
		command:   command,
		args:      args,
		languages: languages,
		timeout:   time.Duration(timeoutSec) * time.Second,
		logger:    logger,
	}
}

// WithDefinitionsOnly 开启仅导入定义的快速模式，建造者链式调用风格
// 开启后仅处理符号定义、跳过全部引用关系解析，大幅降低索引耗时
func (p *Provider) WithDefinitionsOnly() *Provider {
	p.definitionsOnly = true
	return p
}

// Name 返回当前SCIP处理器标识，格式 scip-首语言名
func (p *Provider) Name() string { return "scip-" + p.languages[0] }

// Languages 返回当前处理器支持的全部语言标识
func (p *Provider) Languages() []string { return p.languages }

// Close 资源关闭方法，SCIP处理器无常驻资源，直接返回nil
func (p *Provider) Close() error { return nil }

// Available 校验本机环境是否存在SCIP索引器可执行程序
func (p *Provider) Available() bool {
	_, err := exec.LookPath(p.command)
	return err == nil
}

// HealthCheck 执行 SCIP 索引器 --version 验证运行时环境（如 scip-typescript 依赖 node）。
// absRoot 被忽略（SCIP 不需要项目上下文文件验证）。
func (p *Provider) HealthCheck(absRoot string) error {
	if _, err := exec.LookPath(p.command); err != nil {
		return fmt.Errorf("scip indexer %q not found: %w", p.command, err)
	}
	return health.Check(p.command, p.healthCheck, "")
}
