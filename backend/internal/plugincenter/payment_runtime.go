package plugincenter

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"yingce/backend/internal/protocol"
)

func MaterializePaymentBackendFromPackage(packageDir, hash, backendEntry string, packageData []byte) (string, error) {
	digest := strings.ToLower(strings.TrimSpace(hash))
	root := filepath.Join(packageDir, "runtime", digest)
	if len(digest) == sha256.Size*2 && PaymentRuntimeReady(root, digest, strings.TrimSpace(backendEntry)) {
		return root, nil
	}
	if len(digest) == sha256.Size*2 && linkReadyPaymentRuntime(packageDir, digest, strings.TrimSpace(backendEntry)) {
		return root, nil
	}
	defer func() { rememberPaymentRuntime(digest, root, strings.TrimSpace(backendEntry)) }()
	// 只解压本机平台能执行的文件：官方包内含 7 个平台的可执行文件，
	// 其余平台的产物永远不会被 ResolveRPCBackendPath 选中，解压只是浪费 IO。
	entry := strings.TrimSpace(backendEntry)
	hostCandidates := make(map[string]struct{})
	for _, candidate := range protocol.PaymentRPCBackendCandidates(entry, runtime.GOOS, runtime.GOARCH) {
		hostCandidates[candidate] = struct{}{}
	}
	pkg, err := protocol.ParsePluginPackageFiles(packageData, func(name string) bool {
		if !strings.HasPrefix(name, "backend/") {
			return false
		}
		if _, host := hostCandidates[name]; host {
			return true
		}
		return !protocol.IsPaymentRPCBackendArtifact(entry, name)
	})
	if err != nil {
		return "", err
	}
	return MaterializePaymentBackend(packageDir, hash, pkg)
}

// readyPaymentRuntimes 记录本进程内已就绪的支付插件运行目录（摘要 -> 目录）。
// 同一摘要的运行目录内容完全相同，新的数据目录可以直接硬链接复用，
// 避免每次重新解压约 6MB 的可执行文件。生产环境只有一个数据目录，这里不会命中。
var readyPaymentRuntimes sync.Map // digest -> root

func rememberPaymentRuntime(digest, root, backendEntry string) {
	if PaymentRuntimeReady(root, digest, backendEntry) {
		readyPaymentRuntimes.Store(digest, root)
	}
}

// linkReadyPaymentRuntime 把本进程已就绪的同摘要运行目录硬链接到 packageDir。
// 源目录必须仍然通过就绪校验；任何一步失败都返回 false，由调用方走完整解压。
func linkReadyPaymentRuntime(packageDir, digest, backendEntry string) bool {
	cached, ok := readyPaymentRuntimes.Load(digest)
	if !ok {
		return false
	}
	source := cached.(string)
	root := filepath.Join(packageDir, "runtime", digest)
	if source == root || !PaymentRuntimeReady(source, digest, backendEntry) {
		return false
	}
	runtimeRoot := filepath.Join(packageDir, "runtime")
	if err := os.MkdirAll(runtimeRoot, 0o700); err != nil {
		return false
	}
	temporaryRoot, err := os.MkdirTemp(runtimeRoot, ".payment-runtime-")
	if err != nil {
		return false
	}
	defer os.RemoveAll(temporaryRoot)
	linkErr := filepath.WalkDir(source, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		target := filepath.Join(temporaryRoot, rel)
		if entry.IsDir() {
			return os.MkdirAll(target, 0o700)
		}
		if !entry.Type().IsRegular() {
			return fmt.Errorf("unexpected runtime entry %q", rel)
		}
		return os.Link(path, target)
	})
	if linkErr != nil || os.Rename(temporaryRoot, root) != nil {
		return false
	}
	return PaymentRuntimeReady(root, digest, backendEntry)
}

func MaterializePaymentBackend(packageDir, hash string, pkg protocol.PluginPackage) (string, error) {
	digest := strings.ToLower(strings.TrimSpace(hash))
	if len(digest) != sha256.Size*2 {
		return "", errors.New("支付插件包摘要无效")
	}
	if _, err := hex.DecodeString(digest); err != nil {
		return "", errors.New("支付插件包摘要无效")
	}

	runtimeRoot := filepath.Join(packageDir, "runtime")
	root := filepath.Join(runtimeRoot, digest)
	backendEntry := strings.TrimSpace(pkg.Manifest.Runtime.BackendEntry)
	if PaymentRuntimeReady(root, digest, backendEntry) {
		return root, nil
	}
	if err := os.MkdirAll(runtimeRoot, 0o700); err != nil {
		return "", fmt.Errorf("创建支付插件运行目录失败：%w", err)
	}
	temporaryRoot, err := os.MkdirTemp(runtimeRoot, ".payment-runtime-")
	if err != nil {
		return "", fmt.Errorf("创建支付插件临时运行目录失败：%w", err)
	}
	defer os.RemoveAll(temporaryRoot)

	for name, content := range pkg.Files {
		// content 为 nil 表示该条目按需未解压（见 ParsePluginPackageFiles），不能写成空文件。
		if content == nil || !strings.HasPrefix(name, "backend/") || strings.HasSuffix(name, "/") {
			continue
		}
		target := filepath.Join(temporaryRoot, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			return "", err
		}
		if err := os.WriteFile(target, content, 0o700); err != nil {
			return "", fmt.Errorf("写入支付插件运行文件失败：%w", err)
		}
	}
	if err := os.WriteFile(filepath.Join(temporaryRoot, paymentRuntimeReadyFile), []byte(digest+"\n"), 0o600); err != nil {
		return "", fmt.Errorf("写入支付插件运行状态失败：%w", err)
	}
	if err := os.Rename(temporaryRoot, root); err != nil {
		if PaymentRuntimeReady(root, digest, backendEntry) {
			return root, nil
		}
		// Digest directories are immutable once ready. An unmarked directory can
		// only be residue from an interrupted extraction and is safe to replace.
		if removeErr := os.RemoveAll(root); removeErr != nil {
			return "", fmt.Errorf("清理未完成的支付插件运行目录失败：%w", removeErr)
		}
		if renameErr := os.Rename(temporaryRoot, root); renameErr != nil {
			return "", fmt.Errorf("发布支付插件运行目录失败：%w", renameErr)
		}
	}
	return root, nil
}

func PaymentRuntimeReady(root, digest, backendEntry string) bool {
	ready, err := os.ReadFile(filepath.Join(root, paymentRuntimeReadyFile))
	if err != nil || strings.TrimSpace(string(ready)) != digest {
		return false
	}
	return protocol.HasAnyPaymentRPCBackend(backendEntry, paymentRuntimeBackendFiles(root))
}

func paymentRuntimeBackendFiles(root string) map[string][]byte {
	files := map[string][]byte{}
	backendRoot := filepath.Join(root, "backend")
	_ = filepath.WalkDir(backendRoot, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			return nil
		}
		files[filepath.ToSlash(rel)] = []byte{1}
		return nil
	})
	return files
}
