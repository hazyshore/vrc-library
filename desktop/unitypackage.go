package main

// 读 unitypackage（不解到工程里，只看里面有什么），给「导入到工程」检查依赖用：
//   unitypackage 是 tar.gz，每个资源一个以 GUID 命名的文件夹：asset（内容）、asset.meta、pathname（导入后在工程里的路径）。
//   收集每个资源的 GUID 和路径，以及文本格式的资源（材质、预制体、动画控制器……%YAML 开头）和 .meta 里引用的别的 GUID
//   （材质的 m_Shader、预制体的 m_Script 等）。引用了、包里却没有的 GUID，就要在工程里有：着色器、插件脚本、素体本身的资源。
// 只检查要导入的这一个包；不把整个素材库扫一遍（几千个包、几 TB，不现实）。

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

type packageScan struct {
	Assets map[string]string   // GUID → 导入后的路径（Assets/…）
	Refs   map[string][]string // 包外的 GUID → 引用它的资源路径（最多记 3 个）
}

var (
	guidRef  = regexp.MustCompile(`guid: ([0-9a-f]{32})`)
	guidName = regexp.MustCompile(`^[0-9a-f]{32}$`)
)

const maxYAMLAsset = 32 << 20 // 再大的文本资源（大场景）不读引用

// builtinGUID：Unity 内置资源（默认材质、内置着色器……）的 GUID 前面都是 0，不算缺。
func builtinGUID(g string) bool { return strings.HasPrefix(g, "0000000000000000") }

type countingReader struct {
	r    io.Reader
	n    int64
	tick func(int64)
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	if c.tick != nil {
		c.tick(c.n)
	}
	return n, err
}

// scanUnityPackage：读一遍 file。progress 收到的是已读的（压缩后的）字节数。
func scanUnityPackage(file string, progress func(int64)) (*packageScan, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	gz, err := gzip.NewReader(bufio.NewReaderSize(&countingReader{r: f, tick: progress}, 1<<20))
	if err != nil {
		return nil, errors.New("不是有效的 unitypackage（不是 gzip 压缩）")
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	assets := map[string]string{}
	refsBy := map[string]map[string]bool{} // 资源 GUID → 它引用的 GUID
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, errors.New("unitypackage 读到一半出错（文件可能没下载完整）：" + err.Error())
		}
		if h.Typeflag != tar.TypeReg && h.Typeflag != tar.TypeRegA {
			continue
		}
		name := strings.TrimPrefix(filepath.ToSlash(h.Name), "./")
		dir, leaf, ok := strings.Cut(name, "/")
		if !ok || !guidName.MatchString(dir) {
			continue
		}
		switch leaf {
		case "pathname":
			data, _ := io.ReadAll(io.LimitReader(tr, 4<<10))
			// 第一行是路径；旧版 Unity 打的包后面还可能有一行别的
			p, _, _ := strings.Cut(strings.TrimRight(string(data), "\x00"), "\n")
			assets[dir] = strings.TrimSpace(p)
		case "asset", "asset.meta":
			if h.Size > maxYAMLAsset {
				continue
			}
			head := make([]byte, 5)
			n, _ := io.ReadFull(tr, head)
			if leaf == "asset" && !bytes.Equal(head[:n], []byte("%YAML")) {
				continue // 二进制资源（贴图、模型本身）不看
			}
			rest, _ := io.ReadAll(tr)
			for _, m := range guidRef.FindAllSubmatch(append(head[:n], rest...), -1) {
				g := string(m[1])
				if g == dir || builtinGUID(g) {
					continue
				}
				if refsBy[dir] == nil {
					refsBy[dir] = map[string]bool{}
				}
				refsBy[dir][g] = true
			}
		}
	}
	if len(assets) == 0 {
		return nil, errors.New("这个 unitypackage 里没有资源")
	}
	scan := &packageScan{Assets: assets, Refs: map[string][]string{}}
	for src, refs := range refsBy {
		for g := range refs {
			if _, inside := assets[g]; inside {
				continue
			}
			if len(scan.Refs[g]) < 3 {
				scan.Refs[g] = append(scan.Refs[g], assets[src])
			}
		}
	}
	return scan, nil
}

// projectGUIDs：工程里已有的资源 GUID（Assets、Packages、Library/PackageCache 下所有 .meta 的第二行左右）。
func projectGUIDs(project string) map[string]bool {
	out := map[string]bool{}
	for _, sub := range []string{"Assets", "Packages", filepath.Join("Library", "PackageCache")} {
		_ = filepath.WalkDir(filepath.Join(project, sub), func(p string, d os.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() {
				if strings.HasPrefix(d.Name(), ".") {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(d.Name(), ".meta") {
				return nil
			}
			if g := metaGUID(p); g != "" {
				out[g] = true
			}
			return nil
		})
	}
	return out
}

func metaGUID(file string) string {
	f, err := os.Open(file)
	if err != nil {
		return ""
	}
	defer f.Close()
	buf := make([]byte, 256)
	n, _ := io.ReadFull(f, buf)
	if m := guidRef.FindSubmatch(buf[:n]); m != nil {
		return string(m[1])
	}
	return ""
}

// existingPaths：包里的资源有几个在工程里已经有同路径的文件（导入时会覆盖或合并）。
func existingPaths(project string, scan *packageScan) int {
	n := 0
	for _, p := range scan.Assets {
		if p == "" || strings.Contains(p, "..") {
			continue
		}
		if info, err := os.Stat(filepath.Join(project, filepath.FromSlash(p))); err == nil && !info.IsDir() {
			n++
		}
	}
	return n
}
