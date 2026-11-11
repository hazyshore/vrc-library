package main

import (
	"archive/zip"
	"context"
	"encoding/binary"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestZIPFilenameDecoding(t *testing.T) {
	const rawGBK = "\xb7\xbc\xc8A material.unitypackage"
	extra := func(raw, name string) []byte {
		field := binary.LittleEndian.AppendUint16(nil, 0x7075)
		field = binary.LittleEndian.AppendUint16(field, uint16(5+len(name)))
		field = append(field, 1)
		field = binary.LittleEndian.AppendUint32(field, crc32.ChecksumIEEE([]byte(raw)))
		return append(field, name...)
	}
	for _, tc := range []struct {
		raw, archive, want string
		extra              []byte
		flags              uint16
	}{
		{raw: rawGBK, archive: "6909957 芳華.zip", want: "芳華 material.unitypackage"},
		{raw: "\x96F\x89\xd8 for airi.unitypackage", archive: "6909957 芳華.zip", want: "芳華 for airi.unitypackage"},
		{raw: "\xb6\xc0\xb6\xc5.unitypackage", archive: "hair.zip", want: "ｶﾀｶﾅ.unitypackage"},
		{raw: "日文ファイル.unitypackage", want: "日文ファイル.unitypackage"},
		{raw: "material.unitypackage", extra: extra("material.unitypackage", "芳華.unitypackage"), want: "芳華.unitypackage"},
		{raw: rawGBK, archive: "芳華.zip", extra: extra("unrelated", "错误.unitypackage"), want: "芳華 material.unitypackage"},
		{raw: "正しい.unitypackage", flags: 0x800, extra: extra("正しい.unitypackage", "其他.unitypackage"), want: "正しい.unitypackage"},
	} {
		file := &zip.File{FileHeader: zip.FileHeader{Name: tc.raw, NonUTF8: tc.flags == 0, Extra: tc.extra, Flags: tc.flags}}
		if got := zipName(file, tc.archive); got != tc.want {
			t.Errorf("原名称 %q，外层包 %q：得到 %q，期望 %q", tc.raw, tc.archive, got, tc.want)
		}
	}
}

func TestLegacyZIPNamesSelectNestedPackage(t *testing.T) {
	for _, method := range []uint16{zip.Store, zip.Deflate} {
		dir := t.TempDir()
		archive := filepath.Join(dir, "6909957 芳華.zip")
		const rawTitle = "\xb7\xbc\xc8A"
		child := desktopArchiveFixture(t, archiveFixtureMember{rawTitle + " material.unitypackage", []byte("material"), zip.Store})
		outer := desktopArchiveFixture(t, archiveFixtureMember{"6909957 " + rawTitle + "_material.zip", child, method})
		if err := os.WriteFile(archive, outer, 0o600); err != nil {
			t.Fatal(err)
		}
		ctx := context.Background()
		pkgs, err := nestedDesktopPackages(ctx, archive, dir)
		if err != nil || len(pkgs) != 1 {
			t.Fatalf("读取方式 %d：%+v %v", method, pkgs, err)
		}
		p := pkgs[0]
		if len(p.Archives) != 1 || p.Archives[0] != "6909957 芳華_material.zip" || p.Entry != "芳華 material.unitypackage" {
			t.Fatalf("名称不对：%+v", p)
		}
		rc, _, err := openNestedDesktopPackage(ctx, archive, dir, p.Archives, p.Entry)
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(rc)
		rc.Close()
		if err != nil || string(data) != "material" {
			t.Fatalf("无法按显示路径取得包：%q %v", data, err)
		}
	}
}
