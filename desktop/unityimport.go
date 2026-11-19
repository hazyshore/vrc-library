package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

var errUnityImportNotReceived = errors.New("目标 Unity 工程尚未接收导入。请关闭已有的导入窗口，退出运行模式或等待编译结束后重试；下载的包已保留")

const importPluginMin = "0.24.0"
const batchImportPluginMin = "0.25.0"

type unityImportResult struct {
	How          string   `json:"how"`
	PackagePath  string   `json:"packagePath,omitempty"`
	PackagePaths []string `json:"packagePaths,omitempty"`
}

func importIntoUnity(ctx context.Context, project string, packages []string) (unityImportResult, error) {
	if len(packages) == 0 {
		return unityImportResult{}, errors.New("没有准备好的 unitypackage")
	}
	open := unityHasProjectOpen(project)
	batch := len(packages) > 1
	if open || batch {
		minimum := importPluginMin
		if batch {
			minimum = batchImportPluginMin
		}
		installed := installedPluginVersion(project)
		if installed == "" || newerVersion(minimum, installed) {
			return unityImportResult{How: "manual", PackagePath: packages[0], PackagePaths: packages}, nil
		}
		timeout := 90 * time.Second
		if !open {
			if err := startImportEditor(ctx, project); err != nil {
				return unityImportResult{}, err
			}
			timeout = 4 * time.Minute
		}
		ctx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		pid, err := requestUnityImport(ctx, project, packages...)
		if err != nil {
			return unityImportResult{}, err
		}
		focusUnityWindow(project, pid)
		return unityImportResult{How: "dialog"}, nil
	}
	if err := startImportEditor(ctx, project, "-importPackage", packages[0]); err != nil {
		return unityImportResult{}, err
	}
	return unityImportResult{How: "launch"}, nil
}

func startImportEditor(ctx context.Context, project string, args ...string) error {
	exe, _, msg := findUnity(project)
	if exe == "" {
		return errors.New(msg)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	cmd := exec.Command(exe, append([]string{"-projectPath", project}, args...)...)
	cmd.Dir = project
	if err := cmd.Start(); err != nil {
		return errors.New("启动 Unity 失败：" + err.Error())
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

// 只投递到目标工程。Unity 先改名认领，桌面端取消时删除未认领的请求，两者只有一个能成功。
func requestUnityImport(ctx context.Context, project string, packages ...string) (uint32, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	dir := filepath.Join(filepath.Dir(modinfoPath(project)), "imports")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return 0, err
	}
	tmp, err := os.CreateTemp(dir, "import-*")
	if err != nil {
		return 0, err
	}
	defer os.Remove(tmp.Name())
	deadline, _ := ctx.Deadline()
	requestBody := map[string]any{"project": project, "packagePath": packages[0], "expires": deadline.UnixMilli()}
	if len(packages) > 1 {
		requestBody["packagePaths"] = packages
	}
	err = json.NewEncoder(tmp).Encode(requestBody)
	closeErr := tmp.Close()
	if err != nil {
		return 0, err
	}
	if closeErr != nil {
		return 0, closeErr
	}
	request := tmp.Name() + ".request"
	if err := os.Rename(tmp.Name(), request); err != nil {
		return 0, err
	}
	defer os.Remove(request)
	claimed, reply := request+".claimed", request+".reply"
	tick := time.NewTicker(150 * time.Millisecond)
	defer tick.Stop()
	for {
		if data, err := readShared(reply); err == nil {
			var response struct {
				PID   uint32
				Error string
			}
			_ = os.Remove(reply)
			_ = os.Remove(claimed)
			if json.Unmarshal(data, &response) != nil || response.PID == 0 {
				return 0, errors.New("目标 Unity 工程返回了无效的导入回执，请先检查该工程")
			}
			if response.Error != "" {
				return 0, errors.New(response.Error)
			}
			return response.PID, nil
		}
		select {
		case <-tick.C:
		case <-ctx.Done():
			if os.Remove(request) == nil {
				return 0, errUnityImportNotReceived
			}
			return 0, errors.New("未收到目标 Unity 工程的导入回执，请先检查该工程是否已弹出导入窗口")
		}
	}
}
