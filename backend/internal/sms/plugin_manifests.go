package sms

import "yingce/backend/internal/protocol"

func BundledPluginManifests() []protocol.Manifest {
	result := make([]protocol.Manifest, 0, 2)
	for _, p := range []struct{ ID, Provider, Name string }{{PluginAliyun, Aliyun, "阿里云短信"}, {PluginTencent, Tencent, "腾讯云短信"}} {
		result = append(result, protocol.Manifest{
			APIVersion: "yingce.plugin/v1",
			Metadata:   protocol.Metadata{ID: p.ID, Version: "1.0.0", Name: p.Name, Vendor: p.Name, Enabled: false, Installable: true, Description: "系统短信插件；支持多渠道、场景模板和发送记录。凭据在短信渠道管理中配置。", Documentation: "# " + p.Name + "\n\n使用 go-sms-sender v0.25.0 聚合库及受控传输扩展。发送受理不等于送达，不自动重试。"},
			Surfaces:   []string{"settings"}, Runtime: protocol.ManifestRuntime{Backend: "host:sms-" + p.Provider, Web: "host"},
			Permissions: []string{"send"}, Contributes: protocol.ManifestContributions{SMSProviders: []protocol.ManifestSMSProvider{{ID: p.Provider, Label: p.Name}}},
		})
	}
	return result
}
