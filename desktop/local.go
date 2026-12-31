package main

// 本地素材库：桌面程序在后台启动同目录下的 vrc-library-server.exe（就是 NAS 版素材库的 Windows 版，build-desktop.ps1 一起编译），
// 窗口始终使用回环地址；管理员可在「外网访问」另开局域网或隧道使用的 HTTP 端口。
// 素材文件留在用户选的文件夹里；索引、设置、账号存在数据目录的 local\ 下。退出桌面程序时一起关掉。
// 桌面程序意外退出时，Windows 的作业对象（Job Object）也会把它结束，不会留下没人管的后台进程。

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/wailsapp/wails/v2/pkg/runtime"
	"golang.org/x/sys/windows"
)

const (
	serverExe     = "vrc-library-server.exe"
	preferredPort = 18893 // 固定端口：页面地址不变，浏览器里按地址存的偏好（localStorage）才留得住
)

type localServer struct {
	mu        sync.Mutex
	cmd       *exec.Cmd
	root      string
	pickerKey string
	recovery  *localRecoveryClient
	port      int
	exited    chan struct{}
	logFile   *os.File
	job       windows.Handle
}

// localDataDir：本地素材库的应用数据（索引、设置、账号）。
func (a *desktopApp) localDataDir() string { return filepath.Join(a.dataDir, "local") }

// localCreated：本地素材库已经建过管理员账号了吗（没有时，建库要填用户名和密码）。
func (a *desktopApp) localCreated() bool {
	_, err := os.Stat(filepath.Join(a.localDataDir(), "accounts.json"))
	return err == nil
}

// startLocal：按 root 启动（已经在跑同一个文件夹就直接用），返回页面地址。
// admin / password 非空时（第一次建库）写一次性交接文件，素材库启动时读完就删（和飞牛安装向导同一个机制，密码不进命令行）。
func (a *desktopApp) startLocal(root, admin, password string) (string, error) {
	s := &a.local
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cmd != nil {
		select {
		case <-s.exited:
			s.cmd = nil
		default:
			if s.root == root {
				return localURL(s.port), nil
			}
			s.stopLocked()
		}
	}
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	bin := filepath.Join(filepath.Dir(exe), serverExe)
	if _, err := os.Stat(bin); err != nil {
		return "", fmt.Errorf("找不到 %s，请把它和桌面程序放在同一个文件夹", serverExe)
	}
	dataDir := a.localDataDir()
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return "", err
	}
	if admin != "" && password != "" {
		if err := os.WriteFile(filepath.Join(dataDir, "admin-handoff"), []byte(admin+"\n"+password+"\n"), 0o600); err != nil {
			return "", err
		}
	}
	port := freePort(preferredPort)
	logFile, _ := os.OpenFile(filepath.Join(a.dataDir, "local-server.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	cmd := exec.Command(bin, "-desktop-local", "-desktop-recovery-stdio", "-listen", "127.0.0.1:"+strconv.Itoa(port), "-data", dataDir, "-roots", root)
	pickerKey := rand.Text()
	cmd.Env = append(os.Environ(), "VRC_DESKTOP_PICKER_KEY="+pickerKey)
	cmd.Dir = dataDir
	cmd.Stderr = logFile
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	input, err := cmd.StdinPipe()
	if err != nil {
		if logFile != nil {
			logFile.Close()
		}
		return "", err
	}
	output, err := cmd.StdoutPipe()
	if err != nil {
		input.Close()
		if logFile != nil {
			logFile.Close()
		}
		return "", err
	}
	if err := cmd.Start(); err != nil {
		if logFile != nil {
			logFile.Close()
		}
		return "", fmt.Errorf("启动本地素材库失败：%v", err)
	}
	s.job = killWithParent(s.job, cmd.Process.Pid)
	s.cmd, s.root, s.port, s.logFile = cmd, root, port, logFile
	s.pickerKey = pickerKey
	s.recovery = &localRecoveryClient{send: json.NewEncoder(input), receive: json.NewDecoder(output)}
	s.exited = make(chan struct{})
	go func(done chan struct{}) { _ = cmd.Wait(); close(done) }(s.exited)

	// 等它准备好（读索引可能要几秒）
	deadline := time.Now().Add(30 * time.Second)
	client := http.Client{Timeout: time.Second}
	for time.Now().Before(deadline) {
		select {
		case <-s.exited:
			s.cmd = nil
			return "", errors.New("本地素材库启动后马上退出了，详情见数据目录里的 local-server.log")
		default:
		}
		if resp, err := client.Get(localURL(port) + "healthz"); err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return localURL(port), nil
			}
		}
		time.Sleep(200 * time.Millisecond)
	}
	s.stopLocked()
	return "", errors.New("本地素材库 30 秒还没准备好，详情见数据目录里的 local-server.log")
}

// Only attest paths chosen by the user in the running local library's own window.
func (a *desktopApp) pickAdditionalRoot(w http.ResponseWriter, r *http.Request) {
	s := &a.local
	s.mu.Lock()
	allowed := s.cmd != nil && r.Header.Get("Origin") == strings.TrimSuffix(localURL(s.port), "/")
	key := s.pickerKey
	s.mu.Unlock()
	if !allowed || key == "" {
		writeJSON(w, 403, map[string]string{"error": "请在桌面本地库中选择文件夹"})
		return
	}
	dir, err := runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{Title: a.text("添加素材文件夹")})
	if err != nil {
		writeJSON(w, 500, map[string]string{"error": err.Error()})
		return
	}
	if dir == "" {
		writeJSON(w, 200, map[string]string{"path": ""})
		return
	}
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte(dir))
	writeJSON(w, 200, map[string]string{"path": dir, "proof": hex.EncodeToString(mac.Sum(nil))})
}

func (a *desktopApp) stopLocal() {
	a.local.mu.Lock()
	defer a.local.mu.Unlock()
	a.local.stopLocked()
}

func (s *localServer) stopLocked() {
	if s.cmd == nil {
		return
	}
	_ = s.cmd.Process.Kill()
	select {
	case <-s.exited:
	case <-time.After(5 * time.Second):
	}
	if s.logFile != nil {
		s.logFile.Close()
	}
	s.cmd, s.logFile = nil, nil
}

func localURL(port int) string { return "http://127.0.0.1:" + strconv.Itoa(port) + "/" }

// freePort：优先用固定端口，被占了再随便找一个空的。
func freePort(preferred int) int {
	if l, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(preferred)); err == nil {
		l.Close()
		return preferred
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return preferred
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

// killWithParent：把子进程放进一个「关掉句柄就结束里面所有进程」的作业对象。句柄由桌面程序拿着，
// 桌面程序不管怎么退出（包括被任务管理器结束），Windows 都会关掉句柄、顺带结束素材库进程。
func killWithParent(job windows.Handle, pid int) windows.Handle {
	if job == 0 {
		h, err := windows.CreateJobObject(nil, nil)
		if err != nil {
			return 0
		}
		info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
		info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
		if _, err := windows.SetInformationJobObject(h, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
			windows.CloseHandle(h)
			return 0
		}
		job = h
	}
	p, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(pid))
	if err != nil {
		return job
	}
	defer windows.CloseHandle(p)
	_ = windows.AssignProcessToJobObject(job, p)
	return job
}

// validRoot：本地素材库的文件夹要存在，而且是文件夹。
func validRoot(root string) (string, error) {
	root = strings.TrimSpace(root)
	if root == "" {
		return "", errors.New("请先选择素材所在的文件夹")
	}
	root = filepath.Clean(root)
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		return "", errors.New("这个文件夹不存在：" + root)
	}
	return root, nil
}
