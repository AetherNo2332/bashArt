package plugincenter

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"yingce/backend/internal/protocol"
)

type officialPluginPackage struct {
	path string
	data []byte
	hash string
	info protocol.PluginPackageInfo
}

type officialPluginPackageKey struct {
	path    string
	size    int64
	modTime int64
}

// officialPluginPackageCache 在进程内缓存官方插件包的读取结果。
//
// 官方包随镜像发布、运行期间不会变化；以路径 + 大小 + 修改时间作键，文件被替换时
// 自然失效。生产环境每个进程只构造一次 Service，缓存几乎无收益；但测试会构造上千个
// Service，每次重新读取、哈希、解析 85MB 的官方包会让后端测试慢数分钟。
var officialPluginPackageCache sync.Map // officialPluginPackageKey -> officialPluginPackage

func inspectOfficialPluginPackage(path string) (officialPluginPackage, error) {
	info, err := os.Stat(path)
	if err != nil {
		return officialPluginPackage{}, err
	}
	key := officialPluginPackageKey{path: path, size: info.Size(), modTime: info.ModTime().UnixNano()}
	if cached, ok := officialPluginPackageCache.Load(key); ok {
		result := cached.(officialPluginPackage)
		// Manifest 含指针与切片字段；每个调用方拿到独立解码的副本，缓存条目永远不会被共享修改。
		// 清单只有几 KB，重新解码的成本可以忽略，昂贵的是读包、哈希与 zip 结构校验。
		var manifest protocol.Manifest
		if err := json.Unmarshal(result.info.ManifestRaw, &manifest); err != nil {
			return officialPluginPackage{}, err
		}
		result.info.Manifest = manifest
		return result, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return officialPluginPackage{}, err
	}
	// 启动只需要清单：支付插件包内含多平台可执行文件（解压约 44MB/个），
	// 真正落盘执行时 reload 会按摘要校验并只解压本机平台需要的文件。
	pkg, err := protocol.InspectPluginPackage(data)
	if err != nil {
		return officialPluginPackage{}, err
	}
	result := officialPluginPackage{path: path, data: data, hash: PackageHash(data), info: pkg}
	officialPluginPackageCache.Store(key, result)
	return result, nil
}

func IsSystemPaymentPluginID(id string) bool {
	_, ok := SystemPaymentPolicies[strings.TrimSpace(id)]
	return ok
}

func isBuiltInPluginSource(source string) bool {
	switch strings.TrimSpace(source) {
	case "bundled", PluginOriginOfficial, PluginOriginSystem:
		return true
	default:
		return false
	}
}

func OfficialPluginPackageDir() (string, error) {
	if configured := strings.TrimSpace(os.Getenv("CANVAS_OFFICIAL_PLUGIN_DIR")); configured != "" {
		info, err := os.Stat(configured)
		if err != nil || !info.IsDir() {
			return "", fmt.Errorf("CANVAS_OFFICIAL_PLUGIN_DIR 不是可读目录：%s", configured)
		}
		return configured, nil
	}
	workingDir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	candidates := []string{"/app/plugin-packages"}
	current := workingDir
	for range 8 {
		candidates = append(candidates, filepath.Join(current, "plugin-packages"))
		parent := filepath.Dir(current)
		if parent == current {
			break
		}
		current = parent
	}
	for _, candidate := range candidates {
		if info, err := os.Stat(candidate); err == nil && info.IsDir() {
			return candidate, nil
		}
	}
	return "", errors.New("未找到官方 plugin-packages 目录；请设置 CANVAS_OFFICIAL_PLUGIN_DIR")
}

// OfficialPackageInfo is a snapshot from the shared official-package cache.
type OfficialPackageInfo struct {
	Path string
	Data []byte
	Hash string
	Info protocol.PluginPackageInfo
}

func InspectOfficialPluginPackage(path string) (OfficialPackageInfo, error) {
	value, err := inspectOfficialPluginPackage(path)
	if err != nil {
		return OfficialPackageInfo{}, err
	}
	return OfficialPackageInfo{Path: value.path, Data: value.data, Hash: value.hash, Info: value.info}, nil
}
