package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestImportUsesSelectedOpenProject(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	root := t.TempDir()
	a := filepath.Join(root, "A", "Avatar")
	b := filepath.Join(root, "B", "Avatar")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, project := range []string{a, b} {
		must(os.MkdirAll(filepath.Join(project, "Temp"), 0o755))
		must(os.MkdirAll(filepath.Join(project, "Packages"), 0o755))
		must(os.MkdirAll(filepath.Join(project, "ProjectSettings"), 0o755))
		must(os.WriteFile(filepath.Join(project, "ProjectSettings", "ProjectVersion.txt"), []byte("m_EditorVersion: 2022.3.22f1\n"), 0o600))
		name, err := windows.UTF16PtrFromString(filepath.Join(project, "Temp", "UnityLockFile"))
		must(err)
		lock, err := windows.CreateFile(name, windows.GENERIC_WRITE, 0, nil, windows.CREATE_NEW, windows.FILE_ATTRIBUTE_NORMAL, 0)
		must(err)
		t.Cleanup(func() { _ = windows.CloseHandle(lock) })
		if !unityHasProjectOpen(project) {
			t.Fatal("测试工程应该显示为已打开", project)
		}
	}
	must(os.MkdirAll(filepath.Dir(vccSettingsPath()), 0o755))
	settings, err := json.Marshal(map[string]any{"userProjects": []string{b, a}})
	must(err)
	must(os.WriteFile(vccSettingsPath(), settings, 0o600))
	app := &desktopApp{dataDir: root, cfg: config{Current: &modProject{Path: b}}}
	pkg := filepath.Join(root, "衣服.unitypackage")
	writePackage(t, pkg, map[string][2]string{gPrefab: {"Assets/Outfit.prefab", "outfit"}})
	scan, err := scanUnityPackage(pkg, nil)
	must(err)
	old := modCurrent
	defer func() { modCurrent = old }()
	pkg2 := filepath.Join(root, "模型.unitypackage")
	writePackage(t, pkg2, map[string][2]string{gMat: {"Assets/Hair.mat", "material"}})
	job := &modJob{ID: "job-a", Phase: "ready", ctx: context.Background(), Scan: scan, Files: []string{pkg, pkg2},
		Records: []importRecord{{Item: "outfit", Entry: "material.unitypackage"}, {Item: "outfit", Entry: "model.unitypackage"}}}
	modCurrent = job
	post := func(action, project, id string) *httptest.ResponseRecorder {
		body, _ := json.Marshal(map[string]string{"path": project, "job": id})
		req := httptest.NewRequest("POST", "/api/mod/"+action, strings.NewReader(string(body)))
		req.Header.Set("X-VRC-Desktop", "1")
		w := httptest.NewRecorder()
		app.ServeHTTP(w, req)
		return w
	}
	for _, call := range [][3]string{{"import", a, job.ID}, {"inspect", a, "other-job"}} {
		if w := post(call[0], call[1], call[2]); w.Code != 409 {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	if w := post("inspect", a, job.ID); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	for _, action := range []string{"inspect", "import"} {
		if w := post(action, b, job.ID); w.Code != 409 {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	var result unityImportResult
	w := post("import", a, job.ID)
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.How != "manual" || len(result.PackagePaths) != 2 || result.PackagePaths[0] != pkg || len(app.readHistory()) != 0 {
		t.Fatal("旧插件只能提供手动导入，不能登记成功", w.Code, w.Body.String())
	}
	must(installPlugin(a))
	reply := make(chan *httptest.ResponseRecorder, 1)
	go func() { reply <- post("import", a, job.ID) }()
	request := waitImportRequest(t, a)
	if _, err := os.Stat(filepath.Join(filepath.Dir(modinfoPath(b)), "imports")); !os.IsNotExist(err) {
		t.Fatal("当前改模 B 不应收到 A 的导入请求", err)
	}
	raw, err := os.ReadFile(request)
	must(err)
	var payload struct {
		Project, PackagePath string
		PackagePaths         []string
	}
	must(json.Unmarshal(raw, &payload))
	if payload.Project != a || payload.PackagePath != pkg || len(payload.PackagePaths) != 2 || payload.PackagePaths[1] != pkg2 {
		t.Fatalf("投递到了错误的工程或包：%+v", payload)
	}
	must(os.Rename(request, request+".claimed"))
	must(os.WriteFile(request+".reply", []byte(`{"pid":4294967295}`), 0o600))
	select {
	case w = <-reply:
	case <-time.After(5 * time.Second):
		t.Fatal("收到 Unity 回执后应返回")
	}
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"dialog"`) {
		t.Fatal(w.Code, w.Body.String())
	}
	if w = post("import", a, job.ID); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	history := app.readHistory()
	if len(history[strings.ToLower(a)]) != 2 || len(history[strings.ToLower(b)]) != 0 || app.cfg.Current.Path != b {
		t.Fatalf("历史和当前改模不应串工程：%+v", history)
	}
}

func TestCanceledImportWithdrawsPendingRequest(t *testing.T) {
	project := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := requestUnityImport(ctx, project, filepath.Join(project, "test.unitypackage"))
		done <- err
	}()
	file := waitImportRequest(t, project)
	cancel()
	if err := <-done; err == nil || !errors.Is(err, errUnityImportNotReceived) {
		t.Fatal(err)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatal("取消后 Unity 不能再认领请求", err)
	}
}

func waitImportRequest(t *testing.T, project string) string {
	t.Helper()
	dir := filepath.Join(filepath.Dir(modinfoPath(project)), "imports")
	for deadline := time.Now().Add(4 * time.Second); time.Now().Before(deadline); {
		files, err := filepath.Glob(filepath.Join(dir, "*.request"))
		if err != nil {
			t.Fatal(err)
		}
		if len(files) == 1 {
			return files[0]
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatal("没有收到导入请求", project)
	return ""
}

func TestClaimedImportCannotOfferBlindRetry(t *testing.T) {
	project := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := requestUnityImport(ctx, project, filepath.Join(project, "test.unitypackage"))
		done <- err
	}()
	file := waitImportRequest(t, project)
	if err := os.Rename(file, file+".claimed"); err != nil {
		t.Fatal(err)
	}
	cancel()
	if err := <-done; err == nil || errors.Is(err, errUnityImportNotReceived) || !strings.Contains(err.Error(), "导入回执") {
		t.Fatal(err)
	}
}

func TestImportRetryAfterConfirmedWithdrawal(t *testing.T) {
	project := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := requestUnityImport(ctx, project, filepath.Join(project, "test.unitypackage"))
		done <- err
	}()
	first := waitImportRequest(t, project)
	cancel()
	if err := <-done; !errors.Is(err, errUnityImportNotReceived) {
		t.Fatal(err)
	}
	ctx, cancel = context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	go func() {
		_, err := requestUnityImport(ctx, project, filepath.Join(project, "test.unitypackage"))
		done <- err
	}()
	second := waitImportRequest(t, project)
	if second == first {
		t.Fatal("重试应有新的投递文件")
	}
	if err := os.Rename(second, second+".claimed"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(second+".reply", []byte(`{"pid":123}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
