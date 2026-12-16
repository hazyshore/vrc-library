package main

// 备份 Unity 工程（和 ALCOM 的「备份」一样，ALCOM 里也认这些备份）：
//   放在 settings.json 的 projectBackupPath（没设时用 ALCOM 的默认位置 用户目录\ALCOM\Backups，不往设置里写），
//   文件名「工程名-2026-10-27T20-15-03.zip」，zip（Deflate 快速压缩）。
//   不打包的东西和 ALCOM 一致：顶层的 Logs、obj、Temp；名字以 Library 开头的文件夹里的东西（只留 LastSceneManagerSetup.txt，
//   恢复后 Unity 才会打开上次的场景）；所有 .git 文件夹；符号链接。
// 在后台跑，页面轮询进度；可以取消；失败或取消时删掉写了一半的 zip。

import (
	"archive/zip"
	"compress/flate"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
)

type backupJob struct {
	mu       sync.Mutex
	Running  bool   `json:"running"`
	Total    int    `json:"total"`
	Done     int    `json:"done"`
	Current  string `json:"current,omitempty"`
	File     string `json:"file,omitempty"`  // 写好的备份
	Error    string `json:"error,omitempty"` // 失败原因（取消也算）
	Finished int64  `json:"finished,omitempty"`
	cancel   context.CancelFunc
	ready    chan struct{}
}

var (
	backupJobs   = map[string]*backupJob{} // 按工程路径
	backupJobsMu sync.Mutex
	backupName   = regexp.MustCompile(`-\d{4}-\d{2}-\d{2}T\d{2}-\d{2}-\d{2}\.zip$`)
)

// backupDir：和 ALCOM 用同一个备份文件夹。
func backupDir() string {
	s, _, _ := readVccSettings()
	if s.ProjectBackupPath != "" {
		return s.ProjectBackupPath
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "ALCOM", "Backups")
}

// backupFiles：要打包的文件和文件夹（相对工程的路径，用 / 分隔；文件夹以 / 结尾，空文件夹恢复后也还在），规则见文件开头。
func backupFiles(root string) ([]string, error) {
	var out []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p == root {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		parent := strings.ToLower(pathDir(rel))
		name := strings.ToLower(d.Name())
		if d.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		inLibrary := parent != "" && strings.HasPrefix(parent, "library")
		if d.IsDir() {
			if (parent == "" && (name == "logs" || name == "obj" || name == "temp")) || name == ".git" || inLibrary {
				return filepath.SkipDir
			}
			out = append(out, rel+"/")
			return nil
		}
		if inLibrary && name != "lastscenemanagersetup.txt" {
			return nil
		}
		out = append(out, rel)
		return nil
	})
	return out, err
}

func pathDir(rel string) string {
	if i := strings.LastIndexByte(rel, '/'); i >= 0 {
		return rel[:i+1]
	}
	return ""
}

// runBackup：打包到 dest，每个文件后更新进度；出错或取消时删掉 dest。
func runBackup(ctx context.Context, job *backupJob, root, dest string) (err error) {
	files, err := backupFiles(root)
	if err != nil {
		return err
	}
	job.mu.Lock()
	job.Total = len(files)
	job.mu.Unlock()
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	f, err := os.Create(dest)
	if err != nil {
		return err
	}
	defer func() {
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			_ = os.Remove(dest)
		}
	}()
	w := zip.NewWriter(f)
	w.RegisterCompressor(zip.Deflate, func(out io.Writer) (io.WriteCloser, error) { return flate.NewWriter(out, flate.BestSpeed) })
	for i, rel := range files {
		if ctx.Err() != nil {
			return errors.New("已取消")
		}
		job.mu.Lock()
		job.Done, job.Current = i, rel
		job.mu.Unlock()
		if strings.HasSuffix(rel, "/") {
			if _, err := w.Create(rel); err != nil {
				return err
			}
			continue
		}
		if err := addToZip(w, filepath.Join(root, filepath.FromSlash(rel)), rel); err != nil {
			return errors.New(rel + "：" + err.Error())
		}
	}
	job.mu.Lock()
	job.Done, job.Current = len(files), ""
	job.mu.Unlock()
	return w.Close()
}

func addToZip(w *zip.Writer, path, rel string) error {
	src, err := os.Open(path)
	if err != nil {
		return err
	}
	defer src.Close()
	info, err := src.Stat()
	if err != nil {
		return err
	}
	h, err := zip.FileInfoHeader(info)
	if err != nil {
		return err
	}
	h.Name, h.Method = rel, zip.Deflate
	dst, err := w.CreateHeader(h)
	if err != nil {
		return err
	}
	_, err = io.Copy(dst, src)
	return err
}

type backupEntry struct {
	Name     string `json:"name"`
	Size     int64  `json:"size"`
	Modified int64  `json:"modified"` // Unix 秒
}

// listBackups：备份文件夹里这个工程的备份（「工程名-时间.zip」），新的在前。
func listBackups(project string) []backupEntry {
	prefix := filepath.Base(project) + "-"
	entries, _ := os.ReadDir(backupDir())
	var out []backupEntry
	for _, e := range entries {
		n := e.Name()
		if e.IsDir() || !strings.HasPrefix(n, prefix) || !backupName.MatchString(n) || backupName.FindStringIndex(n)[0] != len(prefix)-1 {
			continue
		}
		if info, err := e.Info(); err == nil {
			out = append(out, backupEntry{Name: n, Size: info.Size(), Modified: info.ModTime().Unix()})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name > out[j].Name })
	return out
}

// handleBackupAPI：/api/backup（POST 开始）、/api/backup/cancel（POST）、/api/backup/status（GET 进度 + 已有的备份）、
// /api/backup/reveal（POST 在资源管理器里选中某个备份）。
func handleBackupAPI(w http.ResponseWriter, r *http.Request) bool {
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/api/backup/status":
		path := r.URL.Query().Get("path")
		if !knownProject(path) {
			writeJSON(w, 404, map[string]string{"error": "ALCOM / VCC 的工程清单里没有这个工程"})
			return true
		}
		backupJobsMu.Lock()
		job := backupJobs[path]
		backupJobsMu.Unlock()
		resp := map[string]any{"dir": backupDir(), "backups": listBackups(path)}
		if job != nil {
			job.mu.Lock()
			resp["job"] = map[string]any{"running": job.Running, "total": job.Total, "done": job.Done, "current": job.Current, "file": job.File, "error": job.Error, "finished": job.Finished}
			job.mu.Unlock()
		}
		writeJSON(w, 200, resp)
	case r.Method == http.MethodPost && (r.URL.Path == "/api/backup" || r.URL.Path == "/api/backup/cancel" || r.URL.Path == "/api/backup/reveal"):
		var body struct{ Path, File string }
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&body); err != nil || !knownProject(body.Path) {
			writeJSON(w, 400, map[string]string{"error": "ALCOM / VCC 的工程清单里没有这个工程"})
			return true
		}
		backupJobsMu.Lock()
		job := backupJobs[body.Path]
		switch r.URL.Path {
		case "/api/backup/cancel":
			if job != nil && job.cancel != nil {
				job.cancel()
			}
			backupJobsMu.Unlock()
			writeJSON(w, 200, map[string]bool{"ok": true})
		case "/api/backup/reveal":
			backupJobsMu.Unlock()
			ok := false
			for _, b := range listBackups(body.Path) {
				ok = ok || b.Name == body.File // 只认这个工程的备份文件名，不拿页面给的任意路径
			}
			if !ok {
				writeJSON(w, 404, map[string]string{"error": "这个备份不在了"})
				return true
			}
			cmd := exec.Command("explorer.exe")
			cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `explorer.exe /select,"` + filepath.Join(backupDir(), body.File) + `"`}
			_ = cmd.Start()
			go func() { _ = cmd.Wait() }()
			writeJSON(w, 200, map[string]bool{"ok": true})
		default:
			backupJobsMu.Unlock()
			_, name, err := startProjectBackup(context.Background(), body.Path)
			if err != nil {
				writeJSON(w, 409, map[string]string{"error": err.Error()})
				return true
			}
			writeJSON(w, 200, map[string]any{"ok": true, "file": name, "unityOpen": unityHasProjectOpen(body.Path)})
		}
	default:
		return false
	}
	return true
}

func startProjectBackup(parent context.Context, path string) (*backupJob, string, error) {
	backupJobsMu.Lock()
	defer backupJobsMu.Unlock()
	if existing := backupJobs[path]; existing != nil {
		select {
		case <-existing.ready:
		default:
			return nil, "", errors.New("这个工程正在备份")
		}
	}
	ctx, cancel := context.WithCancel(parent)
	job := &backupJob{Running: true, cancel: cancel, ready: make(chan struct{})}
	backupJobs[path] = job
	name := filepath.Base(path) + "-" + time.Now().Format("2006-01-02T15-04-05") + ".zip"
	go func() {
		defer close(job.ready)
		defer cancel()
		err := runBackup(ctx, job, path, filepath.Join(backupDir(), name))
		job.mu.Lock()
		defer job.mu.Unlock()
		job.Running, job.Finished = false, time.Now().Unix()
		if err != nil {
			job.Error = err.Error()
		} else {
			job.File = name
		}
	}()
	return job, name, nil
}
