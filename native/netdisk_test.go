package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestParsePanShare(t *testing.T) {
	tests := []struct{ text, code, link, wantCode string }{
		{"链接：https://pan.baidu.com/s/1Ab_c  提取码：ｘY12", "", "https://pan.baidu.com/s/1Ab_c", "xY12"},
		{"yun.baidu.com/share/init?surl=ABC&pwd=a123", "b456", "https://pan.baidu.com/share/init?surl=ABC", "b456"},
		{"https://pan.baidu.com/s/1Ab_c?pwd=C012", "", "https://pan.baidu.com/s/1Ab_c", "C012"},
		{"https://evil.example/pan.baidu.com/s/1Ab_c", "", "", ""},
		{"https://maliciouspan.baidu.com/s/1Ab_c", "", "", ""},
		{"https://pan.baidu.com/s/1Ab_c", "xx", "", ""},
	}
	for _, tt := range tests {
		link, code, err := parsePanShare(tt.text, tt.code)
		if link != tt.link || code != tt.wantCode || (err != nil) != (tt.link == "") {
			t.Errorf("parsePanShare(%q) = %q %q %v", tt.text, link, code, err)
		}
	}
}

func TestNetdiskSetupRequiresAdminAndChecksRelease(t *testing.T) {
	var archive bytes.Buffer
	writer := zip.NewWriter(&archive)
	const member = "bdpan/bdpan.exe"
	file, err := writer.Create(member)
	if err != nil {
		t.Fatal(err)
	}
	binary := []byte("test component")
	if _, err := file.Write(binary); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if requests.Add(1) == 1 {
			_, _ = w.Write([]byte("wrong archive"))
			return
		}
		_, _ = w.Write(archive.Bytes())
	}))
	defer server.Close()
	dataDir := t.TempDir()
	lib := &library{dataDir: dataDir}
	lib.netdisk = openNetdiskQueue(lib, &testNetdiskDriver{})
	bin := filepath.Join(dataDir, "managed", "bdpan.exe")
	hash := fmt.Sprintf("%x", sha256.Sum256(binary))
	lib.netdisk.setup = &bdpanSetup{bin: bin, release: bdpanRelease{
		url: server.URL, archiveHash: fmt.Sprintf("%x", sha256.Sum256(archive.Bytes())), binaryHash: hash, member: member,
	}}
	call := func(method, role string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, "/api/netdisk", strings.NewReader(`{"action":"setup"}`))
		w := httptest.NewRecorder()
		lib.handleNetdisk(w, req.WithContext(context.WithValue(req.Context(), ctxKey{}, &account{Role: role})))
		return w
	}
	if reply := call(http.MethodGet, roleAdmin); !strings.Contains(reply.Body.String(), `"setupAvailable":true`) || lib.netdisk.enabled() {
		t.Fatalf("首次打开应提示管理员启用：%s", reply.Body.String())
	}
	if reply := call(http.MethodPost, roleMember); reply.Code != http.StatusForbidden || requests.Load() != 0 {
		t.Fatal("成员不能触发服务器安装")
	}
	if reply := call(http.MethodPost, roleAdmin); reply.Code != http.StatusBadGateway || verifiedBDPanFile(bin, hash) || lib.netdisk.enabled() {
		t.Fatalf("校验失败时不应写入或启用组件：%s", reply.Body.String())
	}
	if reply := call(http.MethodPost, roleAdmin); reply.Code != http.StatusOK || !verifiedBDPanFile(bin, hash) || !lib.netdisk.enabled() {
		t.Fatalf("重试应能启用并校验私有目录中的组件：%s", reply.Body.String())
	}
	if reply := call(http.MethodGet, roleAdmin); !strings.Contains(reply.Body.String(), `"setupAvailable":false`) || !strings.Contains(reply.Body.String(), `"enabled":true`) {
		t.Fatalf("安装后应恢复授权与下载入口：%s", reply.Body.String())
	}
	if reply := call(http.MethodPost, roleAdmin); reply.Code != http.StatusOK || requests.Load() != 2 {
		t.Fatal("重复启用时应复用已安装组件")
	}
}

type testNetdiskDriver struct {
	transfers, downloads int
	failDownload         bool
}

func (*testNetdiskDriver) authorized(context.Context) error { return nil }

func (d *testNetdiskDriver) transfer(context.Context, netdiskJob) (string, error) {
	d.transfers++
	return "/test/confirmed", nil
}

func (d *testNetdiskDriver) download(_ context.Context, job netdiskJob, stage string) error {
	d.downloads++
	if job.Remote != "/test/confirmed" {
		return errors.New("转存路径尚未保存")
	}
	if d.failDownload {
		return errors.New("下载中断")
	}
	if err := os.Mkdir(filepath.Join(stage, "payload"), 0o700); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(stage, "payload", "Outfit.unitypackage"), []byte("test-asset"), 0o600)
}

func TestNetdiskLifecycle(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "分类/Existing.zip")
	lib := newTestLibrary(t, root)
	lib.accounts = loadAccounts(lib.dataDir)
	lib.bootstrapAdmin("tester:tester-pass")
	user := lib.accounts.userByName("tester")
	driver := &testNetdiskDriver{failDownload: true}
	q := openNetdiskQueue(lib, driver)
	id, err := q.enqueue(user, "https://pan.baidu.com/s/1Test?pwd=abcd", "", "网盘测试", "0/分类", "")
	if err != nil {
		t.Fatal(err)
	}
	second, err := q.enqueue(user, "https://pan.baidu.com/s/1Test", "abcd", "", "0/分类", "")
	if second != id || err != nil {
		t.Fatalf("重复提交创建了新任务：%q，%v", second, err)
	}
	job, ok := q.claim()
	if !ok || q.process(context.Background(), &job) == nil {
		t.Fatal("测试下载应在转存完成后失败")
	}
	driver.failDownload = false
	q = openNetdiskQueue(lib, driver) // 模拟下载中途关闭服务
	job, ok = q.claim()
	if !ok || job.Stage != "download" || job.Link != "" || job.Code != "" {
		t.Fatalf("恢复时应直接下载并清除旧凭据：%+v", job)
	}
	if err := q.process(context.Background(), &job); err != nil {
		t.Fatal(err)
	}
	lib.mu.Lock()
	if lib.rescanTimer != nil {
		lib.rescanTimer.Stop()
	}
	lib.mu.Unlock()
	if driver.transfers != 1 || driver.downloads != 2 ||
		!fileExists(root, "分类/网盘测试/Outfit.unitypackage") || q.jobs[id].Status != "done" {
		t.Fatalf("应只转存一次并完成入库：%+v", q.jobs[id])
	}
	lib.netdisk = q
	w := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/netdisk", nil)
	lib.handleNetdisk(w, req.WithContext(context.WithValue(req.Context(), ctxKey{}, user)))
	if w.Code != 200 || strings.Contains(w.Body.String(), "abcd") || strings.Contains(w.Body.String(), "1Test") ||
		!strings.Contains(w.Body.String(), "\"status\":\"done\"") {
		t.Fatalf("网盘任务状态错误或包含凭据：%s", w.Body.String())
	}
}

func TestBdpanReplyShapes(t *testing.T) {
	for _, raw := range []string{
		`{"count":1,"files":[{"path":"/apps/bdpan/dir/P.zip"}]}`,
		`{"code":0,"data":{"count":1,"files":[{"path":"/apps/bdpan/dir/P.zip"}]}}`,
	} {
		reply, err := parseBdpanReply([]byte(raw))
		if err != nil || reply.Count != 1 || len(reply.Files) != 1 {
			t.Fatalf("无法识别转存结果：%+v %v", reply, err)
		}
	}
	reply, err := parseBdpanReply([]byte(`{"code":0,"data":{"status":"submitted","task_id":"123"}}`))
	if err != nil || reply.Status != "submitted" || string(reply.Task) != `"123"` || len(reply.Files) != 0 {
		t.Fatalf("只收到提交确认时不能认作完成：%+v %v", reply, err)
	}
}

func TestFnosDownloadTaskMatching(t *testing.T) {
	tasks, err := decodeFnosDownloadTasks([]byte(`{"code":0,"data":{"list":[
		{"savePath":"/vol1/library/.vrc-netdisk-job/.fnos-download/File.zip","status":5},
		{"targetPath":"/vol1/library/.vrc-netdisk-job/.fnos-download-old","status":5},
		{"targetPath":"/vol1/library/.vrc-netdisk-job/.fnos-download","status":6,"failCode":42610}
	]}}`))
	if err != nil || len(tasks) != 3 {
		t.Fatalf("无法读取飞牛下载清单：%+v，%v", tasks, err)
	}
	dir := "/vol1/library/.vrc-netdisk-job/.fnos-download"
	if !tasks[0].in(dir) || tasks[1].in(dir) || !tasks[2].in(dir) || tasks[2].FailCode != 42610 {
		t.Fatalf("飞牛任务必须匹配自己的暂存目录：%+v", tasks)
	}
}
