package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const bdpanRoot = "/apps/bdpan"

type bdpanDriver struct {
	bin, configDir string
	managed        bool
}

type netdiskPending struct {
	task json.RawMessage
}

func (*netdiskPending) Error() string {
	return "百度网盘已收到转存请求，完成状态待核对，请在网盘中查看"
}

// CLI 的输出可能带登录凭证、提取码和带签名的链接，仅在内存中解析。
type netdiskCLIOutput struct{ buf bytes.Buffer }

func (b *netdiskCLIOutput) Write(p []byte) (int, error) {
	const limit = 2 << 20
	if b.buf.Len() < limit {
		_, _ = b.buf.Write(p[:min(len(p), limit-b.buf.Len())])
	}
	return len(p), nil
}

func (d bdpanDriver) command(ctx context.Context, args ...string) ([]byte, error) {
	return d.commandWithInput(ctx, "", args...)
}

func (d bdpanDriver) commandWithInput(ctx context.Context, input string, args ...string) ([]byte, error) {
	if err := os.MkdirAll(d.configDir, 0o700); err != nil {
		return nil, errors.New("无法打开百度网盘授权目录")
	}
	args = append(args, "--json", "--no-check-update", "--config-path", filepath.Join(d.configDir, "config.json"))
	cmd := exec.CommandContext(ctx, d.bin, args...)
	cmd.Dir = d.configDir
	if d.managed {
		// bdpan also keeps consent state under its home directory, outside --config-path.
		cmd.Env = append(cmd.Environ(), "HOME="+d.configDir, "XDG_CONFIG_HOME="+filepath.Join(d.configDir, ".config"))
		if runtime.GOOS == "windows" {
			cmd.Env = append(cmd.Env, "USERPROFILE="+d.configDir)
		}
	}
	if input != "" {
		cmd.Stdin = strings.NewReader(input + "\n")
	}
	cmd.Stderr = io.Discard
	cmd.WaitDelay = 5 * time.Second
	var output netdiskCLIOutput
	cmd.Stdout = &output
	err := cmd.Run()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if !strings.HasPrefix(strings.TrimSpace(output.buf.String()), "{") {
		return nil, errors.New("百度网盘工具没有返回可识别的结果，请检查安装与版本")
	}
	return output.buf.Bytes(), err
}

func (d bdpanDriver) authorizationURL(ctx context.Context) (string, error) {
	body, err := d.command(ctx, "login", "--get-auth-url", "--accept-disclaimer")
	var r struct {
		Code *int `json:"code"`
		Data struct {
			URL string `json:"auth_url"`
		} `json:"data"`
	}
	if err != nil || json.Unmarshal(body, &r) != nil || r.Code == nil || *r.Code != 0 {
		return "", errors.New("无法取得百度官方授权链接，请检查下载工具")
	}
	u, err := url.Parse(r.Data.URL)
	if err != nil || u.Scheme != "https" || u.Host != "openapi.baidu.com" || u.User != nil || u.Path != "/oauth/2.0/authorize" {
		return "", errors.New("百度网盘工具返回的授权链接不可用")
	}
	return u.String(), nil
}

func (d bdpanDriver) authorize(ctx context.Context, code string) error {
	body, err := d.commandWithInput(ctx, code, "login", "--set-code-stdin", "--accept-disclaimer")
	var r struct{ Code *int }
	if err != nil || json.Unmarshal(body, &r) != nil || r.Code == nil || *r.Code != 0 {
		return errors.New("百度网盘授权未成功，请检查授权码或重新打开授权页面")
	}
	return d.authorized(ctx)
}

func (d bdpanDriver) authorized(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	body, err := d.command(ctx, "whoami")
	var state struct {
		Authenticated bool `json:"authenticated"`
		Valid         bool `json:"has_valid_token"`
	}
	if len(body) == 0 && err != nil {
		return err
	}
	if json.Unmarshal(body, &state) != nil || !state.Authenticated || !state.Valid || err != nil {
		return errors.New("百度网盘还未授权或授权已失效，请在此窗口完成百度授权")
	}
	return nil
}

type bdpanReply struct {
	Code   *int            `json:"code"`
	Status string          `json:"status"`
	Task   json.RawMessage `json:"task_id"`
	Data   json.RawMessage `json:"data"`
	Files  []bdpanFile     `json:"files"`
	Count  int             `json:"count"`
	Local  string          `json:"local"`
}

type bdpanFile struct {
	Path       string `json:"path"`
	RemotePath string `json:"remote_path"`
	SavedPath  string `json:"saved_path"`
}

func parseBdpanReply(body []byte) (bdpanReply, error) {
	var r bdpanReply
	if json.Unmarshal(body, &r) != nil {
		return r, errors.New("百度网盘工具返回了无法读取的结果，请核对任务状态")
	}
	if r.Code != nil && *r.Code == 0 && len(r.Data) > 0 && !bytes.Equal(r.Data, []byte("null")) {
		var nested bdpanReply
		if json.Unmarshal(r.Data, &nested) == nil {
			nested.Code = r.Code
			if nested.Status == "" {
				nested.Status = r.Status
			}
			if len(nested.Task) == 0 {
				nested.Task = r.Task
			}
			r = nested
		}
	}
	return r, nil
}

func (d bdpanDriver) transfer(ctx context.Context, job netdiskJob) (string, error) {
	if err := d.authorized(ctx); err != nil {
		return "", err
	}
	remote := path.Join(bdpanRoot, "vrc-library", job.ID)
	args := []string{"transfer", job.Link, "--dir", remote}
	if job.Code != "" {
		args = append(args, "--pwd", job.Code)
	}
	ctx, cancel := context.WithTimeout(ctx, 35*time.Minute)
	defer cancel()
	body, cmdErr := d.command(ctx, args...)
	if len(body) == 0 && cmdErr != nil {
		return "", errors.New("转存结果未确认，请到百度网盘核对「我的应用数据 / bdpan / vrc-library」")
	}
	reply, err := parseBdpanReply(body)
	if err != nil {
		return "", err
	}
	if reply.Status == "submitted" || reply.Status == "running" || reply.Status == "pending" {
		return "", &netdiskPending{task: reply.Task}
	}
	if cmdErr != nil || reply.Code != nil && *reply.Code != 0 || len(reply.Files) == 0 || reply.Count != 0 && reply.Count != len(reply.Files) {
		return "", errors.New("百度网盘未确认转存完成，请检查分享状态、提取码和网盘空间")
	}
	for _, file := range reply.Files {
		actual := file.Path
		if actual == "" {
			actual = file.RemotePath
		}
		if actual == "" && strings.HasPrefix(file.SavedPath, "我的应用数据/bdpan/") {
			actual = bdpanRoot + "/" + strings.TrimPrefix(file.SavedPath, "我的应用数据/bdpan/")
		}
		if !strings.HasPrefix(path.Clean(actual), remote+"/") {
			return "", errors.New("百度网盘返回的转存位置与任务目录不符，请在网盘中核对")
		}
	}
	return remote, nil
}

func (d bdpanDriver) download(ctx context.Context, job netdiskJob, stage string) error {
	if job.Remote != path.Join(bdpanRoot, "vrc-library", job.ID) {
		return errors.New("缺少可确认的转存目录")
	}
	if err := d.authorized(ctx); err != nil {
		return err
	}
	// 每次尝试都有独立目录，失败的半成品不会被下一次成功结果一起入库。
	tryDir, err := os.MkdirTemp(stage, ".download-")
	if err != nil {
		return errors.New("无法创建下载暂存目录，请检查磁盘空间")
	}
	defer os.RemoveAll(tryDir)
	body, cmdErr := d.command(ctx, "download", job.Remote, tryDir)
	reply, err := parseBdpanReply(body)
	if cmdErr != nil || err != nil || reply.Code == nil || *reply.Code != 0 || reply.Local == "" ||
		reply.Status == "submitted" || reply.Status == "running" || reply.Status == "pending" {
		return errors.New("下载未完成，可以从已转存的网盘目录重试")
	}
	payload := filepath.Join(stage, "payload")
	if _, err := netdiskPayload(tryDir); err != nil {
		return err
	}
	if exists(payload) {
		return errors.New("下载暂存目录已有结果，请核对任务")
	}
	if err := os.Rename(tryDir, payload); err != nil {
		return errors.New("无法保存下载结果，请检查磁盘写入权限")
	}
	return nil
}
