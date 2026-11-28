package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type fnosNetdiskDriver struct {
	bin, configDir, profile string
}

var fnosVolumePath = regexp.MustCompile(`^/vol[0-9]+/`)

func (d fnosNetdiskDriver) command(ctx context.Context, args ...string) ([]byte, error) {
	args = append([]string{"--profile", d.profile, "baidu-netdisk"}, args...)
	cmd := exec.CommandContext(ctx, d.bin, args...)
	cmd.Dir = d.configDir
	cmd.Env = append(os.Environ(), "FNOS_CLI_CONFIG_DIR="+d.configDir)
	cmd.Stderr = io.Discard
	cmd.WaitDelay = 5 * time.Second
	var output netdiskCLIOutput
	cmd.Stdout = &output
	if err := cmd.Run(); err != nil {
		return nil, errors.New("飞牛百度网盘请求失败，请检查授权和应用状态")
	}
	if !json.Valid(output.buf.Bytes()) {
		return nil, errors.New("飞牛 CLI 未返回可读取的任务状态")
	}
	return output.buf.Bytes(), nil
}

func (d fnosNetdiskDriver) authorized(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	body, err := d.command(ctx, "status")
	if err != nil {
		return err
	}
	var state struct {
		Authorized bool
		Data       struct{ Authorized bool }
	}
	if json.Unmarshal(body, &state) != nil || (!state.Authorized && !state.Data.Authorized) {
		return errors.New("请先在飞牛百度网盘应用中登录，并给指定 CLI profile 开通百度网盘权限")
	}
	return nil
}

func fnosNetdiskStaging(job netdiskJob) string {
	return filepath.Join(job.Base, ".vrc-netdisk-"+job.ID, ".fnos-download")
}

func (d fnosNetdiskDriver) transfer(ctx context.Context, job netdiskJob) (string, error) {
	if err := d.authorized(ctx); err != nil {
		return "", err
	}
	staging := fnosNetdiskStaging(job)
	if !fnosVolumePath.MatchString(filepath.ToSlash(staging)) {
		return "", errors.New("飞牛下载需要选择此 NAS 的 /vol… 授权目录")
	}
	if err := os.Mkdir(staging, 0o770); err != nil {
		return "", errors.New("无法准备飞牛下载目录，请检查 NAS 权限")
	}
	args := []string{"share-save", job.Link, staging, "--all", "--yes"}
	if job.Code != "" {
		args = append(args, "--password", job.Code)
	}
	ctx, cancel := context.WithTimeout(ctx, 35*time.Minute)
	defer cancel()
	body, err := d.command(ctx, args...)
	var result struct {
		Code   *int
		Errno  int
		OK     *bool
		Status string
	}
	if err != nil || json.Unmarshal(body, &result) != nil || result.Code != nil && *result.Code != 0 ||
		result.OK != nil && !*result.OK || result.Errno != 0 || result.Status == "failed" {
		return "", errors.New("飞牛尚未确认保存分享，请在飞牛百度网盘中核对下载任务")
	}
	return staging, nil
}

type fnosDownloadTask struct {
	TargetPath string `json:"targetPath"`
	SavePath   string `json:"savePath"`
	Status     int    `json:"status"`
	FailCode   int    `json:"failCode"`
}

func decodeFnosDownloadTasks(body json.RawMessage) ([]fnosDownloadTask, error) {
	var tasks []fnosDownloadTask
	if json.Unmarshal(body, &tasks) == nil && tasks != nil {
		return tasks, nil
	}
	var result struct {
		Code  int
		Items []fnosDownloadTask
		List  []fnosDownloadTask
		Tasks []fnosDownloadTask
		Data  json.RawMessage
	}
	if json.Unmarshal(body, &result) == nil && result.Code == 0 {
		for _, list := range [][]fnosDownloadTask{result.Items, result.List, result.Tasks} {
			if list != nil {
				return list, nil
			}
		}
		if len(result.Data) > 0 {
			return decodeFnosDownloadTasks(result.Data)
		}
	}
	return nil, errors.New("无法核对飞牛下载清单，请检查 CLI 版本")
}

func (task fnosDownloadTask) in(dir string) bool {
	contains := func(p string) bool {
		return strings.HasPrefix(p, "/") && underPath(path.Clean(p), dir)
	}
	return contains(task.TargetPath) || contains(task.SavePath)
}

func (d fnosNetdiskDriver) tasks(ctx context.Context, dir, state string) ([]fnosDownloadTask, error) {
	const pageSize = 200
	var matched []fnosDownloadTask
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	for page := 1; ; page++ {
		body, err := d.command(ctx, "task", "list", "--transfer", "download", "--state", state,
			"--page", strconv.Itoa(page), "--page-size", strconv.Itoa(pageSize))
		if err != nil {
			return nil, err
		}
		tasks, err := decodeFnosDownloadTasks(body)
		if err != nil {
			return nil, err
		}
		for _, task := range tasks {
			if task.in(dir) {
				matched = append(matched, task)
			}
		}
		if len(tasks) < pageSize {
			return matched, nil
		}
	}
}

func (d fnosNetdiskDriver) download(ctx context.Context, job netdiskJob, stage string) error {
	dir := fnosNetdiskStaging(job)
	if job.Remote != dir {
		return errors.New("缺少可核对的飞牛下载目录")
	}
	stable := 0
	missed := 0
	for {
		running, err := d.tasks(ctx, dir, "running")
		if err != nil {
			return err
		}
		for _, task := range running {
			if task.Status == 6 || task.Status == 4 {
				if task.FailCode == 42610 {
					return errors.New("百度网盘剩余空间不足，请处理飞牛下载任务后继续")
				}
				return errors.New("飞牛下载已暂停或失败，请在飞牛百度网盘应用中处理后继续")
			}
		}
		if len(running) > 0 {
			stable, missed = 0, 0
		} else {
			completed, err := d.tasks(ctx, dir, "completed")
			if err != nil {
				return err
			}
			for _, task := range completed {
				if task.Status != 5 {
					return errors.New("飞牛尚未确认文件下载完成")
				}
			}
			if len(completed) == 0 {
				missed++
				if missed >= 20 {
					return errors.New("未找到这次飞牛下载的结果，请在飞牛应用中核对任务")
				}
			} else {
				stable++
				if stable >= 2 {
					if _, err := netdiskPayload(dir); err != nil {
						return err
					}
					if err := os.Rename(dir, filepath.Join(stage, "payload")); err != nil {
						return errors.New("无法保存飞牛下载结果，请检查 NAS 写入权限")
					}
					return nil
				}
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(3 * time.Second):
		}
	}
}
