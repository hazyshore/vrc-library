package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDockerUpdateRedirectOnlyToGitHubAssetService(t *testing.T) {
	from, _ := http.NewRequest("GET", "https://github.com/"+officialReleaseRepo+"/releases/download/v0.165.0/app.tar.gz", nil)
	for _, target := range []struct {
		url  string
		want bool
	}{
		{"https://release-assets.githubusercontent.com/example?token=asset", true},
		{"https://objects.githubusercontent.com/example", true},
		{"http://release-assets.githubusercontent.com/example", false},
		{"https://release-assets.githubusercontent.com.evil.example/example", false},
		{"https://release-assets.githubusercontent.com:444/example", false},
		{"https://private.example/example", false},
	} {
		req, _ := http.NewRequest("GET", target.url, nil)
		req.Header.Set("Authorization", "Bearer fixture")
		req.Header.Set("Referer", "https://github.com/")
		if got := dockerUpdateRedirect(req, []*http.Request{from}); (got == nil) != target.want {
			t.Errorf("%s: redirect error = %v", target.url, got)
		}
		if target.want && (req.Header.Get("Authorization") != "" || req.Header.Get("Referer") != "") {
			t.Errorf("%s: private headers followed redirect", target.url)
		}
	}
}

func TestDockerUpdateSignatureBindsRelease(t *testing.T) {
	public, private, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	artifact := dockerUpdateArtifact{
		Arch: "amd64", URL: "https://updates.example.com/app.tar.gz",
		SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte("package"))),
	}
	release := appRelease{Version: "0.160.10", Artifact: &artifact}
	message := []byte(fmt.Sprintf("vrc-library docker linux/amd64\n0.160.10\n%s\n%s\n", artifact.SHA256, artifact.URL))
	artifact.Signature = hex.EncodeToString(ed25519.Sign(private, message))
	if !verifyDockerUpdate(&release, public, "amd64") || verifyDockerUpdate(&release, public, "arm64") {
		t.Fatal("签名必须与容器架构一致")
	}
	if !newerAppRelease("0.160.10", "0.160.9") || newerAppRelease("0.160.2", "0.160.10") || newerAppRelease("0.160.10", "0.160.10") {
		t.Fatal("线上更新必须比较数字版本并拒绝降级")
	}
	for _, changed := range []appRelease{
		{Version: "0.160.9", Artifact: &artifact},
		{Version: release.Version, Artifact: &dockerUpdateArtifact{Arch: artifact.Arch, URL: "https://other.example.com/pkg", SHA256: artifact.SHA256, Signature: artifact.Signature}},
		{Version: release.Version, Artifact: &dockerUpdateArtifact{Arch: artifact.Arch, URL: artifact.URL, SHA256: strings.Repeat("0", 64), Signature: artifact.Signature}},
	} {
		if verifyDockerUpdate(&changed, public, "amd64") {
			t.Fatalf("签名接受了被修改的更新条目：%+v", changed)
		}
	}
}

func TestDockerUpdateDownloadAndPackageChecks(t *testing.T) {
	const body = "signed package"
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		wanted := ""
		if r.URL.Path == "/same-origin" {
			wanted = "Bearer test-secret"
		}
		if r.Header.Get("Authorization") != wanted {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()
	dir := t.TempDir()
	file, err := os.CreateTemp(dir, "package-")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	artifact := dockerUpdateArtifact{URL: srv.URL + "/same-origin", SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte(body)))}
	if err := downloadDockerUpdate(srv.Client(), file, &artifact, srv.URL+"/feed", "test-secret"); err != nil {
		t.Fatal(err)
	}
	artifact.URL = srv.URL + "/other-origin"
	if err := downloadDockerUpdate(srv.Client(), file, &artifact, "https://feed.example.com/json", "test-secret"); err != nil {
		t.Fatalf("版本源凭据不能传给其他主机：%v", err)
	}
	artifact.SHA256 = strings.Repeat("0", 64)
	if err := downloadDockerUpdate(srv.Client(), file, &artifact, "https://feed.example.com/json", ""); err == nil {
		t.Fatal("不同内容必须被拒绝")
	}
	extraction := filepath.Join(dir, "extract")
	if err := os.Mkdir(extraction, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, entry := range []*tar.Header{
		{Name: "../outside", Typeflag: tar.TypeReg, Size: 1},
		{Name: "vrc-library", Typeflag: tar.TypeSymlink, Linkname: "../outside"},
		{Name: "CHANGELOG.md", Typeflag: tar.TypeReg, Size: 1},
	} {
		var data bytes.Buffer
		compressed := gzip.NewWriter(&data)
		archive := tar.NewWriter(compressed)
		if err := archive.WriteHeader(entry); err != nil {
			t.Fatal(err)
		}
		if entry.Size != 0 {
			_, _ = archive.Write([]byte("x"))
		}
		_ = archive.Close()
		_ = compressed.Close()
		if err := unpackDockerUpdate(&data, extraction, "amd64"); err == nil {
			t.Fatalf("不完整或越界路径的更新包应被拒绝：%s", entry.Name)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "outside")); !os.IsNotExist(err) {
		t.Fatal("提取不能写到目标之外")
	}
}
