package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func uploadTestDigest(content string) string {
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])
}

func uploadTestPost(t *testing.T, h http.Handler, endpoint string, body any) map[string]any {
	t.Helper()
	data, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, endpoint, bytes.NewReader(data)))
	if w.Code != 200 {
		t.Fatalf("%s: %d %s", endpoint, w.Code, w.Body.String())
	}
	var result map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	return result
}

func uploadTestCheck(t *testing.T, h http.Handler, req uploadCheckRequest) map[string]any {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); {
		result := uploadTestPost(t, h, "/api/upload/check", req)
		id, ok := result["id"].(string)
		if !ok {
			return result
		}
		req = uploadCheckRequest{ID: id}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("查重没有结束")
	return nil
}

func TestUploadCheckMatchesBytesAndReportsWhere(t *testing.T) {
	root := t.TempDir()
	for rel, body := range map[string]string{
		"Clothes/Same Size.zip":     "abcd",
		"Clothes/Other Name.zip":    "abcd",
		"Clothes/Sub/Unrelated.zip": "efgh",
		"Elsewhere/Copied.zip":      "ijkl",
		"Elsewhere/Readme.txt":      "instructions",
	} {
		file := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	lib := newTestLibrary(t, root)
	h := lib.routes()
	check := func(name, content string, keep bool) map[string]any {
		return uploadTestCheck(t, h, uploadCheckRequest{
			Target: "0/Clothes", Name: name, Size: int64(len(content)), Digest: uploadTestDigest(content), Keep: keep,
		})
	}
	if target, ok := check("Rename.zip", "abcd", true)["target"].(map[string]any); !ok || target["path"] != "0/Clothes" {
		t.Fatalf("同分类内改名的内容应直接跳过：%v", target)
	}
	if matches, ok := check("New Copy.zip", "ijkl", false)["elsewhere"].([]any); !ok ||
		len(matches) != 1 || matches[0].(map[string]any)["path"] != "0/Elsewhere" {
		t.Fatalf("应显示另一分类的副本：%v", matches)
	}
	if matches, ok := check("New Readme.txt", "instructions", false)["elsewhere"].([]any); !ok || len(matches) != 1 {
		t.Fatalf("应识别独立的说明文件：%v", matches)
	}
	if result := check("New Copy.zip", "ijkl", true); len(result) != 0 {
		t.Fatalf("主动上传后应允许其他分类有副本：%v", result)
	}
	if result := check("Same Size.zip", "zyxw", false); len(result) != 0 {
		t.Fatalf("同名同大小但内容不同应继续上传：%v", result)
	}
	if err := os.Remove(filepath.Join(root, "Elsewhere", "Copied.zip")); err != nil {
		t.Fatal(err)
	}
	if result := check("New Copy.zip", "ijkl", false); len(result) != 0 {
		t.Fatalf("过期索引不应跳过上传：%v", result)
	}
	data, err := json.Marshal(uploadCheckRequest{
		Target: "0/.vrc-回收站", Name: "Copy.zip", Size: 4, Digest: uploadTestDigest("abcd"),
	})
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/upload/check", bytes.NewReader(data)))
	if w.Code != http.StatusNotFound {
		t.Fatalf("查重不能查看隐藏目录：%d %s", w.Code, w.Body.String())
	}
}

func TestUploadSessionsDistinguishSameNameAndSize(t *testing.T) {
	root := t.TempDir()
	lib := newTestLibrary(t, root)
	h := lib.routes()
	start := func(body string) string {
		reply := uploadTestPost(t, h, "/api/upload/start", map[string]any{
			"target": "0", "name": "Same.zip", "size": len(body), "sha256": uploadTestDigest(body),
		})
		return reply["id"].(string)
	}
	first := start("abcd")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPut, "/api/upload/chunk?id="+first+"&offset=0", strings.NewReader("ab")))
	if w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	if start("abcd") != first || start("wxyz") == first {
		t.Fatal("续传应复用内容相同的会话，并给不同内容创建新会话")
	}
}
