package main

// 迁移工程（和 ALCOM 一样，交给 vrc-get）：
//   迁移到 VPM：旧式工程（用 unitypackage 装的 VRChat SDK，没有 Packages/vpm-manifest.json）→ vrc-get migrate vpm
//   迁移到 Unity 2022：Unity 2019 的工程 → vrc-get migrate unity2022 --unity <2022 的 Unity.exe>（会在后台跑 Unity，要几分钟）；
//   包不兼容时它会停在编译错误，这时按 ALCOM 的参数忽略编译错误跑完
//   升级 Unity 版本：同一大版本内（2022.3.6 → 2022.3.22），工程要的版本没装时 → 和 ALCOM 的 project_call_unity_for_migration 一样，
//   用目标版本的 Unity 跑一遍 -quit -batchmode -ignorecompilererrors -logFile - -projectPath <工程>
// 都是原地改工程，所以先自动备份（和「备份」按钮同一种 zip，放同一个文件夹），备份成功才迁移；Unity 开着这个工程时不迁移。
// 在后台跑，页面轮询进度和 vrc-get 的输出（最后几十行）。

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
)

type migrateJob struct {
	mu       sync.Mutex
	Kind     string   `json:"kind"`
	Step     string   `json:"step"` // backup | migrate | done
	Running  bool     `json:"running"`
	Log      []string `json:"log"`
	Error    string   `json:"error,omitempty"`
	Backup   string   `json:"backup,omitempty"`
	Finished int64    `json:"finished,omitempty"`

	manifestDone bool // vrc-get 已经改好工程清单，后面只差 Unity 跑一遍
}

const (
	migrateTimeout = 3 * time.Hour // 大工程 Unity 重新导入要很久；不设上限的话卡住后包操作的锁一直占着
	migrateAnswers = "y\ny\ny\n"
)

var (
	migrateJobs   = map[string]*migrateJob{}
	migrateJobsMu sync.Mutex
)

func (j *migrateJob) logf(line string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	line = strings.TrimRight(ansi.ReplaceAllString(line, ""), "\r")
	if line == "" {
		return
	}
	j.manifestDone = j.manifestDone || strings.Contains(line, "Updating manifest file finished successfully")
	j.Log = append(j.Log, line)
	if len(j.Log) > 60 {
		j.Log = j.Log[len(j.Log)-60:]
	}
}

// migrationNeeds：这个工程能做哪种迁移（vpm / unity2022 / unityVersion / 空：不用迁移）。
func migrationNeeds(path string) string {
	if _, err := os.Stat(filepath.Join(path, "Packages", "vpm-manifest.json")); err != nil {
		// 没有 VPM 清单、但有旧式 SDK（Assets/VRCSDK）才算旧式 VRChat 工程
		if _, err := os.Stat(filepath.Join(path, "Assets", "VRCSDK")); err == nil {
			return "vpm"
		}
		return ""
	}
	v, err := projectUnityVersion(path)
	if err == nil && strings.HasPrefix(v, "2019.") {
		return "unity2022"
	}
	if err == nil && unityUpgradeTarget(v, unityEditors()) != "" {
		return "unityVersion"
	}
	return ""
}

// unity2022Exe：本机最新的 Unity 2022.3（VRChat 现在用的是 2022.3.22f1，有就优先用它）。
func unity2022Exe() (string, string) {
	editors := unityEditors()
	if exe := editors["2022.3.22f1"]; exe != "" {
		return "2022.3.22f1", exe
	}
	for _, v := range sortedVersions(editors) {
		if strings.HasPrefix(v, "2022.3.") {
			return v, editors[v]
		}
	}
	return "", ""
}

func runMigration(job *migrateJob, project string) error {
	// 1. 先备份
	job.mu.Lock()
	job.Step = "backup"
	job.mu.Unlock()
	name := filepath.Base(project) + "-" + time.Now().Format("2006-01-02T15-04-05") + ".zip"
	job.logf("正在备份到 " + filepath.Join(backupDir(), name) + " …")
	if err := runBackup(context.Background(), &backupJob{}, project, filepath.Join(backupDir(), name)); err != nil {
		return errors.New("备份失败，没有迁移：" + err.Error())
	}
	job.mu.Lock()
	job.Backup, job.Step = name, "migrate"
	job.mu.Unlock()
	job.logf("备份好了，开始迁移")

	// 2. 迁移
	args := []string{"migrate", job.Kind, "-p", project}
	if job.Kind == "unity2022" {
		v, exe := unity2022Exe()
		if exe == "" {
			return errors.New("这台电脑上没有 Unity 2022.3，请先在 Unity Hub 里安装 2022.3.22f1")
		}
		job.logf("用 Unity " + v + " 迁移（会在后台打开 Unity，要几分钟）")
		args = append(args, "--unity", exe)
	}
	exePath, _ := os.Executable()
	program := filepath.Join(filepath.Dir(exePath), vrcGetExe)
	target := ""
	if job.Kind == "unityVersion" {
		version, err := projectUnityVersion(project)
		if err != nil {
			return err
		}
		editors := unityEditors()
		if target = unityUpgradeTarget(version, editors); target == "" {
			return errors.New("这台电脑上没有可以升级到的 Unity 版本")
		}
		job.logf("用 Unity " + target + " 升级（会在后台打开 Unity，要几分钟）")
		program, args = editors[target], unityMigrationArgs(project)
	}
	ctx, cancel := context.WithTimeout(context.Background(), migrateTimeout)
	defer cancel()
	vrcGetBusy.Lock()
	defer vrcGetBusy.Unlock()
	err := job.run(ctx, program, args)
	// vrc-get 自己启动 Unity 时不带 -ignorecompilererrors，包和 Unity 2022 还不兼容就会停在这里，工程版本也没改。
	// 清单已经改好了，后面和 ALCOM 一样：用目标 Unity 忽略编译错误跑完，不兼容的包之后由用户处理。
	if job.Kind == "unity2022" && job.manifestDone {
		if now, verr := projectUnityVersion(project); verr == nil && !strings.HasPrefix(now, "2022.") && ctx.Err() == nil {
			v, exe := unity2022Exe()
			job.logf("工程里有和 Unity 2022 不兼容的包，改用和 ALCOM 相同的方式完成（忽略编译错误）")
			err, target = job.run(ctx, exe, unityMigrationArgs(project)), v
		}
	}
	if ctx.Err() != nil {
		return errors.New("迁移超时，已经停止（工程可以用刚才的备份恢复）")
	}
	if err != nil {
		return errors.New("迁移没成功（工程可以用刚才的备份恢复）：" + err.Error())
	}
	if target != "" {
		if now, err := projectUnityVersion(project); err != nil || now != target {
			return errors.New("Unity 跑完了，但工程版本不是 " + target + "（工程可以用刚才的备份恢复）")
		}
		job.logf("完成。这一步会忽略编译错误，请用 Unity 打开检查；有不兼容的包就在这里升级")
	}
	return nil
}

// unityMigrationArgs：和 ALCOM 的 project_call_unity_for_migration 相同的参数。
func unityMigrationArgs(project string) []string {
	return []string{"-quit", "-batchmode", "-ignorecompilererrors", "-logFile", "-", "-projectPath", project}
}

// run：跑一个程序，输出进日志。vrc-get migrate 没有 -y，会问 Do you want to continue? [y/n]：用户在页面上确认过，
// 这里替他回答；不给输入的话它读到 EOF 会一直重复问，永远不结束。
func (j *migrateJob) run(ctx context.Context, program string, args []string) error {
	cmd := exec.CommandContext(ctx, program, args...)
	cmd.Stdin = strings.NewReader(migrateAnswers)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	cmd.Env = append(os.Environ(), "NO_COLOR=1")
	pr, pw := io.Pipe()
	cmd.Stdout, cmd.Stderr = pw, pw
	if err := cmd.Start(); err != nil {
		return err
	}
	done := make(chan struct{})
	go func() {
		sc := bufio.NewScanner(pr)
		sc.Buffer(make([]byte, 64<<10), 1<<20)
		for sc.Scan() {
			j.logf(sc.Text())
		}
		_, _ = io.Copy(io.Discard, pr) // 行太长 Scanner 会停，继续读完，否则程序写满管道后卡死
		close(done)
	}()
	err := cmd.Wait()
	pw.Close()
	<-done
	return err
}

// handleMigrateAPI：/api/project/migrate（POST {path, kind} 开始）、/api/project/migrate/status（GET）。
func handleMigrateAPI(w http.ResponseWriter, r *http.Request) bool {
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/api/project/migrate/status":
		path := r.URL.Query().Get("path")
		if !knownProject(path) {
			writeJSON(w, 404, map[string]string{"error": "ALCOM / VCC 的工程清单里没有这个工程"})
			return true
		}
		resp := map[string]any{"needs": migrationNeeds(path)}
		if v, _ := unity2022Exe(); v != "" {
			resp["unity2022"] = v
		}
		if v, err := projectUnityVersion(path); err == nil {
			resp["unity"], resp["unityVersion"] = v, unityUpgradeTarget(v, unityEditors())
		}
		migrateJobsMu.Lock()
		job := migrateJobs[path]
		migrateJobsMu.Unlock()
		if job != nil {
			job.mu.Lock()
			resp["job"] = map[string]any{"kind": job.Kind, "step": job.Step, "running": job.Running, "log": append([]string(nil), job.Log...), "error": job.Error, "backup": job.Backup, "finished": job.Finished}
			job.mu.Unlock()
		}
		writeJSON(w, 200, resp)
	case r.Method == http.MethodPost && r.URL.Path == "/api/project/migrate":
		var body struct{ Path, Kind string }
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&body); err != nil || !knownProject(body.Path) {
			writeJSON(w, 400, map[string]string{"error": "ALCOM / VCC 的工程清单里没有这个工程"})
			return true
		}
		if need := migrationNeeds(body.Path); need == "" || need != body.Kind {
			writeJSON(w, 400, map[string]string{"error": "这个工程不需要这种迁移"})
			return true
		}
		if unityHasProjectOpen(body.Path) {
			writeJSON(w, 409, map[string]string{"error": "Unity 正开着这个工程，先关掉 Unity 再迁移"})
			return true
		}
		if body.Kind == "unity2022" {
			if v, _ := unity2022Exe(); v == "" {
				writeJSON(w, 404, map[string]string{"error": "这台电脑上没有 Unity 2022.3，请先在 Unity Hub 里安装 2022.3.22f1"})
				return true
			}
		}
		migrateJobsMu.Lock()
		if job := migrateJobs[body.Path]; job != nil && job.Running {
			migrateJobsMu.Unlock()
			writeJSON(w, 409, map[string]string{"error": "这个工程正在迁移"})
			return true
		}
		job := &migrateJob{Kind: body.Kind, Running: true}
		migrateJobs[body.Path] = job
		migrateJobsMu.Unlock()
		go func() {
			err := runMigration(job, body.Path)
			job.mu.Lock()
			job.Running, job.Finished = false, time.Now().Unix()
			if err != nil {
				job.Error = err.Error()
			} else {
				job.Step = "done"
			}
			job.mu.Unlock()
		}()
		writeJSON(w, 200, map[string]bool{"ok": true})
	default:
		return false
	}
	return true
}
