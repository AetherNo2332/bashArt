package storage

import "log/slog"

// StorageSettingWithRuntimePolicy applies SDK transfer limits, not quota or
// authorization policy. Like the original host method, a policy read failure
// retains the normalized input, including any valid Runtime values it carried.
// NormalizeSettings supplies only missing SDK limits; this is not a successful
// policy read. NewApplication rejects missing dependencies before production use.
func (s *Application) StorageSettingWithRuntimePolicy(setting Settings) Settings {
	setting = NormalizeSettings(setting)
	if s == nil || NilPort(s.deps.Policy) {
		slog.Error("storage runtime policy unavailable", "error", ErrUnavailable)
		return setting
	}
	policy, err := s.deps.Policy.StoragePolicy()
	if err != nil {
		return setting
	}
	setting.Runtime = policy.Runtime
	return NormalizeSettings(setting)
}

func DeleteObject(setting Settings, objectKey string) error {
	switch NormalizeSettings(setting).Provider {
	case s3Provider, volcengineTOSProvider:
		return DeleteS3Object(setting, objectKey)
	case tencentCOSProvider:
		return DeleteTencentCOSObject(setting, objectKey)
	case qiniuKodoProvider:
		return DeleteQiniuObject(setting, objectKey)
	default:
		return DeleteAliyunOSSObject(setting, objectKey)
	}
}

func VerifyOSSConnection(value Settings, testKey string) error {
	return VerifyConnection(ConnectionProbe{Put: PutOSSObject, Get: GetOSSObjectRange, Delete: DeleteObject}, value, testKey)
}
