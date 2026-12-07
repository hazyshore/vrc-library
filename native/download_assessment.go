package main

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

type downloadAssessment struct {
	Likely bool
	Reason string
}

var downloadVRCMarker = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(vrchat|vrcsdk(?:2|3)?|(?:vrc)?physbones?|com\.vrchat\.(?:avatars|worlds|base)|modular[ _-]?avatar|vrcfury)(?:$|[^a-z0-9])`)

func classifyDownload(file string) downloadAssessment {
	var paths []string
	var err error
	var project string
	unity := strings.EqualFold(filepath.Ext(file), ".unitypackage")
	if unity {
		paths, err = downloadUnityPaths(file)
		project = downloadProject(paths, true)
	} else {
		paths, _, err = inspectArchive(file, false, func(names []string) { project = downloadProject(names, false) })
	}
	if err != nil {
		return downloadAssessment{Reason: "无法读取资源清单，需手动确认"}
	}
	if project != "" {
		return downloadAssessment{!strings.Contains(project, "待确认"), project}
	}

	format := ""
	if unity {
		format = "Unity 资源包"
	}
	for _, name := range paths {
		if strings.HasSuffix(name, "/") {
			continue
		}
		ext := strings.ToLower(path.Ext(name))
		switch ext {
		case ".vrca", ".vrcw":
			return downloadAssessment{true, "包含 VRChat 资源文件 " + ext}
		case ".unitypackage":
			format = "Unity 资源包"
		case ".fbx", ".prefab", ".unity", ".blend":
			if format == "" {
				format = ext + " 资源"
			}
		}
	}
	names := append(paths, filepath.Base(file))
	for _, name := range names {
		if hit := downloadVRCMarker.FindStringSubmatch(name); hit != nil {
			if strings.HasPrefix(strings.ToLower(hit[1]), "com.vrchat.") && name != filepath.Base(file) && strings.Contains(strings.ToLower(name), "packages/com.vrchat.") {
				return downloadAssessment{true, "包含 VRChat SDK 包目录 " + hit[1]}
			}
			if format != "" {
				return downloadAssessment{true, "识别到" + format + "和 " + hit[1] + " 标记"}
			}
		}
	}
	if format != "" {
		avatars := newMatcher(nil, defaultAliases).findAll(names)
		if len(avatars) > 0 {
			return downloadAssessment{true, "识别到" + format + "和适配模型名 " + avatars[0]}
		}
		return downloadAssessment{Reason: "发现" + format + "，用途需确认"}
	}
	return downloadAssessment{Reason: "文件清单中缺少明确的 VRChat 素材线索"}
}

// Unity 包把资源名存为 GUID/pathname。限制解码量，避免为分类遍历整个大型包。
func downloadUnityPaths(file string) ([]string, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return nil, err
	}
	defer gz.Close()
	budget := &io.LimitedReader{R: gz, N: 16 << 20}
	reader := tar.NewReader(budget)
	var names []string
	validEntry := false
	for i := 0; i < 4096; i++ {
		h, err := reader.Next()
		if err != nil {
			if errors.Is(err, io.EOF) || budget.N == 0 {
				break
			}
			return nil, err
		}
		group, leaf, ok := strings.Cut(strings.TrimPrefix(h.Name, "./"), "/")
		if !ok || len(group) != 32 || h.Typeflag != tar.TypeReg {
			continue
		}
		if leaf == "asset" || leaf == "asset.meta" || leaf == "pathname" {
			validEntry = true
		}
		if leaf != "pathname" || h.Size <= 0 || h.Size > 4096 {
			continue
		}
		raw, err := io.ReadAll(reader)
		if err != nil {
			return nil, err
		}
		names = append(names, strings.TrimSpace(string(raw)))
	}
	if !validEntry {
		return nil, errors.New("未读取到 Unity 资源条目")
	}
	return names, nil
}
