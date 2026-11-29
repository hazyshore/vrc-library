package main

import (
	"archive/tar"
	"compress/gzip"
	"crypto/ed25519"
	"crypto/sha256"
	"debug/elf"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

type dockerUpdateArtifact struct {
	Arch      string `json:"arch"`
	URL       string `json:"url"`
	SHA256    string `json:"sha256"`
	Signature string `json:"signature"`
}

type dockerUpdateStatus struct {
	Current string `json:"current"`
	Version string `json:"version,omitempty"`
	Phase   string `json:"phase"`
	Message string `json:"message,omitempty"`
}

type dockerUpdateJob struct {
	mu     sync.Mutex
	status dockerUpdateStatus
}

const maxDockerUpdate = 160 << 20
const officialDockerUpdateKey = "031c073717b788cfcbca5f3347876d2a9648ddf92250bdcde1808c1b40f9c4c3"

var dockerUpdateStartedAt = time.Now()

func dockerUpdateKey(endpoint string) ed25519.PublicKey {
	if deployment != "docker" || runtime.GOOS != "linux" || os.Getenv("VRC_DOCKER_APP_UPDATES") != "1" {
		return nil
	}
	value := strings.TrimSpace(os.Getenv("VRC_DOCKER_UPDATE_PUBLIC_KEY"))
	if value == "" && endpoint == officialUpdateEndpoint {
		value = officialDockerUpdateKey
	}
	key, err := hex.DecodeString(value)
	if err != nil || len(key) != ed25519.PublicKeySize {
		return nil
	}
	return ed25519.PublicKey(key)
}

// GitHub's versioned release links redirect once to its asset service.
func dockerUpdateRedirect(req *http.Request, via []*http.Request) error {
	if len(via) != 1 || !appUpdateHTTPS(req.URL.String()) || req.URL.Port() != "" {
		return http.ErrUseLastResponse
	}
	from := via[0].URL
	if from.Scheme != "https" || from.Host != "github.com" || !strings.HasPrefix(from.Path, "/"+officialReleaseRepo+"/releases/download/") {
		return http.ErrUseLastResponse
	}
	switch req.URL.Hostname() {
	case "release-assets.githubusercontent.com", "objects.githubusercontent.com":
		req.Header.Del("Authorization")
		req.Header.Del("Referer")
		return nil
	default:
		return http.ErrUseLastResponse
	}
}

func verifyDockerUpdate(release *appRelease, publicKey ed25519.PublicKey, arch string) bool {
	if release == nil || release.Artifact == nil || len(publicKey) != ed25519.PublicKeySize || !appReleaseVersion.MatchString(release.Version) {
		return false
	}
	a := release.Artifact
	digest, hexErr := hex.DecodeString(a.SHA256)
	sig, sigErr := hex.DecodeString(a.Signature)
	if a.Arch != arch || arch != "amd64" && arch != "arm64" || !appUpdateHTTPS(a.URL) || hexErr != nil || len(digest) != sha256.Size || sigErr != nil || len(sig) != ed25519.SignatureSize {
		return false
	}
	message := fmt.Sprintf("vrc-library docker linux/%s\n%s\n%s\n%s\n", arch, release.Version, strings.ToLower(a.SHA256), a.URL)
	return ed25519.Verify(publicKey, []byte(message), sig)
}

func newerAppRelease(latest, current string) bool {
	if !appReleaseVersion.MatchString(latest) || !appReleaseVersion.MatchString(current) {
		return false
	}
	oldParts := strings.Split(current, ".")
	for index, part := range strings.Split(latest, ".") {
		newPart, _ := strconv.Atoi(part)
		oldPart, _ := strconv.Atoi(oldParts[index])
		if newPart != oldPart {
			return newPart > oldPart
		}
	}
	return false
}

func downloadDockerUpdate(client *http.Client, file *os.File, artifact *dockerUpdateArtifact, feedURL, token string) error {
	req, err := http.NewRequest(http.MethodGet, artifact.URL, nil)
	if err != nil {
		return errors.New("更新包地址无效")
	}
	feed, _ := url.Parse(feedURL)
	if token != "" && feed != nil && req.URL.Scheme == feed.Scheme && strings.EqualFold(req.URL.Host, feed.Host) {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := client.Do(req)
	if err != nil {
		return errors.New("无法下载更新包，请稍后重试")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK || res.ContentLength > maxDockerUpdate {
		return errors.New("更新包暂时不可用或超出大小限制")
	}
	hash := sha256.New()
	n, err := io.Copy(io.MultiWriter(file, hash), io.LimitReader(res.Body, maxDockerUpdate+1))
	if err != nil || n == 0 || n > maxDockerUpdate {
		return errors.New("下载更新包失败，请检查网络和磁盘空间")
	}
	if !strings.EqualFold(hex.EncodeToString(hash.Sum(nil)), artifact.SHA256) {
		return errors.New("更新包校验失败，请联系发布者")
	}
	_, err = file.Seek(0, io.SeekStart)
	return err
}

// Only extract the two regular files needed by the launcher. Feed paths never become disk paths.
func unpackDockerUpdate(source io.Reader, dir, arch string) error {
	gzipFile, err := gzip.NewReader(source)
	if err != nil {
		return errors.New("更新包格式无效")
	}
	defer gzipFile.Close()
	gzipFile.Multistream(false)
	reader := tar.NewReader(io.LimitReader(gzipFile, maxDockerUpdate+(4<<20)))
	limits := map[string]int64{"vrc-library": maxDockerUpdate, "CHANGELOG.md": 2 << 20}
	for {
		item, err := reader.Next()
		if err == io.EOF {
			break
		}
		limit := int64(0)
		if item != nil {
			limit = limits[item.Name]
		}
		if err != nil || limit == 0 || item.Typeflag != tar.TypeReg || item.Size <= 0 || item.Size > limit {
			return errors.New("更新包包含无效文件")
		}
		delete(limits, item.Name)
		mode := os.FileMode(0o600)
		if item.Name == "vrc-library" {
			mode = 0o700
		}
		file, err := os.OpenFile(filepath.Join(dir, item.Name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(file, reader)
		closeErr := file.Close()
		if err := errors.Join(copyErr, closeErr); err != nil {
			return err
		}
	}
	if len(limits) != 0 {
		return errors.New("更新包缺少程序或更新日志")
	}
	binary, err := elf.Open(filepath.Join(dir, "vrc-library"))
	if err != nil {
		return errors.New("更新包里的程序不是 Linux 可执行文件")
	}
	defer binary.Close()
	want := elf.EM_X86_64
	if arch == "arm64" {
		want = elf.EM_AARCH64
	}
	if binary.Machine != want || binary.Class != elf.ELFCLASS64 || (binary.Type != elf.ET_EXEC && binary.Type != elf.ET_DYN) {
		return errors.New("更新包与容器架构不匹配")
	}
	return nil
}

func stageDockerUpdate(client *http.Client, root, endpoint, token string, release *appRelease) error {
	releases := filepath.Join(root, "releases")
	if err := os.MkdirAll(releases, 0o700); err != nil {
		return err
	}
	archive, err := os.CreateTemp(root, ".app-package-*")
	if err != nil {
		return err
	}
	defer os.Remove(archive.Name())
	defer archive.Close()
	if err := downloadDockerUpdate(client, archive, release.Artifact, endpoint, token); err != nil {
		return err
	}
	dir, err := os.MkdirTemp(releases, release.Version+"-")
	if err != nil {
		return err
	}
	ready := false
	defer func() {
		if !ready {
			os.RemoveAll(dir)
		}
	}()
	if err := unpackDockerUpdate(archive, dir, release.Artifact.Arch); err != nil {
		return err
	}
	if err := writeBytesAtomic(filepath.Join(root, "pending"), []byte(filepath.Base(dir)+"\n")); err != nil {
		return err
	}
	ready = true
	return nil
}

func dockerUpdateMarker(root, name string) string {
	data, _ := os.ReadFile(filepath.Join(root, name))
	return strings.TrimSpace(string(data))
}

func getDockerUpdateStatus(root string, status dockerUpdateStatus) dockerUpdateStatus {
	status.Current = version
	if status.Phase != "" {
		return status
	}
	if pending := dockerUpdateMarker(root, "pending"); pending != "" {
		status.Version, _, _ = strings.Cut(pending, "-")
		status.Phase = "restarting"
	} else if rejected := dockerUpdateMarker(root, "failed"); rejected != "" {
		status.Version, _, _ = strings.Cut(rejected, "-")
		status.Phase, status.Message = "failed", "新版启动未通过检查，已切回上一版。"
	} else {
		status.Phase = "idle"
	}
	return status
}

func (lib *library) handleDockerUpdate(w http.ResponseWriter, r *http.Request) {
	endpoint := lib.appUpdateEndpoint()
	key := dockerUpdateKey(endpoint)
	if !isAdmin(r) || len(key) == 0 {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "Docker 在线更新未启用或当前账号无权限"})
		return
	}
	root := lib.dataPath(".app-update")
	job := &lib.dockerUpdate
	job.mu.Lock()
	defer job.mu.Unlock()
	status := getDockerUpdateStatus(root, job.status)
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, status)
	case http.MethodPost:
		var args struct{ Version string }
		err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&args)
		if err != nil || !newerAppRelease(args.Version, version) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请选择比当前版本新的 Docker 版本"})
			return
		}
		if status.Phase == "downloading" || status.Phase == "restarting" {
			writeJSON(w, http.StatusConflict, map[string]string{"error": "已有 Docker 更新正在运行"})
			return
		}
		job.status = dockerUpdateStatus{Current: version, Version: args.Version, Phase: "downloading"}
		go job.install(root, endpoint, args.Version, key)
		writeJSON(w, http.StatusAccepted, job.status)
	default:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "需要 GET 或 POST"})
	}
}

func (job *dockerUpdateJob) install(root, endpoint, target string, key ed25519.PublicKey) {
	token := appUpdateToken(endpoint)
	feed, err := readAppUpdateFeed(appUpdateClient, endpoint, token)
	if err == nil && (!verifyDockerUpdate(feed.Docker, key, runtime.GOARCH) || feed.Docker.Version != target) {
		err = errors.New("版本清单已变化或签名无效，请重新检查更新")
	}
	if err == nil {
		client := *appUpdateClient
		client.Timeout = 3 * time.Minute
		client.CheckRedirect = dockerUpdateRedirect
		err = stageDockerUpdate(&client, root, endpoint, token, feed.Docker)
	}
	job.mu.Lock()
	if err != nil {
		job.status.Phase, job.status.Message = "failed", err.Error()
		job.mu.Unlock()
		return
	}
	job.status.Phase = "restarting"
	job.mu.Unlock()
	// Flush the accepted response and let Docker's restart policy register a healthy start.
	time.Sleep(max(time.Second, time.Until(dockerUpdateStartedAt.Add(11*time.Second))))
	process, err := os.FindProcess(os.Getpid())
	if err == nil {
		err = process.Signal(syscall.SIGTERM)
	}
	if err != nil {
		log.Printf("Docker 更新触发重启失败：%v", err)
		job.mu.Lock()
		job.status.Phase, job.status.Message = "failed", "新版已就绪，请重启 Docker 容器。"
		job.mu.Unlock()
	}
}
