package main

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

const fnosTestDeployment = "fnos-test"

var deployment string // 由飞牛和 Docker 的构建设置。

type releaseNote struct {
	Version string   `json:"version"`
	Date    string   `json:"date"`
	Changes []string `json:"changes"`
}

var releaseHeading = regexp.MustCompile(`^## (\d+\.\d+\.\d+) · (\d{4}-\d{2}-\d{2})$`)

func recentReleaseNotes(markdown, current string) []releaseNote {
	const limit = 6
	notes := []releaseNote{}
	var entry *releaseNote
	for _, line := range strings.Split(markdown, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "## ") {
			entry = nil
			if parts := releaseHeading.FindStringSubmatch(line); parts != nil {
				notes = append(notes, releaseNote{Version: parts[1], Date: parts[2], Changes: []string{}})
				entry = &notes[len(notes)-1]
			}
			continue
		}
		if change, found := strings.CutPrefix(line, "- "); found && entry != nil {
			entry.Changes = append(entry.Changes, change)
		}
	}
	for i, note := range notes {
		if note.Version == current {
			notes = notes[i:]
			break
		}
	}
	return notes[:min(limit, len(notes))]
}

func handleReleaseNotes(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "需要 GET"})
		return
	}
	exe, err := os.Executable()
	if err == nil {
		dir := filepath.Dir(exe)
		if runtime.GOOS == "darwin" && filepath.Base(dir) == "MacOS" && filepath.Base(filepath.Dir(dir)) == "Contents" {
			dir = filepath.Join(filepath.Dir(dir), "Resources")
		}
		if data, err := os.ReadFile(filepath.Join(dir, "CHANGELOG.md")); err == nil {
			writeJSON(w, http.StatusOK, map[string]any{"releases": recentReleaseNotes(string(data), version)})
			return
		}
	}
	writeJSON(w, http.StatusNotFound, map[string]string{"error": "当前安装包没有附带更新日志"})
}

type supportInfo struct {
	Events       []supportEvent `json:"events,omitempty"`
	Version      string         `json:"version"`
	Environment  string         `json:"environment"`
	ScanState    string         `json:"scanState"`
	ScanAt       *time.Time     `json:"scanAt,omitempty"`
	ScanSeconds  *float64       `json:"scanSeconds,omitempty"`
	LastScan     *scanSummary   `json:"lastScan,omitempty"`
	BackupAt     *time.Time     `json:"backupAt,omitempty"`
	BackupStatus string         `json:"backupStatus"`
	Issues       []string       `json:"issues"`
}

func serverEnvironment() string {
	system := runtime.GOOS
	switch {
	case deployment == "docker":
		system = "Docker / " + system
	case deployment == fnosTestDeployment:
		system = "飞牛 fnOS（测试版）"
	case deployment == "fnos" || os.Getenv("TRIM_PKGVAR") != "":
		system = "飞牛 fnOS"
	case system == "windows":
		system = "Windows"
	case system == "linux":
		system = "Linux"
	}
	return system + " · " + runtime.GOARCH
}

// Use fixed summaries so arbitrary paths, remote messages and credentials never
// enter the report people copy to a support conversation.
func supportIssue(operation, detail string) string {
	detail = strings.ToLower(detail)
	switch {
	case strings.Contains(detail, "permission denied"), strings.Contains(detail, "access is denied"),
		strings.Contains(detail, "read-only"), strings.Contains(detail, "只读"):
		return operation + "失败（权限不足或目录只读）"
	case strings.Contains(detail, "no space left"), strings.Contains(detail, "not enough space"),
		strings.Contains(detail, "空间不足"):
		return operation + "失败（存储空间不足）"
	case strings.Contains(detail, "timeout"), strings.Contains(detail, "deadline exceeded"), strings.Contains(detail, "超时"):
		return operation + "失败（超时）"
	case strings.Contains(detail, "connection refused"), strings.Contains(detail, "no such host"):
		return operation + "失败（服务无法连接）"
	case strings.Contains(detail, "看不懂"), strings.Contains(detail, "未返回有效"):
		return operation + "失败（返回格式异常）"
	case strings.Contains(detail, "429"), strings.Contains(detail, "限流"):
		return operation + "失败（请求受限）"
	default:
		return operation + "失败"
	}
}

func (lib *library) collectSupportInfo() supportInfo {
	out := supportInfo{Version: version, Environment: serverEnvironment(), ScanState: "等待扫描",
		BackupStatus: "未备份", Issues: []string{}}
	lib.mu.RLock()
	if lib.index != nil {
		out.ScanState = "已完成"
		scanAt, took := lib.index.ScanTime, lib.index.Took
		if !scanAt.IsZero() {
			out.ScanAt, out.ScanSeconds = &scanAt, &took
		}
		if n := len(lib.index.Errors); n > 0 {
			out.Issues = append(out.Issues, fmt.Sprintf("最近扫描有 %d 个目录读取失败", n))
		}
	}
	if lib.scanning || lib.settling || lib.rescanWait {
		out.ScanState = "正在扫描"
	}
	if lib.lastScan != nil {
		summary := *lib.lastScan
		out.LastScan, out.ScanAt, out.ScanSeconds = &summary, &summary.At, &summary.Took
	}
	if lib.scanErr != "" {
		out.Issues = append(out.Issues, supportIssue("保存索引", lib.scanErr))
	}
	if lib.backupError != "" {
		out.BackupStatus = "最近一次备份尝试失败"
		out.Issues = append(out.Issues, supportIssue("应用数据备份", lib.backupError))
	}
	if lib.boothError != "" {
		out.Issues = append(out.Issues, "最近一次 BOOTH 资料读取失败")
	}
	var writeFailed bool
	out.Events, writeFailed = lib.support.snapshot()
	if writeFailed {
		out.Issues = append(out.Issues, "诊断日志写入失败，本次仅能读取内存记录")
	}
	backupDir := lib.backupDir()
	lib.mu.RUnlock()

	if backupDir != "" {
		info, err := os.Stat(filepath.Join(backupDir, backupLatest))
		if err == nil && info.Mode().IsRegular() {
			at := info.ModTime()
			out.BackupAt = &at
			if out.BackupStatus == "未备份" {
				out.BackupStatus = "已备份"
			}
		} else if err != nil && !os.IsNotExist(err) {
			out.BackupStatus = "无法读取备份状态"
			out.Issues = append(out.Issues, supportIssue("读取备份状态", err.Error()))
		}
	}
	return out
}

func (lib *library) handleSupportInfo(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "需要 GET"})
		return
	}
	writeJSON(w, http.StatusOK, lib.collectSupportInfo())
}
