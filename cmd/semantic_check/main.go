// semantic_check 是一个独立的诊断工具，检测当前系统上所有语义 Provider 的可用性。
//
// 它会依次检查三类 Provider 的健康状态：
//   - lsp: LSP 语言服务（22 种内置 ServerSpec）
//   - scip: SCIP 离线索引器（scip-go / scip-typescript / scip-python 等）
//   - goanalysis: go/types 编译器级 Go Provider
//
// 实时输出进度，逐项显示每个 Provider 的检测结果。
package main

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/winezer0/semantic/goanalysis"
	"github.com/winezer0/semantic/health"
	"github.com/winezer0/semantic/lspprovider"
	"github.com/winezer0/semantic/scip"
	"github.com/winezer0/semantic/semtypes"
)

func main() {
	var (
		allRows                       []providerRow
		totalOK, totalFAIL, totalSKIP int
	)

	fmt.Println("=== Gortex Semantic Provider Health Report ===")
	fmt.Println()

	// ── Phase 1: LSP 语言服务器 ──
	lspRows := checkLSPProviders()
	allRows = append(allRows, lspRows...)
	ok, fail, skip := countRows(lspRows)
	totalOK += ok
	totalFAIL += fail
	totalSKIP += skip

	printSection("LSP Language Servers", lspRows)

	// ── Phase 2: SCIP 离线索引器 ──
	scipRows := checkSCIPProviders()
	allRows = append(allRows, scipRows...)
	ok, fail, skip = countRows(scipRows)
	totalOK += ok
	totalFAIL += fail
	totalSKIP += skip

	printSection("SCIP Indexers", scipRows)

	// ── Phase 3: go/types 编译器级 Go Provider ──
	goRows := checkGoAnalysisProviders()
	allRows = append(allRows, goRows...)
	ok, fail, skip = countRows(goRows)
	totalOK += ok
	totalFAIL += fail
	totalSKIP += skip

	printSection("Go Compiler-Level Providers", goRows)

	// ── Grand Total ──
	total := totalOK + totalFAIL + totalSKIP
	fmt.Println(strings.Repeat("=", 70))
	fmt.Printf("  TOTAL: %d / %d providers healthy (%d OK, %d FAIL, %d SKIP)\n",
		totalOK, total, totalOK, totalFAIL, totalSKIP)

	if totalFAIL > 0 {
		os.Exit(1)
	}
}

// ── 进度显示 ──

// checkTimeout 单个 Provider 健康检查的超时时间。
// Java / C# 等重型 LSP 启动慢，需要比默认 3s 更长的时间。
const checkTimeout = 8 * time.Second

// checkLine 执行一次检测并打印实时进度。
// 格式:  [N/T] name ... (status)
func checkLine(idx, total int, name string, fn func() (status string, detail string)) providerRow {
	fmt.Printf("\r\033[K[%d/%d] Checking: %s ...", idx, total, name)
	status, detail := fn()
	row := providerRow{name: name, status: status}
	if status == "FAIL" {
		row.healthErr = detail
	} else if status == "SKIP" {
		row.command = detail
	}
	// 覆盖进度行为最终结果
	symbol := map[string]string{"OK": "[OK]", "FAIL": "[FAIL]", "SKIP": "[SKIP]"}[status]
	fmt.Printf("\r\033[K  %-40s %s\n", name, symbol)
	if status == "FAIL" && detail != "" {
		fmt.Printf("                                        └─ %s\n", detail)
	}
	return row
}

// ── 各类型 Provider 检测 ──

func checkLSPProviders() []providerRow {
	configs := lspprovider.DefaultLSPConfigs()
	total := len(configs)
	rows := make([]providerRow, 0, total)

	for i := range configs {
		s := &configs[i]
		bin := resolveCommand(s.Command, s.AlternativeCommands)
		path, _ := exec.LookPath(bin)

		row := checkLine(i+1, total, s.Name, func() (string, string) {
			if path == "" {
				return "SKIP", bin
			}
			err := health.CheckTimeout(bin, s.HealthCheck, "", checkTimeout, 500*time.Millisecond)
			if err == nil {
				return "OK", path
			}
			return "FAIL", err.Error()
		})
		row.command = bin
		row.specs = s.HealthCheck
		row.binPath = path
		rows = append(rows, row)
	}
	return rows
}

func checkSCIPProviders() []providerRow {
	configs := scip.DefaultConfigs()
	total := len(configs)
	rows := make([]providerRow, 0, total)

	for i, c := range configs {
		bin := c.Command
		path, _ := exec.LookPath(bin)
		name := c.Name

		row := checkLine(i+1, total, name, func() (string, string) {
			if path == "" {
				return "SKIP", bin
			}
			err := health.CheckTimeout(bin, c.HealthCheck, "", checkTimeout, 500*time.Millisecond)
			if err == nil {
				return "OK", path
			}
			return "FAIL", err.Error()
		})
		row.command = bin
		row.specs = c.HealthCheck
		row.binPath = path
		rows = append(rows, row)
	}
	return rows
}

func checkGoAnalysisProviders() []providerRow {
	configs := goanalysis.DefaultConfigs()
	total := len(configs)
	rows := make([]providerRow, 0, total)

	for i, c := range configs {
		bin := "go"
		path, _ := exec.LookPath(bin)
		name := c.Name

		row := checkLine(i+1, total, name, func() (string, string) {
			if path == "" {
				return "SKIP", bin
			}
			err := health.CheckTimeout(bin, c.HealthCheck, "", checkTimeout, 500*time.Millisecond)
			if err == nil {
				return "OK", path
			}
			return "FAIL", err.Error()
		})
		row.command = bin
		row.specs = c.HealthCheck
		row.binPath = path
		rows = append(rows, row)
	}
	return rows
}

// ── 输出函数 ──

func printSection(title string, rows []providerRow) {
	if len(rows) == 0 {
		return
	}
	ok, fail, skip := countRows(rows)
	tag := title
	if i := strings.Index(title, " "); i >= 0 {
		tag = title[:i]
	}
	fmt.Printf("\n── %s ── (%d OK, %d FAIL, %d SKIP) ──\n\n", tag, ok, fail, skip)
}

func countRows(rows []providerRow) (ok, fail, skip int) {
	for _, r := range rows {
		switch r.status {
		case "OK":
			ok++
		case "FAIL":
			fail++
		case "SKIP":
			skip++
		}
	}
	return
}

// ── 辅助函数 ──

func resolveCommand(mainCmd string, alts []semtypes.ServerAlt) string {
	if _, err := exec.LookPath(mainCmd); err == nil {
		return mainCmd
	}
	for _, alt := range alts {
		if _, err := exec.LookPath(alt.Command); err == nil {
			return alt.Command
		}
	}
	return mainCmd
}

// providerRow 表示单条 Provider 的检测结果。
type providerRow struct {
	name      string
	command   string
	specs     []semtypes.HealthCheckSpec
	status    string // "OK" / "FAIL" / "SKIP"
	healthErr string
	binPath   string
}
