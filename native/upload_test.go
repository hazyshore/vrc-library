package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type brokenBody struct{ sent bool }

func TestFreeNameStopsOnLookupError(t *testing.T) {
	dir := t.TempDir()
	if _, err := freeName(dir, "invalid\x00.zip"); err == nil {
		t.Fatal("invalid path should return its filesystem error")
	}
	touch(t, dir, "valid.zip", "valid (2).zip")
	if name, err := freeName(dir, "valid.zip"); err != nil || name != "valid (3).zip" {
		t.Fatalf("existing files must still be preserved: %q, %v", name, err)
	}
}

func (b *brokenBody) Read(p []byte) (int, error) {
	if b.sent {
		return 0, io.ErrUnexpectedEOF
	}
	b.sent = true
	return copy(p, "partial"), nil
}

func TestUploadChunkInterruptedIsRetryable(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "Uploads/existing.zip")
	lib := newTestLibrary(t, root)
	h := lib.routes()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("POST", "/api/upload/start", strings.NewReader(`{"target":"0/Uploads","name":"a.zip","size":100}`)))
	var begin map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &begin)
	id, _ := begin["id"].(string)
	url := "/api/upload/chunk?id=" + id + "&offset=0"
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("PUT", url, &brokenBody{}))
	if w.Code != 408 {
		t.Fatalf("interrupted chunk must tell the page to retry: %d %s", w.Code, w.Body.String())
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("PUT", url, strings.NewReader(strings.Repeat("x", 101))))
	if w.Code != 400 {
		t.Fatalf("oversized chunk is not retryable: %d %s", w.Code, w.Body.String())
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("PUT", url, strings.NewReader(strings.Repeat("x", 100))))
	if w.Code != 200 {
		t.Fatalf("retry after interruption must start from the same offset: %d %s", w.Code, w.Body.String())
	}
}

// 点取消后队列马上开始下一个文件，开始时会读所有会话的 meta.json，Windows 上正在读的文件删不掉。
func TestUploadCancelWhileNextStartReadsSessions(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "Uploads/existing.zip")
	lib := newTestLibrary(t, root)
	h := lib.routes()
	post := func(url, body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("POST", url, strings.NewReader(body)))
		return w
	}
	for i := 0; i < 200; i++ {
		var begin map[string]any
		_ = json.Unmarshal(post("/api/upload/start", `{"target":"0/Uploads","name":"a.zip","size":100}`).Body.Bytes(), &begin)
		id, _ := begin["id"].(string)
		dir, _, err := lib.findUpload(id, "")
		if err != nil {
			t.Fatal(err)
		}
		stop, done := make(chan struct{}), make(chan struct{})
		go func() {
			defer close(done)
			for {
				select {
				case <-stop:
					return
				default:
					_, _ = readUploadMeta(dir)
				}
			}
		}()
		w := post("/api/upload/cancel", `{"id":"`+id+`"}`)
		close(stop)
		<-done
		if w.Code != 200 {
			t.Fatalf("round %d: cancel must survive a concurrent session scan: %d %s", i, w.Code, w.Body.String())
		}
	}
}

func TestUploadCancelAndNextFileWhileRequestBodyIsStalled(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "Uploads/existing.zip")
	lib := newTestLibrary(t, root)
	h := lib.routes()
	call := func(method, url, body string) (int, map[string]any) {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(method, url, strings.NewReader(body)))
		var data map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &data)
		return w.Code, data
	}
	start := func(name string, size int) string {
		t.Helper()
		body, _ := json.Marshal(map[string]any{"target": "0/Uploads", "name": name, "size": size})
		code, data := call("POST", "/api/upload/start", string(body))
		if code != 200 {
			t.Fatalf("start: %d %v", code, data)
		}
		return data["id"].(string)
	}
	stalled := start("stalled.zip", 100)
	reader, writer := io.Pipe()
	t.Cleanup(func() { writer.Close(); reader.Close() })
	chunkDone := make(chan int, 1)
	go func() {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("PUT", "/api/upload/chunk?id="+stalled+"&offset=0", reader))
		chunkDone <- w.Code
	}()
	if _, err := writer.Write([]byte("partial")); err != nil {
		t.Fatal(err)
	}
	// The canceled network request is deliberately kept open. The next file must
	// still start, transfer and finish instead of waiting on the previous reader.
	finished := make(chan error, 1)
	go func() {
		if code, _ := call("POST", "/api/upload/cancel", `{"id":"`+stalled+`"}`); code != 200 {
			finished <- fmt.Errorf("cancel: %d", code)
			return
		}
		body := `{"target":"0/Uploads","name":"next.zip","size":4}`
		code, data := call("POST", "/api/upload/start", body)
		if code != 200 {
			finished <- fmt.Errorf("next start: %d", code)
			return
		}
		next := data["id"].(string)
		if code, _ = call("PUT", "/api/upload/chunk?id="+next+"&offset=0", "next"); code != 200 {
			finished <- fmt.Errorf("next chunk: %d", code)
			return
		}
		if code, _ = call("POST", "/api/upload/finish", `{"id":"`+next+`"}`); code != 200 {
			finished <- fmt.Errorf("next finish: %d", code)
			return
		}
		finished <- nil
	}()
	select {
	case err := <-finished:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("stalled request blocked cancel or the next upload")
	}
	if _, err := os.Stat(filepath.Join(root, uploadDirName, stalled)); !os.IsNotExist(err) {
		t.Fatal("cancel did not remove its own session")
	}
	if _, err := writer.Write([]byte("late bytes")); err != nil {
		t.Fatal(err)
	}
	writer.Close()
	select {
	case code := <-chunkDone:
		if code != 404 {
			t.Fatalf("late canceled chunk: %d", code)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("canceled reader did not finish")
	}
	if fileExists(root, "Uploads/stalled.zip") || string(mustRead(t, filepath.Join(root, "Uploads/next.zip"))) != "next" {
		t.Fatal("canceled upload resurfaced or next upload lost")
	}
}

func TestUploadCompletionIsIdempotentAndLateCancelPreservesPublishedFile(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "Uploads/existing.zip")
	lib := newTestLibrary(t, root)
	h := lib.routes()
	call := func(method, url, body string) (int, map[string]any) {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(method, url, strings.NewReader(body)))
		var data map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &data)
		return w.Code, data
	}
	_, data := call("POST", "/api/upload/start", `{"target":"0/Uploads","name":"done.zip","size":4}`)
	id := data["id"].(string)
	if code, _ := call("PUT", "/api/upload/chunk?id="+id+"&offset=0", "done"); code != 200 {
		t.Fatal(code)
	}
	if code, data := call("POST", "/api/upload/status", `{"id":"`+id+`"}`); code != 200 || data["received"] != float64(4) || data["completed"] == true {
		t.Fatalf("unpublished bytes must not count as a completed upload: %d %v", code, data)
	}
	for i := 0; i < 2; i++ {
		if code, data := call("POST", "/api/upload/finish", `{"id":"`+id+`"}`); code != 200 || data["completed"] != true || data["name"] != "done.zip" {
			t.Fatalf("finish receipt: %d %v", code, data)
		}
	}
	if code, data := call("POST", "/api/upload/cancel", `{"id":"`+id+`"}`); code != 200 || data["completed"] != true {
		t.Fatalf("late cancel must report completion: %d %v", code, data)
	}
	if code, data := call("POST", "/api/upload/status", `{"id":"`+id+`"}`); code != 200 || data["completed"] != true || data["name"] != "done.zip" {
		t.Fatalf("lost finish response should be recoverable: %d %v", code, data)
	}
	if string(mustRead(t, filepath.Join(root, "Uploads/done.zip"))) != "done" || fileExists(root, "Uploads/done (2).zip") {
		t.Fatal("published data deleted or duplicated")
	}
	if _, ok := lib.completedUpload(id, "another-user"); ok {
		t.Fatal("completion receipt exposed to another user")
	}
	if code, _ := call("GET", "/api/upload/cancel", `{"id":"`+id+`"}`); code != 405 {
		t.Fatal("GET must not mutate uploads")
	}
}

func TestUploadConcurrentFinishDoesNotOverwrite(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "Uploads/existing.zip")
	lib := newTestLibrary(t, root)
	h := lib.routes()
	call := func(method, url, body string) (int, map[string]any) {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(method, url, strings.NewReader(body)))
		var data map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &data)
		return w.Code, data
	}
	var ids []string
	for _, value := range []string{"aaaa", "bbbbb"} {
		_, data := call("POST", "/api/upload/start", fmt.Sprintf(`{"target":"0/Uploads","name":"same.zip","size":%d}`, len(value)))
		id := data["id"].(string)
		ids = append(ids, id)
		if code, _ := call("PUT", "/api/upload/chunk?id="+id+"&offset=0", value); code != 200 {
			t.Fatal(code)
		}
	}
	var wg sync.WaitGroup
	gate := make(chan struct{})
	results := make(chan int, 2)
	for _, id := range ids {
		wg.Add(1)
		go func(id string) {
			defer wg.Done()
			<-gate
			code, _ := call("POST", "/api/upload/finish", `{"id":"`+id+`"}`)
			results <- code
		}(id)
	}
	close(gate)
	wg.Wait()
	close(results)
	for code := range results {
		if code != 200 {
			t.Fatal(code)
		}
	}
	a, b := string(mustRead(t, filepath.Join(root, "Uploads/same.zip"))), string(mustRead(t, filepath.Join(root, "Uploads/same (2).zip")))
	if !((a == "aaaa" && b == "bbbbb") || (a == "bbbbb" && b == "aaaa")) {
		t.Fatalf("concurrent uploads overwritten: %q %q", a, b)
	}
}

func TestUploadAllowed(t *testing.T) {
	for name, ok := range map[string]bool{
		"Dress.zip": true, "Dress.7z.001": true, "Dress.part1.rar": true, "cover.PNG": true, "readme.txt": true,
		"evil.exe": false, "../x.zip": false, "a/b.zip": false, ".hidden.zip": false, "@eaDir.zip": false, "": false, "x.sh": false,
	} {
		if err := uploadAllowed(name); (err == nil) != ok {
			t.Errorf("uploadAllowed(%q) = %v", name, err)
		}
	}
}

func TestUploadFlow(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "衣装/Old.zip", "衣装/Dress.zip")
	lib := newTestLibrary(t, root)
	h := lib.routes()
	call := func(method, path string, body []byte) (int, map[string]any) {
		r := httptest.NewRequest(method, path, bytes.NewReader(body))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		var out map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}
	content := bytes.Repeat([]byte("vrc-"), 2500) // 10000 字节
	start := func(name, booth string) (string, float64) {
		body, _ := json.Marshal(map[string]any{"target": "0/衣装", "name": name, "size": len(content), "booth": booth})
		code, out := call("POST", "/api/upload/start", body)
		if code != 200 {
			t.Fatalf("start %s：%d %v", name, code, out)
		}
		return out["id"].(string), out["received"].(float64)
	}
	id, got := start("Dress.zip", "https://booth.pm/ja/items/1234567")
	if got != 0 {
		t.Fatal("新上传应从 0 开始")
	}
	if code, _ := call("PUT", "/api/upload/chunk?id="+id+"&offset=0", content[:4000]); code != 200 {
		t.Fatalf("第一块：%d", code)
	}
	// 页面以为还在 0（比如网络断了没收到回复）：应告诉它实际进度
	if code, out := call("PUT", "/api/upload/chunk?id="+id+"&offset=0", content[:4000]); code != 409 || out["received"].(float64) != 4000 {
		t.Fatalf("进度不一致时应返回实际进度：%d %v", code, out)
	}
	// 断点续传：同一个文件重新开始，接着 4000
	if id2, got := start("Dress.zip", "1234567"); id2 != id || got != 4000 {
		t.Fatalf("应接着上次的进度：%s %v", id2, got)
	}
	if code, _ := call("POST", "/api/upload/finish", []byte(`{"id":"`+id+`"}`)); code != 409 {
		t.Fatalf("没传完不应能完成：%d", code)
	}
	if code, _ := call("PUT", "/api/upload/chunk?id="+id+"&offset=4000", content[4000:]); code != 200 {
		t.Fatalf("第二块：%d", code)
	}
	if code, _ := call("PUT", "/api/upload/chunk?id="+id+"&offset=10000", []byte("extra")); code == 200 {
		t.Fatal("超出文件大小的数据应拒绝")
	}
	code, out := call("POST", "/api/upload/finish", []byte(`{"id":"`+id+`"}`))
	if code != 200 || out["name"] != "Dress (2).zip" || out["renamed"] != true {
		t.Fatalf("同名文件应改名：%d %v", code, out)
	}
	data, err := os.ReadFile(filepath.Join(root, "衣装", "Dress (2).zip"))
	if err != nil || !bytes.Equal(data, content) {
		t.Fatalf("传上去的内容不对：%v", err)
	}
	if _, err := os.Stat(filepath.Join(root, uploadDirName)); !os.IsNotExist(err) {
		t.Fatal("传完后临时文件夹应删掉")
	}
	if lib.settings.BoothBinds["dress (2).zip\x0010000"] != "1234567" {
		t.Fatalf("填了 BOOTH 链接应绑定：%v", lib.settings.BoothBinds)
	}
	// 不接受的类型、跳出目标文件夹的名字、不存在的目标
	for _, body := range []string{
		`{"target":"0/衣装","name":"evil.exe","size":10}`,
		`{"target":"0/衣装","name":"../x.zip","size":10}`,
		`{"target":"0/../..","name":"x.zip","size":10}`,
		`{"target":"0/不存在","name":"x.zip","size":10}`,
		`{"target":"0/衣装","name":"x.zip","size":10,"booth":"not a link"}`,
	} {
		if code, _ := call("POST", "/api/upload/start", []byte(body)); code == 200 {
			t.Errorf("应拒绝：%s", body)
		}
	}
	// 取消
	id3, _ := start("Cancel.zip", "")
	call("POST", "/api/upload/cancel", []byte(`{"id":"`+id3+`"}`))
	if _, err := os.Stat(filepath.Join(root, uploadDirName, id3)); !os.IsNotExist(err) {
		t.Fatal("取消后应删掉")
	}
	// 超过 24 小时没动静的清掉
	id4, _ := start("Stale.zip", "")
	dir := filepath.Join(root, uploadDirName, id4)
	m, _ := readUploadMeta(dir)
	m.Updated = time.Now().Add(-25 * time.Hour).Unix()
	_ = writeUploadMeta(dir, m)
	lib.cleanStaleUploads()
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("过期的上传应清掉")
	}
}

// 上传需要「上传」权限：成员默认没有，管理员勾上后才有
func TestUploadPermission(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "A/x.zip")
	lib := newTestLibrary(t, root)
	lib.accounts = loadAccounts(t.TempDir())
	lib.accounts.bootstrap("boss", "boss-password", nil)
	lib.accounts.adminAction("boss", "create", "kid", "kid-password", "member")
	token, a, _ := lib.accounts.login("kid", "kid-password", "8.8.8.8")
	if a.can(permUpload) {
		t.Fatal("成员默认不应能上传")
	}
	h := lib.routes()
	try := func() int {
		r := httptest.NewRequest("POST", "/api/upload/start", strings.NewReader(`{"target":"0/A","name":"y.zip","size":5}`))
		r.AddCookie(&http.Cookie{Name: sessionCookie, Value: token})
		r.Header.Set(csrfHeader, "1")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	if c := try(); c != 403 {
		t.Fatalf("没有上传权限应拒绝：%d", c)
	}
	lib.accounts.setPerms("kid", map[string]bool{permUpload: true})
	if c := try(); c != 200 {
		t.Fatalf("勾上后应能上传：%d", c)
	}
}

// 上传文件夹：带相对位置，传完建好子文件夹；文件夹里允许贴图源文件；同一位置已有一样的文件就跳过。
func TestUploadFolder(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "衣装/.keep")
	lib := newTestLibrary(t, root)
	h := lib.routes()
	call := func(method, path string, body []byte) (int, map[string]any) {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(method, path, bytes.NewReader(body)))
		var out map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}
	content := []byte("psd-bytes")
	start := func(dir, name string) (int, map[string]any) {
		body, _ := json.Marshal(map[string]any{"target": "0/衣装", "dir": dir, "name": name, "size": len(content)})
		return call("POST", "/api/upload/start", body)
	}
	if code, _ := start("", "body.psd"); code != 400 {
		t.Fatal("散文件不接受 .psd")
	}
	for _, bad := range []string{"../x", ".git", "a/../b", "a//b", "@eaDir"} {
		if code, _ := start(bad, "body.psd"); code != 400 {
			t.Fatalf("不该接受文件夹 %q", bad)
		}
	}
	code, out := start("My Outfit/Textures", "body.psd")
	if code != 200 {
		t.Fatalf("文件夹里的 .psd 应能传：%d %v", code, out)
	}
	id := out["id"].(string)
	if code, _ := call("PUT", "/api/upload/chunk?id="+id+"&offset=0", content); code != 200 {
		t.Fatal("传块失败")
	}
	code, out = call("POST", "/api/upload/finish", []byte(`{"id":"`+id+`"}`))
	if code != 200 || out["path"] != "0/衣装/My Outfit/Textures/body.psd" {
		t.Fatalf("完成：%d %v", code, out)
	}
	if data, err := os.ReadFile(filepath.Join(root, "衣装", "My Outfit", "Textures", "body.psd")); err != nil || !bytes.Equal(data, content) {
		t.Fatal("子文件夹里应有这个文件")
	}
	if out := uploadTestCheck(t, h, uploadCheckRequest{Target: "0/衣装", Dir: "My Outfit/Textures", Name: "Renamed.psd", Size: int64(len(content)), Digest: uploadTestDigest(string(content))}); out["target"] == nil {
		t.Fatalf("同一子目录已有相同内容应跳过：%v", out)
	}
}

func TestUploadProductResumeAndConfirm(t *testing.T) {
	root := t.TempDir()
	touch(t, root, "A/Old.zip")
	lib := newTestLibrary(t, root)
	h := lib.routes()
	body := map[string]any{"target": "0/A", "name": "1234567 Hair.zip", "size": 4, "product": "1234567"}
	id := uploadTestPost(t, h, "/api/upload/start", body)["id"].(string)
	body["product"] = "https://www.payhip.com/b/Hair?utm_source=foo"
	if next := uploadTestPost(t, h, "/api/upload/start", body); next["id"] != id {
		t.Fatal(next)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("PUT", "/api/upload/chunk?id="+id+"&offset=0", strings.NewReader("hair")))
	if w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	for range 2 {
		done := uploadTestPost(t, h, "/api/upload/finish", map[string]string{"id": id})
		if done["sourceWarning"] != "" {
			t.Fatal(done)
		}
	}
	item := &Item{Booth: "1234567", Files: []FileEntry{{Name: "1234567 Hair.zip", Size: 4}}}
	lib.applySources([]*Item{item})
	if item.Booth != "" || item.Source == nil || item.Source.URL != "https://payhip.com/b/Hair" || len(lib.settings.SourceReviews[bindKey(item)].Candidates) != 1 {
		t.Fatalf("来源绑定错误：%+v", item)
	}
}
