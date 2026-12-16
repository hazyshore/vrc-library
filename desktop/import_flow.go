package main

import (
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"time"
)

const importFlowAPI = "/api/mod/import-flow"

// The Wails process owns the workflow. The library page can disappear while any step runs.
// modMu protects the workflow and its download job.
type importFlow struct {
	base, title, path string
	phase, failedAt   string
	err               string
	labels            []string
	backupOn          bool
	backup            *backupJob
	deps              *inspectResult
	installed         map[string]bool
	depErrors         map[string]string
	result            unityImportResult
}

func (flow *importFlow) terminal() bool {
	return flow.phase == "done" || flow.phase == "failed" || flow.phase == "canceled"
}

func importFlowSnapshot(job *modJob) map[string]any {
	flow := job.flow
	view := map[string]any{
		"id": job.ID, "title": flow.title, "path": flow.path, "project": filepath.Base(flow.path),
		"phase": flow.phase, "failedAt": flow.failedAt, "error": flow.err, "labels": flow.labels,
		"backupOn": flow.backupOn, "deps": flow.deps, "installed": maps.Clone(flow.installed),
		"depErrors": maps.Clone(flow.depErrors), "result": flow.result,
		"download": map[string]any{"phase": job.Phase, "index": job.Index, "done": job.Done, "total": job.Total},
	}
	if backup := flow.backup; backup != nil {
		backup.mu.Lock()
		view["backup"] = map[string]any{"done": backup.Done, "total": backup.Total, "file": backup.File}
		backup.mu.Unlock()
	}
	return view
}

func (a *desktopApp) handleImportFlow(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Action, Base, ID, Path, Ticket, Item, Title, Dependency string
		Packages                                                []modPackage
		Backup                                                  bool
	}
	if r.Method == http.MethodGet {
		input.Base = r.URL.Query().Get("base")
	} else if r.Method != http.MethodPost || json.NewDecoder(http.MaxBytesReader(w, r.Body, 512<<10)).Decode(&input) != nil {
		writeJSON(w, 400, map[string]string{"error": "请求内容不对"})
		return
	}
	base, err := a.checkBase(input.Base)
	if err != nil {
		writeJSON(w, 400, map[string]string{"error": err.Error()})
		return
	}
	baseURL, _ := url.Parse(base)
	if origin := r.Header.Get("Origin"); origin != "" && origin != baseURL.Scheme+"://"+baseURL.Host {
		writeJSON(w, 403, map[string]string{"error": "请在发起导入的素材库查看进度"})
		return
	}
	if input.Action == "start" {
		if !ticketFormat.MatchString(input.Ticket) || !knownProject(input.Path) {
			writeJSON(w, 400, map[string]string{"error": "无法验证素材库下载票据或目标工程"})
			return
		}
		job, err := newModJob(base, input.Item, input.Title, input.Packages)
		if err != nil {
			writeJSON(w, 400, map[string]string{"error": err.Error()})
			return
		}
		flow := &importFlow{base: base, title: job.Records[0].Title, path: input.Path, phase: "fetch", backupOn: input.Backup,
			installed: map[string]bool{}, depErrors: map[string]string{}}
		job.flow, job.project = flow, input.Path
		for _, rec := range job.Records {
			flow.labels = append(flow.labels, modPackageLabel(rec))
		}
		if input.Backup {
			flow.phase = "backup"
		}
		modMu.Lock()
		if old := modCurrent; old != nil && (old.flow != nil && !old.flow.terminal() || old.flow == nil && (old.importing || old.Phase == "download" || old.Phase == "scan")) {
			modMu.Unlock()
			job.stop()
			writeJSON(w, 409, map[string]string{"error": "已有导入任务，请先处理当前导入"})
			return
		}
		modCurrent = job
		view := importFlowSnapshot(job)
		modMu.Unlock()
		go a.runImportFlow(job, input.Ticket, input.Packages)
		writeJSON(w, 200, map[string]any{"flow": view})
		return
	}

	modMu.Lock()
	job := modCurrent
	if job == nil || job.flow == nil || job.flow.base != base {
		modMu.Unlock()
		if r.Method == http.MethodGet {
			writeJSON(w, 200, map[string]any{"flow": nil})
		} else {
			writeJSON(w, 409, map[string]string{"error": "导入任务已结束"})
		}
		return
	}
	if r.Method == http.MethodPost {
		if job.ID != input.ID || !a.changeImportFlow(job, input.Action, input.Dependency) {
			modMu.Unlock()
			writeJSON(w, 409, map[string]string{"error": "导入状态已变化，请查看当前进度"})
			return
		}
	}
	var view map[string]any
	if modCurrent == job {
		view = importFlowSnapshot(job)
	}
	modMu.Unlock()
	writeJSON(w, 200, map[string]any{"flow": view})
}

// changeImportFlow runs with modMu held. Set the next phase before starting work so retries cannot duplicate it.
func (a *desktopApp) changeImportFlow(job *modJob, action, dependency string) bool {
	f := job.flow
	switch {
	case action == "dismiss" && f.terminal():
		modCurrent = nil
	case action == "cancel" && !f.terminal():
		job.stop()
		switch f.phase {
		case "deps", "manual", "retry":
			f.phase = "canceled"
		default:
			f.phase = "canceling"
		}
	case action == "continue" && f.phase == "deps", action == "retry" && f.phase == "retry":
		f.phase, f.err = "unity", ""
		go a.handoffImportFlow(job)
	case action == "install-plugin" && f.phase == "manual":
		f.phase, f.err = "plugin", ""
		go a.installImportPlugin(job)
	case action == "install-dependency" && f.phase == "deps":
		for _, dep := range f.deps.Missing {
			if dep.ID == dependency && !f.installed[dep.ID] && (dep.Available || dep.Repo != "") {
				f.phase = "installing"
				delete(f.depErrors, dep.ID)
				go installFlowDependency(job, dep)
				return true
			}
		}
		return false
	default:
		return false
	}
	return true
}

func (a *desktopApp) runImportFlow(job *modJob, ticket string, packages []modPackage) {
	f := job.flow
	if f.backupOn {
		backup, _, err := startProjectBackup(job.ctx, f.path)
		if err != nil {
			finishImportFlow(job, "backup", err)
			return
		}
		modMu.Lock()
		f.backup = backup
		modMu.Unlock()
		<-backup.ready
		if backup.Error != "" {
			finishImportFlow(job, "backup", errors.New(backup.Error))
			return
		}
	}
	if job.ctx.Err() != nil {
		finishImportFlow(job, "fetch", job.ctx.Err())
		return
	}
	modMu.Lock()
	f.phase = "fetch"
	modMu.Unlock()
	a.fetchPackages(job.ctx, job, f.base, ticket, packages)
	modMu.Lock()
	if job.Phase != "ready" || job.ctx.Err() != nil {
		err := errors.New(job.Error)
		modMu.Unlock()
		finishImportFlow(job, "fetch", err)
		return
	}
	f.phase = "inspect"
	modMu.Unlock()
	deps := inspect(f.path, job.Scan)
	modMu.Lock()
	f.deps = &deps
	if job.ctx.Err() != nil {
		f.phase = "canceled"
		modMu.Unlock()
		return
	}
	if len(deps.Missing) > 0 {
		f.phase = "deps"
		modMu.Unlock()
		return
	}
	f.phase = "unity"
	modMu.Unlock()
	a.handoffImportFlow(job)
}

func finishImportFlow(job *modJob, step string, err error) {
	modMu.Lock()
	defer modMu.Unlock()
	if job.ctx.Err() != nil {
		job.flow.phase = "canceled"
	} else {
		job.flow.phase, job.flow.failedAt, job.flow.err = "failed", step, err.Error()
		job.stop()
	}
}

func (a *desktopApp) handoffImportFlow(job *modJob) {
	f := job.flow
	if !knownProject(f.path) {
		finishImportFlow(job, "unity", errors.New("目标工程已不在 ALCOM / VCC 的工程清单里"))
		return
	}
	result, err := a.handoffModJob(job.ctx, job, f.path, job.Files)
	modMu.Lock()
	defer modMu.Unlock()
	f.result = result
	switch {
	case err == nil && result.How != "manual":
		f.phase = "done"
		job.stop()
	case job.ctx.Err() != nil:
		f.phase = "canceled"
	case errors.Is(err, errUnityImportNotReceived):
		f.phase, f.err = "retry", err.Error()
	case err != nil:
		f.phase, f.failedAt, f.err = "failed", "unity", err.Error()
		job.stop()
	default:
		f.phase = "manual"
	}
}

func (a *desktopApp) installImportPlugin(job *modJob) {
	f := job.flow
	if !knownProject(f.path) {
		finishImportFlow(job, "unity", errors.New("目标工程已不在 ALCOM / VCC 的工程清单里"))
		return
	}
	err := job.ctx.Err()
	if err == nil {
		err = installPlugin(f.path)
	}
	modMu.Lock()
	if job.ctx.Err() != nil {
		f.phase = "canceled"
		modMu.Unlock()
		return
	}
	if err != nil {
		f.phase, f.err = "manual", err.Error()
		modMu.Unlock()
		return
	}
	f.phase = "unity"
	modMu.Unlock()
	a.handoffImportFlow(job)
}

func installFlowDependency(job *modJob, dep missingPackage) {
	var err error
	var addedRepo bool
	f := job.flow
	vrcGetBusy.Lock()
	if !knownProject(f.path) || !packageName.MatchString(dep.ID) || isProjectSDK(dep.ID) {
		err = errors.New("请在工程管理中核对工程和插件")
	} else {
		if !dep.Available {
			_, err = runVrcGet(job.ctx, 2*time.Minute, "repo", "add", dep.Repo)
			addedRepo = err == nil
		}
		if err == nil {
			args := []string{"install", "-p", f.path, "-y", dep.ID}
			_, _, err = projectPackageOp(job.ctx, runVrcGet, args, f.path, dep.ID, "", false)
		}
	}
	vrcGetBusy.Unlock()
	modMu.Lock()
	defer modMu.Unlock()
	if job.ctx.Err() != nil {
		f.phase = "canceled"
		return
	}
	f.phase = "deps"
	if addedRepo {
		report := *f.deps
		report.Missing = slices.Clone(report.Missing)
		for i := range report.Missing {
			if report.Missing[i].ID == dep.ID {
				report.Missing[i].Available = true
			}
		}
		f.deps = &report
	}
	if err != nil {
		f.depErrors[dep.ID] = err.Error()
	} else {
		f.installed[dep.ID] = true
	}
}
