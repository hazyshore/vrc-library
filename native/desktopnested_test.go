package main

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

type archiveFixtureMember struct {
	name   string
	data   []byte
	method uint16
}

func desktopArchiveFixture(t *testing.T, entries ...archiveFixtureMember) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, entry := range entries {
		w, err := zw.CreateHeader(&zip.FileHeader{Name: entry.name, Method: entry.method})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(entry.data); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestNestedDesktopPackages(t *testing.T) {
	dir := t.TempDir()
	eku := desktopArchiveFixture(t, archiveFixtureMember{"Hair.unitypackage", []byte("eku"), zip.Deflate})
	shinano := desktopArchiveFixture(t, archiveFixtureMember{"Hair.unitypackage", []byte("shinano"), zip.Store})
	models := desktopArchiveFixture(t,
		archiveFixtureMember{"モデル/Eku.zip", eku, zip.Store},
		archiveFixtureMember{"モデル/Shinano.zip", shinano, zip.Deflate},
		archiveFixtureMember{"broken.zip", []byte("not zip"), zip.Store},
	)
	material := desktopArchiveFixture(t,
		archiveFixtureMember{"Shared.unitypackage", []byte("material"), zip.Deflate},
		archiveFixtureMember{"notes.txt", []byte("docs"), zip.Store},
	)
	file := filepath.Join(dir, "Fullset.zip")
	if err := os.WriteFile(file, desktopArchiveFixture(t,
		archiveFixtureMember{"direct.unitypackage", []byte("direct"), zip.Store},
		archiveFixtureMember{"Full/Models.zip", models, zip.Store},
		archiveFixtureMember{"Full/【先装这个】Material.zip", material, zip.Deflate},
	), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	pkgs, err := nestedDesktopPackages(ctx, file, dir)
	if len(pkgs) != 4 || err == nil || !strings.Contains(err.Error(), "broken.zip") {
		t.Fatalf("应保留可读包并提示坏子包：%+v %v", pkgs, err)
	}
	expected := []string{"direct", "eku", "shinano", "material"}
	for i, p := range pkgs {
		rc, n, err := openNestedDesktopPackage(ctx, file, dir, p.Archives, p.Entry)
		if err != nil {
			t.Fatal(err)
		}
		body, readErr := io.ReadAll(rc)
		closeErr := rc.Close()
		if readErr != nil || closeErr != nil || n != int64(len(body)) || string(body) != expected[i] {
			t.Fatalf("选中的包不符：%+v %d %q %v %v", p, n, body, readErr, closeErr)
		}
	}
	if !slices.Equal(pkgs[1].Archives, []string{"Full/Models.zip", "モデル/Eku.zip"}) {
		t.Fatalf("应保留完整原始路径：%+v", pkgs[1])
	}
	for _, args := range []struct {
		chain []string
		entry string
	}{
		{[]string{"../Models.zip"}, "Hair.unitypackage"},
		{pkgs[3].Archives, "notes.txt"},
		{nil, "Hair.unitypackage"},
	} {
		if rc, _, err := openNestedDesktopPackage(ctx, file, dir, args.chain, args.entry); err == nil {
			rc.Close()
			t.Fatalf("应拒绝不匹配的路径：%+v", args)
		}
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 1 {
		t.Fatalf("临时子压缩包应清理：%v %v", files, err)
	}
}

func TestDesktopNestedLocalReadOnly(t *testing.T) {
	file := os.Getenv("VRC_NESTED_ARCHIVE_PROBE")
	if file == "" {
		t.Skip("未提供本地只读验证样本")
	}
	scratch := t.TempDir()
	pkgs, err := nestedDesktopPackages(context.Background(), file, scratch)
	if err != nil {
		t.Fatal(err)
	}
	var eku, material bool
	for _, p := range pkgs {
		label := strings.ToLower(p.Entry)
		if !strings.Contains(label, "eku_") && !strings.Contains(label, "__material_") {
			continue
		}
		rc, n, err := openNestedDesktopPackage(context.Background(), file, scratch, p.Archives, p.Entry)
		if err != nil {
			t.Fatal(err)
		}
		count, readErr := io.Copy(io.Discard, rc)
		closeErr := rc.Close()
		if n != count || n != p.Size || readErr != nil || closeErr != nil {
			t.Fatalf("定向读取不完整：%+v %d %v %v", p, count, readErr, closeErr)
		}
		t.Logf("%s → %s (%d bytes)", strings.Join(p.Archives, " → "), p.Entry, n)
		eku = eku || strings.Contains(label, "eku_")
		material = material || strings.Contains(label, "__material_")
	}
	if len(pkgs) != 14 || !eku || !material {
		t.Fatalf("样本目录结果不符：%+v", pkgs)
	}
}
