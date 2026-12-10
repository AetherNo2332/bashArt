package plugincenter

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// RecordSnapshot freezes the registry entry under the runtime lock.
func (c *Runtime) RecordSnapshot(id string) (Record, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	record, ok := c.plugins[id]
	return record, ok
}

// Package returns the cached package using the same path and error contract as the host API.
func (c *Runtime) Package(id string) ([]byte, string, error) {
	record, ok := c.RecordSnapshot(strings.TrimSpace(id))
	if !ok {
		return nil, "", fmt.Errorf("插件 %q 不存在", id)
	}
	if record.PackagePath == "" {
		return nil, "", fmt.Errorf("插件 %q 没有可下载的包文件", id)
	}
	data, err := os.ReadFile(filepath.Join(c.packageDir, filepath.Base(record.PackagePath)))
	if err != nil {
		return nil, "", fmt.Errorf("读取插件包失败：%w", err)
	}
	return data, record.FileName, nil
}
