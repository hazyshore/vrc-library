package main

// AI 改动的落盘：一次只改一处，改之前备份，恢复时核对文件没被再改过。
// 文件范围卡得很紧：AI 的返回是不可信数据，只能改工程里 Assets、嵌入式 Packages 下的文本脚本。

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

type aiEdit struct {
	File    string `json:"file"`
	Find    string `json:"find"`
	Replace string `json:"replace"`
	Why     string `json:"why"`
}

type aiBackup struct {
	ID     string `json:"id"`
	Time   int64  `json:"time"`
	File   string `json:"file"`
	Why    string `json:"why"`
	Before string `json:"before"` // 改之前的内容哈希
	After  string `json:"after"`  // 改之后的内容哈希：恢复时对上才写回去，别盖掉后来的改动
}

var aiEditableExts = map[string]bool{".cs": true, ".shader": true, ".cginc": true, ".hlsl": true, ".compute": true, ".asmdef": true}

// editableFile：file 是工程相对路径（正斜杠）。
func editableFile(project, file string) error {
	clean := path.Clean(file)
	if clean != file || path.IsAbs(file) || strings.Contains(file, `\`) || strings.Contains(file, "..") {
		return errors.New("文件路径不对：" + file)
	}
	if !strings.HasPrefix(file, "Assets/") && !strings.HasPrefix(file, "Packages/") {
		return errors.New("只能改 Assets 和 Packages 里的文件：" + file)
	}
	if strings.HasPrefix(strings.ToLower(file), "packages/"+strings.ToLower(pluginName)+"/") {
		return errors.New("不能改素材库自己的插件")
	}
	if !aiEditableExts[strings.ToLower(path.Ext(file))] {
		return errors.New("只能改脚本和着色器：" + file)
	}
	root, err := filepath.EvalSymlinks(project)
	if err != nil {
		return err
	}
	real, err := filepath.EvalSymlinks(filepath.Join(project, filepath.FromSlash(file)))
	if err != nil {
		return errors.New("找不到文件：" + file)
	}
	// 软链接指到工程外（比如 VCC 链接的包）不改
	if !strings.HasPrefix(strings.ToLower(real), strings.ToLower(root)+string(filepath.Separator)) {
		return errors.New("文件在工程外面：" + file)
	}
	return nil
}

func contentHash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// locateEdit：find 必须在文件里出现且只出现一次。AI 看到的是 LF，文件可能是 CRLF，这时按文件的换行符匹配和写入。
func locateEdit(text, find, replace string) (string, error) {
	if find == "" {
		return "", errors.New("AI 没给出要替换的原文")
	}
	if strings.Contains(text, "\r\n") {
		find = strings.ReplaceAll(strings.ReplaceAll(find, "\r\n", "\n"), "\n", "\r\n")
		replace = strings.ReplaceAll(strings.ReplaceAll(replace, "\r\n", "\n"), "\n", "\r\n")
	}
	switch strings.Count(text, find) {
	case 0:
		return "", errors.New("文件里找不到这段原文，可能已经改过了")
	case 1:
		return strings.Replace(text, find, replace, 1), nil
	}
	return "", errors.New("这段原文在文件里出现了多次，不知道该改哪一处")
}

func writeFileAtomic(file string, data []byte) error {
	mode := os.FileMode(0o644)
	if info, err := os.Stat(file); err == nil {
		mode = info.Mode().Perm()
	}
	tmp := file + ".vrclib-tmp"
	if err := os.WriteFile(tmp, data, mode); err != nil {
		return err
	}
	if err := os.Rename(tmp, file); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// applyEdit：先把备份写好再动工程文件，返回备份编号。
func applyEdit(backups, project string, edit aiEdit) (string, error) {
	if err := editableFile(project, edit.File); err != nil {
		return "", err
	}
	file := filepath.Join(project, filepath.FromSlash(edit.File))
	before, err := os.ReadFile(file)
	if err != nil {
		return "", errors.New("读不了文件：" + err.Error())
	}
	text, err := locateEdit(string(before), edit.Find, edit.Replace)
	if err != nil {
		return "", err
	}
	after := []byte(text)
	id := fmt.Sprintf("%d", time.Now().UnixNano())
	dir := filepath.Join(backups, id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", errors.New("备份失败：" + err.Error())
	}
	manifest, _ := json.MarshalIndent(aiBackup{ID: id, Time: time.Now().Unix(), File: edit.File, Why: edit.Why, Before: contentHash(before), After: contentHash(after)}, "", "  ")
	if err := os.WriteFile(filepath.Join(dir, "before.bin"), before, 0o644); err != nil {
		return "", errors.New("备份失败：" + err.Error())
	}
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), manifest, 0o644); err != nil {
		return "", errors.New("备份失败：" + err.Error())
	}
	if err := writeFileAtomic(file, after); err != nil {
		_ = os.RemoveAll(dir)
		return "", errors.New("写入失败：" + err.Error())
	}
	return id, nil
}

func restoreEdit(backups, project, id string) error {
	if id == "" || strings.ContainsAny(id, `/\.`) {
		return errors.New("备份编号不对")
	}
	dir := filepath.Join(backups, id)
	var b aiBackup
	data, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil || json.Unmarshal(data, &b) != nil {
		return errors.New("找不到这条记录")
	}
	if err := editableFile(project, b.File); err != nil {
		return err
	}
	before, err := os.ReadFile(filepath.Join(dir, "before.bin"))
	if err != nil || contentHash(before) != b.Before {
		return errors.New("备份文件损坏了")
	}
	file := filepath.Join(project, filepath.FromSlash(b.File))
	current, err := os.ReadFile(file)
	if err != nil {
		return errors.New("读不了文件：" + err.Error())
	}
	if contentHash(current) != b.After {
		return errors.New("这个文件后来又改过，恢复会覆盖那些改动。请先恢复更晚的改动，或手动处理")
	}
	if err := writeFileAtomic(file, before); err != nil {
		return errors.New("写入失败：" + err.Error())
	}
	return os.RemoveAll(dir)
}
