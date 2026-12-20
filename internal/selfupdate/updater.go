// Package selfupdate 通过 GitHub Release 下载并原子替换当前 xwatch 可执行文件。
package selfupdate

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"golang.org/x/mod/semver"
)

const (
	repository      = "mochenya/xwatch"
	maxChecksumSize = 1 << 20
	maxArchiveSize  = 64 << 20
	maxBinarySize   = 128 << 20
)

// 状态值用于 CLI 输出与脚本判断。
const (
	StatusUpToDate        = "up_to_date"
	StatusUpdateAvailable = "update_available"
	StatusUpdated         = "updated"
)

// 本地 go build 可能把当前仓库编译成伪版本或带 dirty 后缀的版本，这类构建不允许自更新。
var pseudoVersionPattern = regexp.MustCompile(`^v\d+\.\d+\.\d+-(?:0\.)?\d{14}-[0-9a-f]{7,}(?:\+[0-9A-Za-z.-]+)?$`)

// Result 描述一次检查或更新的结果。
type Result struct {
	Current string `json:"current"`
	Latest  string `json:"latest"`
	Status  string `json:"status"`
	Path    string `json:"path,omitempty"`
}

// Updater 封装版本查询、下载校验与替换逻辑，字段可由测试注入假服务与目标路径。
type Updater struct {
	CurrentVersion string
	GOOS           string
	GOARCH         string
	Executable     string
	BaseURL        string
	Client         *http.Client
}

// New 创建使用当前运行平台默认参数的更新器。
func New(currentVersion string) *Updater {
	return &Updater{
		CurrentVersion: currentVersion,
		GOOS:           runtime.GOOS,
		GOARCH:         runtime.GOARCH,
	}
}

// Check 查询最新正式版并比较版本号，不下载或修改本地文件。
func (u *Updater) Check(ctx context.Context) (Result, error) {
	current, err := validateCurrentVersion(u.CurrentVersion)
	if err != nil {
		return Result{}, err
	}
	latest, err := u.latestVersion(ctx)
	if err != nil {
		return Result{}, err
	}
	result := Result{Current: current, Latest: latest, Status: StatusUpToDate}
	if semver.Compare(latest, current) > 0 {
		result.Status = StatusUpdateAvailable
	}
	return result, nil
}

// Update 检查并在存在新版本时下载、校验并原子替换当前可执行文件。
func (u *Updater) Update(ctx context.Context) (Result, error) {
	result, err := u.Check(ctx)
	if err != nil || result.Status != StatusUpdateAvailable {
		return result, err
	}
	if u.GOOS != "linux" && u.GOOS != "darwin" {
		return Result{}, fmt.Errorf("当前操作系统 %s 不支持自动更新，请从 GitHub Releases 手动下载", u.GOOS)
	}
	if u.GOARCH != "amd64" && u.GOARCH != "arm64" {
		return Result{}, fmt.Errorf("当前架构 %s 不支持自动更新，请从 GitHub Releases 手动下载", u.GOARCH)
	}

	target, err := u.executablePath()
	if err != nil {
		return Result{}, err
	}
	targetDir := filepath.Dir(target)
	if err := ensureWritable(targetDir); err != nil {
		return Result{}, err
	}

	assetVersion := strings.TrimPrefix(result.Latest, "v")
	assetName := fmt.Sprintf("xwatch_%s_%s_%s.tar.gz", assetVersion, u.GOOS, u.GOARCH)
	baseURL := strings.TrimRight(u.baseURL(), "/") + "/" + repository + "/releases/download/" + url.PathEscape(result.Latest) + "/"
	checksums, err := u.fetchChecksums(ctx, baseURL+"checksums.txt")
	if err != nil {
		return Result{}, err
	}
	expected, ok := checksums[assetName]
	if !ok {
		return Result{}, fmt.Errorf("checksums.txt 中缺少 %s 的校验值", assetName)
	}

	tmpDir, err := os.MkdirTemp("", "xwatch-update-*")
	if err != nil {
		return Result{}, fmt.Errorf("创建更新临时目录: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	archivePath := filepath.Join(tmpDir, assetName)
	actual, err := u.downloadFile(ctx, baseURL+assetName, archivePath)
	if err != nil {
		return Result{}, err
	}
	if !strings.EqualFold(actual, expected) {
		return Result{}, fmt.Errorf("SHA-256 校验失败: %s", assetName)
	}

	tmpBinary, err := extractBinary(archivePath, targetDir)
	if err != nil {
		return Result{}, err
	}
	defer func() {
		if tmpBinary != "" {
			_ = os.Remove(tmpBinary)
		}
	}()
	if err := verifyBinary(ctx, tmpBinary, result.Latest); err != nil {
		return Result{}, err
	}
	if err := os.Rename(tmpBinary, target); err != nil {
		return Result{}, fmt.Errorf("替换可执行文件失败: %w", err)
	}
	tmpBinary = ""
	result.Status = StatusUpdated
	result.Path = target
	return result, nil
}

func validateCurrentVersion(current string) (string, error) {
	if current == "" || current == "dev" || !semver.IsValid(current) || strings.Contains(current, "+dirty") || pseudoVersionPattern.MatchString(current) {
		return "", fmt.Errorf("当前版本 %q 不是正式发布版本，不支持自动更新；请使用 install.sh --version <tag> 覆盖安装", current)
	}
	if canonical := semver.Canonical(current); canonical != current {
		return "", fmt.Errorf("当前版本 %q 不是规范版本号，不支持自动更新", current)
	}
	return current, nil
}

func (u *Updater) latestVersion(ctx context.Context) (string, error) {
	// 跟随 releases/latest 的跳转解析 tag，避免未认证 GitHub API 的每小时限额影响更新。
	latestURL := strings.TrimRight(u.baseURL(), "/") + "/" + repository + "/releases/latest"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, latestURL, nil)
	if err != nil {
		return "", fmt.Errorf("构造版本查询请求: %w", err)
	}
	req.Header.Set("User-Agent", "xwatch/"+strings.TrimPrefix(u.CurrentVersion, "v"))

	resp, err := u.httpClient().Do(req)
	if err != nil {
		return "", fmt.Errorf("查询最新版本: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("查询最新版本失败（HTTP %d）", resp.StatusCode)
	}
	prefix := "/" + repository + "/releases/tag/"
	finalPath := resp.Request.URL.Path
	if !strings.HasPrefix(finalPath, prefix) {
		return "", fmt.Errorf("查询最新版本失败: 未能解析发布标签 %q", finalPath)
	}
	tag := strings.TrimPrefix(finalPath, prefix)
	if !semver.IsValid(tag) || semver.Canonical(tag) != tag {
		return "", fmt.Errorf("最新版本标签无效: %q", tag)
	}
	return tag, nil
}

func (u *Updater) fetchChecksums(ctx context.Context, rawURL string) (map[string]string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, fmt.Errorf("构造校验文件请求: %w", err)
	}
	req.Header.Set("User-Agent", "xwatch/"+strings.TrimPrefix(u.CurrentVersion, "v"))
	resp, err := u.httpClient().Do(req)
	if err != nil {
		return nil, fmt.Errorf("下载 checksums.txt: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("下载 checksums.txt 失败（HTTP %d）", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxChecksumSize+1))
	if err != nil {
		return nil, fmt.Errorf("读取 checksums.txt: %w", err)
	}
	if len(data) > maxChecksumSize {
		return nil, fmt.Errorf("checksums.txt 超过大小限制")
	}
	entries := make(map[string]string)
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 {
			continue
		}
		sum := strings.ToLower(fields[0])
		if len(sum) != sha256.Size*2 {
			continue
		}
		if _, err := hex.DecodeString(sum); err != nil {
			continue
		}
		name := strings.TrimPrefix(fields[1], "*")
		if name != "" {
			entries[name] = sum
		}
	}
	return entries, nil
}

func (u *Updater) downloadFile(ctx context.Context, rawURL, dest string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", fmt.Errorf("构造下载请求: %w", err)
	}
	req.Header.Set("User-Agent", "xwatch/"+strings.TrimPrefix(u.CurrentVersion, "v"))
	resp, err := u.httpClient().Do(req)
	if err != nil {
		return "", fmt.Errorf("下载更新归档: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("下载更新归档失败（HTTP %d）", resp.StatusCode)
	}
	f, err := os.Create(dest)
	if err != nil {
		return "", fmt.Errorf("创建归档临时文件: %w", err)
	}
	hasher := sha256.New()
	n, copyErr := io.Copy(io.MultiWriter(f, hasher), io.LimitReader(resp.Body, maxArchiveSize+1))
	closeErr := f.Close()
	if copyErr != nil {
		return "", fmt.Errorf("下载更新归档: %w", copyErr)
	}
	if n > maxArchiveSize {
		return "", fmt.Errorf("更新归档超过大小限制")
	}
	if closeErr != nil {
		return "", fmt.Errorf("写入更新归档: %w", closeErr)
	}
	return hex.EncodeToString(hasher.Sum(nil)), nil
}

func extractBinary(archivePath, destDir string) (string, error) {
	f, err := os.Open(archivePath)
	if err != nil {
		return "", fmt.Errorf("打开更新归档: %w", err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return "", fmt.Errorf("读取更新归档: %w", err)
	}
	defer gz.Close()

	tr := tar.NewReader(gz)
	var tmpPath string
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			if tmpPath != "" {
				_ = os.Remove(tmpPath)
			}
			return "", fmt.Errorf("读取更新归档: %w", err)
		}
		if path.IsAbs(hdr.Name) || strings.HasPrefix(path.Clean(hdr.Name), "../") || path.Clean(hdr.Name) == ".." {
			if tmpPath != "" {
				_ = os.Remove(tmpPath)
			}
			return "", fmt.Errorf("更新归档包含非法路径: %q", hdr.Name)
		}
		name := path.Clean(strings.TrimPrefix(hdr.Name, "./"))
		if name != "xwatch" {
			continue
		}
		if hdr.Typeflag != tar.TypeReg && hdr.Typeflag != tar.TypeRegA {
			if tmpPath != "" {
				_ = os.Remove(tmpPath)
			}
			return "", fmt.Errorf("更新归档中的 xwatch 不是普通文件")
		}
		if tmpPath != "" {
			_ = os.Remove(tmpPath)
			return "", fmt.Errorf("更新归档包含多个 xwatch 文件")
		}
		tmpPath, err = writeTempBinary(destDir, tr)
		if err != nil {
			return "", err
		}
	}
	if tmpPath == "" {
		return "", fmt.Errorf("更新归档中未找到 xwatch 可执行文件")
	}
	return tmpPath, nil
}

func writeTempBinary(dir string, src io.Reader) (string, error) {
	f, err := os.CreateTemp(dir, ".xwatch-update-*")
	if err != nil {
		return "", fmt.Errorf("创建临时可执行文件: %w", err)
	}
	name := f.Name()
	ok := false
	defer func() {
		if !ok {
			_ = f.Close()
			_ = os.Remove(name)
		}
	}()
	n, err := io.Copy(f, io.LimitReader(src, maxBinarySize+1))
	if err != nil {
		return "", fmt.Errorf("写入临时可执行文件: %w", err)
	}
	if n > maxBinarySize {
		return "", fmt.Errorf("新版本可执行文件超过大小限制")
	}
	if err := f.Chmod(0o755); err != nil {
		return "", fmt.Errorf("设置临时可执行文件权限: %w", err)
	}
	if err := f.Sync(); err != nil {
		return "", fmt.Errorf("同步临时可执行文件: %w", err)
	}
	if err := f.Close(); err != nil {
		return "", fmt.Errorf("关闭临时可执行文件: %w", err)
	}
	ok = true
	return name, nil
}

func verifyBinary(ctx context.Context, binaryPath, wantVersion string) error {
	verifyCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(verifyCtx, binaryPath, "version", "--compact")
	out, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("校验新版本二进制失败: %w", err)
	}
	var info struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(out, &info); err != nil || info.Version != wantVersion {
		return fmt.Errorf("校验新版本二进制版本失败: 期望 %s，得到 %q", wantVersion, strings.TrimSpace(string(out)))
	}
	return nil
}

func (u *Updater) executablePath() (string, error) {
	p := u.Executable
	if p == "" {
		var err error
		p, err = os.Executable()
		if err != nil {
			return "", fmt.Errorf("获取当前可执行文件路径: %w", err)
		}
	}
	resolved, err := filepath.EvalSymlinks(p)
	if err != nil {
		return "", fmt.Errorf("解析当前可执行文件路径: %w", err)
	}
	resolved, err = filepath.Abs(resolved)
	if err != nil {
		return "", fmt.Errorf("获取当前可执行文件绝对路径: %w", err)
	}
	return resolved, nil
}

func ensureWritable(dir string) error {
	f, err := os.CreateTemp(dir, ".xwatch-probe-*")
	if err != nil {
		return fmt.Errorf("安装目录 %s 不可写: %w；请使用 install.sh 安装到用户目录或手动替换", dir, err)
	}
	name := f.Name()
	_ = f.Close()
	_ = os.Remove(name)
	return nil
}

func (u *Updater) baseURL() string {
	if u.BaseURL != "" {
		return u.BaseURL
	}
	return "https://github.com"
}

func (u *Updater) httpClient() *http.Client {
	if u.Client != nil {
		return u.Client
	}
	return &http.Client{Timeout: 2 * time.Minute}
}
