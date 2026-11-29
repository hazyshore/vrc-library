package main

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"strings"
)

// 文件夹合并：把 src 的内容并入 dst。dst 不存在时整个改名；两边都有的同名子文件夹继续往里合并，
// 只有同名文件（或一边是文件一边是文件夹）才算冲突。只用 os.Rename，不复制、不删除。

type mergeOp struct {
	From, To string // 相对授权根目录
}

// planDirMerge 计算把 srcRel 并入 dstRel 需要的改名操作。
func planDirMerge(rootDir, srcRel, dstRel string) (ops []mergeOp, conflicts []string, err error) {
	info, err := os.Stat(displayPath(rootDir, dstRel))
	if errors.Is(err, fs.ErrNotExist) {
		return []mergeOp{{srcRel, dstRel}}, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	if !info.IsDir() {
		return nil, []string{srcRel}, nil
	}
	entries, err := os.ReadDir(displayPath(rootDir, srcRel))
	if err != nil {
		return nil, nil, err
	}
	for _, e := range entries {
		if skipName(e.Name()) {
			continue
		}
		s, d := path.Join(srcRel, e.Name()), path.Join(dstRel, e.Name())
		di, err := os.Stat(displayPath(rootDir, d))
		switch {
		case errors.Is(err, fs.ErrNotExist):
			ops = append(ops, mergeOp{s, d})
		case err != nil:
			return nil, nil, err
		case e.IsDir() && di.IsDir():
			sub, c, err := planDirMerge(rootDir, s, d)
			if err != nil {
				return nil, nil, err
			}
			ops, conflicts = append(ops, sub...), append(conflicts, c...)
		default:
			conflicts = append(conflicts, s)
		}
	}
	return ops, conflicts, nil
}

// retarget：dry-run 时目标还没改名过来，用 base 的位置代替 target 计算，再把结果换回 target 路径。
func retarget(ops []mergeOp, base, target string) []mergeOp {
	out := make([]mergeOp, len(ops))
	for i, op := range ops {
		to := op.To
		if to == base || strings.HasPrefix(to, base+"/") {
			to = target + strings.TrimPrefix(to, base)
		}
		out[i] = mergeOp{op.From, to}
	}
	return out
}

// execDirMerge 依次执行改名，返回已完成的（用于移动记录与撤销）。
func execDirMerge(rootDir string, ops []mergeOp) ([]moveEntry, error) {
	var done []moveEntry
	for _, op := range ops {
		if err := os.Rename(displayPath(rootDir, op.From), displayPath(rootDir, op.To)); err != nil {
			return done, err
		}
		done = append(done, moveEntry{From: op.From, To: op.To})
	}
	return done, nil
}
