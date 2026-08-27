// semantic_check is a standalone diagnostic tool that checks the availability
// of all semantic Providers on the current system.
//
// It checks three categories of Provider health:
//   - lsp: LSP language servers (22 built-in ServerSpecs)
//   - scip: SCIP offline indexers (scip-go, scip-typescript, scip-python, etc.)
//   - goanalysis: go/types compiler-level Go Provider
//
// It prints real-time progress, showing each Provider's check result line by line.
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

	// ── Phase 1: LSP Language Servers ──
	lspRows := checkLSPProviders()
	allRows = append(allRows, lspRows...)
	ok, fail, skip := countRows(lspRows)
	totalOK += ok
	totalFAIL += fail
	totalSKIP += skip

	printSection("LSP Language Servers", lspRows)

	// ── Phase 2: SCIP Indexers ──
	scipRows := checkSCIPProviders()
	allRows = append(allRows, scipRows...)
	ok, fail, skip = countRows(scipRows)
	totalOK += ok
	totalFAIL += fail
	totalSKIP += skip

	printSection("SCIP Indexers", scipRows)

	// ── Phase 3: go/types Compiler-Level Go Provider ──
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

// ── Progress Display ──

// checkTimeout is the timeout for a single Provider health check.
// Heavy LSPs like Java/C# start slowly and need longer than the default 3s.
const checkTimeout = 8 * time.Second

// checkLine runs one check and prints real-time progress.
// Format: [N/T] name ... (status)
func checkLine(idx, total int, name string, fn func() (status string, detail string)) providerRow {
	fmt.Printf("\r\033[K[%d/%d] Checking: %s ...", idx, total, name)
	status, detail := fn()
	row := providerRow{name: name, status: status}
	if status == "FAIL" {
		row.healthErr = detail
	} else if status == "SKIP" {
		row.command = detail
	}
	// Overwrite progress line with final result.
	symbol := map[string]string{"OK": "[OK]", "FAIL": "[FAIL]", "SKIP": "[SKIP]"}[status]
	fmt.Printf("\r\033[K  %-40s %s\n", name, symbol)
	if status == "FAIL" && detail != "" {
		fmt.Printf("                                        └─ %s\n", detail)
	}
	return row
}

// ── Provider Check by Category ──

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

// ── Output Functions ──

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

// ── Helper Functions ──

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

// providerRow represents a single Provider check result.
type providerRow struct {
	name      string
	command   string
	specs     []semtypes.HealthCheckSpec
	status    string // "OK" / "FAIL" / "SKIP"
	healthErr string
	binPath   string
}

