package plugincenter

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"yingce/backend/internal/payment"
	"yingce/backend/internal/protocol"
)

func (c *Runtime) reload() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	stored, err := c.readRegistry()
	if err != nil {
		return err
	}
	plugins := make(map[string]Record)
	for _, storedRecord := range stored {
		data := storedRecord.Raw
		if len(data) > protocolPluginMaxBytes {
			return fmt.Errorf("plugin %s exceeds %d bytes", storedRecord.ID, protocolPluginMaxBytes)
		}
		var manifest protocol.Manifest
		if err := json.Unmarshal(data, &manifest); err != nil {
			return fmt.Errorf("decode plugin %s: %w", storedRecord.ID, err)
		}
		metadata := manifest.Metadata
		if strings.TrimSpace(metadata.ID) == "" {
			return fmt.Errorf("plugin %s has no metadata id", storedRecord.ID)
		}
		if _, exists := plugins[metadata.ID]; exists {
			return fmt.Errorf("duplicate installed protocol %q", metadata.ID)
		}
		packageSHA256 := storedRecord.PackageSHA256
		if packageSHA256 == "" && strings.TrimSpace(storedRecord.PackagePath) == "" {
			packageSHA256 = PackageHash(data)
		}
		plugins[metadata.ID] = Record{Raw: data, Metadata: metadata, Source: storedRecord.Source, FileName: storedRecord.FileName, PackagePath: storedRecord.PackagePath, PackageSHA256: packageSHA256, SHA256: packageSHA256, InstalledAt: storedRecord.InstalledAt, UpdatedAt: storedRecord.UpdatedAt, Status: "invalid"}
	}
	registry, err := protocol.NewRegistry()
	if err != nil {
		return err
	}
	for id, record := range plugins {
		var manifest protocol.Manifest
		if err := json.Unmarshal(record.Raw, &manifest); err != nil {
			record.Error = err.Error()
			plugins[id] = record
			continue
		}
		if len(manifest.Contributes.PaymentProviders) > 0 && record.Source == PluginOriginUploaded {
			backend := strings.TrimSpace(manifest.Runtime.Backend)
			if strings.HasPrefix(backend, "host:") {
				record.Metadata.Enabled = false
				record.Status = "invalid"
				record.Error = "首期支付插件只能使用系统宿主适配器"
				plugins[id] = record
				continue
			}
			if backend != "rpc" && backend != "wasm" {
				record.Metadata.Enabled = false
				record.Status = "invalid"
				record.Error = "上传支付插件必须声明 rpc 或 wasm 后端"
				plugins[id] = record
				continue
			}
		}
		if len(manifest.Contributes.SMSProviders) > 0 && (record.Source == PluginOriginUploaded || !IsSystemSMSPluginID(id)) {
			record.Metadata.Enabled, record.Status, record.Error = false, "invalid", "短信插件仅支持系统宿主适配器"
			plugins[id] = record
			continue
		}
		if (len(manifest.Contributes.PaymentProviders) > 0 || len(manifest.Contributes.SMSProviders) > 0) && len(manifest.Contributes.Providers) == 0 {
			if record.Metadata.Enabled {
				record.Status = "enabled"
			} else {
				record.Status = "disabled"
			}
			plugins[id] = record
			continue
		}
		adapters, loadErr := protocol.LoadInstalledProviders(record.Raw, nil)
		if loadErr != nil {
			record.Metadata.Enabled = false
			record.Metadata.UnavailableReason = loadErr.Error()
			record.Error = loadErr.Error()
			_ = registry.Register(protocol.UnavailableAdapter{Info: record.Metadata})
			plugins[id] = record
			continue
		}
		if !record.Metadata.Enabled {
			record.Status = "disabled"
			for _, adapter := range adapters {
				info := adapter.Metadata()
				info.Enabled = false
				_ = registry.Register(protocol.UnavailableAdapter{Info: info})
			}
			plugins[id] = record
			continue
		}
		registrationFailed := false
		for _, adapter := range adapters {
			if err := registry.Register(adapter); err != nil {
				record.Error = err.Error()
				registrationFailed = true
			}
		}
		if registrationFailed {
			plugins[id] = record
			continue
		}
		record.Status = "enabled"
		plugins[id] = record
	}
	c.plugins = plugins
	c.registry = registry
	// Payment adapters are loaded exclusively from validated plugin packages.
	// An empty registry is intentional when the official package is unavailable;
	// payment writes must fail closed instead of silently using host code.
	basePayment, registryErr := payment.NewRegistry()
	if registryErr != nil {
		return registryErr
	}
	dynamicPayments := make([]payment.Provider, 0)
	for id, record := range plugins {
		if (record.Source != PluginOriginUploaded && record.Source != PluginOriginOfficial && record.Source != PluginOriginSystem) || !record.Metadata.Enabled || record.Status != "enabled" {
			continue
		}
		var manifest protocol.Manifest
		if err := json.Unmarshal(record.Raw, &manifest); err != nil || len(manifest.Contributes.PaymentProviders) == 0 {
			continue
		}
		if strings.TrimSpace(manifest.Runtime.Backend) != "rpc" {
			record.Status = "invalid"
			record.Error = "wasm 支付运行时尚未启用"
			plugins[id] = record
			continue
		}
		packageData, readErr := os.ReadFile(filepath.Join(c.packageDir, filepath.Base(record.PackagePath)))
		if readErr != nil {
			record.Status = "invalid"
			record.Error = "支付插件包文件不存在"
			plugins[id] = record
			continue
		}
		packageSHA256 := PackageHash(packageData)
		if expected := strings.TrimSpace(record.PackageSHA256); expected != "" && !strings.EqualFold(expected, packageSHA256) {
			record.Status = "invalid"
			record.Error = "支付插件包完整性校验失败"
			plugins[id] = record
			continue
		}
		record.PackageSHA256 = packageSHA256
		record.SHA256 = packageSHA256
		plugins[id] = record
		runtimeDir, materializeErr := MaterializePaymentBackendFromPackage(c.packageDir, packageSHA256, manifest.Runtime.BackendEntry, packageData)
		if materializeErr != nil {
			record.Status = "invalid"
			record.Error = materializeErr.Error()
			plugins[id] = record
			continue
		}
		for _, contribution := range manifest.Contributes.PaymentProviders {
			provider, providerErr := payment.NewRPCProvider(payment.DescriptorFromManifest(manifest, contribution), runtimeDir, manifest.Runtime.BackendEntry)
			if providerErr != nil {
				record.Status = "invalid"
				record.Error = providerErr.Error()
				continue
			}
			dynamicPayments = append(dynamicPayments, provider)
		}
	}
	dynamicIDs := make(map[string]struct{}, len(dynamicPayments))
	for _, provider := range dynamicPayments {
		dynamicIDs[provider.Descriptor().ID] = struct{}{}
	}
	baseProviders := make([]payment.Provider, 0)
	for _, provider := range basePayment.Providers() {
		if _, replaced := dynamicIDs[provider.Descriptor().ID]; !replaced {
			baseProviders = append(baseProviders, provider)
		}
	}
	providers := append(baseProviders, dynamicPayments...)
	c.paymentRegistry, err = payment.NewRegistry(providers...)
	if err != nil {
		return err
	}
	c.plugins = plugins
	return nil
}

// MaterializePaymentBackendFromPackage 先按摘要检查运行目录是否已就绪，只有需要落盘时
// 才完整解析插件包。摘要已由调用方对原始字节校验，就绪标记与摘要一一对应，
// 因此跳过解析不会放过被篡改的包。
