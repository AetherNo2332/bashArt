package redact

import "bytes"

// defaultMaxPending 限制跨分片匹配的缓冲；超过后强制冲刷，避免无界内存。
const defaultMaxPending = 256 << 10

// Stream 在跨分片的字节流中替换固定 secret，替换结果统一为 Placeholder。
type Stream struct {
	secrets    [][]byte
	pending    []byte
	maxPending int
}

// NewStream 用一组固定 secret 初始化流式脱敏；空 secret 被忽略。
func NewStream(secrets ...string) *Stream {
	s := &Stream{maxPending: defaultMaxPending}
	for _, secret := range secrets {
		if secret != "" {
			s.secrets = append(s.secrets, []byte(secret))
		}
	}
	return s
}

// Push 追加一个分片并返回可安全写出的前缀；final=true 时冲刷全部缓冲。
func (s *Stream) Push(chunk []byte, final bool) []byte {
	s.pending = append(s.pending, chunk...)
	for _, secret := range s.secrets {
		s.pending = bytes.ReplaceAll(s.pending, secret, []byte(Placeholder))
	}
	if final {
		out := append([]byte(nil), s.pending...)
		s.pending = s.pending[:0]
		return out
	}
	keep := 0
	for _, secret := range s.secrets {
		if length := prefixSuffixLength(s.pending, secret); length > keep {
			keep = length
		}
	}
	if len(s.pending)-keep > s.maxPending {
		keep = 0
	}
	cut := len(s.pending) - keep
	out := append([]byte(nil), s.pending[:cut]...)
	s.pending = append(s.pending[:0], s.pending[cut:]...)
	return out
}

// prefixSuffixLength 返回 pending 末尾与 secret 前缀匹配的最长长度。
func prefixSuffixLength(data, secret []byte) int {
	limit := len(secret) - 1
	if len(data) < limit {
		limit = len(data)
	}
	for length := limit; length > 0; length-- {
		if bytes.Equal(data[len(data)-length:], secret[:length]) {
			return length
		}
	}
	return 0
}
