package transcode

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// ProbeCodec 解析本地 mp4 的 stsd 首个视频 sample entry fourcc，返回 h264/h265 等。
// 非 mp4 容器或解析失败返回空串（调用方按“无需转码”处理，前端仍可用原件）。
func ProbeCodec(path string) Codec {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()

	// 顶层 box 遍历（跳过 mdat 数据体），定位 moov。
	var moovSize int64
	var moovData []byte
	pos := int64(0)
	for {
		boxType, size, err := readMP4BoxHeaderAt(f, pos)
		if err != nil {
			return ""
		}
		switch boxType {
		case "moov":
			if size > MaxMoovSize {
				return ""
			}
			moovData = make([]byte, size-8)
			if _, err := f.ReadAt(moovData, pos+8); err != nil {
				return ""
			}
			moovSize = size
		}
		pos += size
		if moovSize != 0 {
			break
		}
		if size < 8 {
			return ""
		}
	}
	return CodecFromMoov(moovData)
}

// InspectCodec 返回 codec 判定及浏览器兼容性结论。
func InspectCodec(path string) CodecInfo {
	codec := ProbeCodec(path)
	return CodecInfo{Codec: codec, BrowserCompatible: BrowserCompatibleCodec(codec)}
}

// BrowserCompatibleCodec 报告该编码能否被现代浏览器原生播放。
func BrowserCompatibleCodec(codec Codec) bool {
	switch codec {
	case CodecH264, CodecAV1, CodecVP9:
		return true
	default:
		return false
	}
}

// NeedsPlaybackTranscode 报告该编码是否需要生成 H.264 播放副本。
func NeedsPlaybackTranscode(codec Codec) bool {
	return codec == CodecH265 || codec == CodecMPEG4
}

// readMP4BoxHeaderAt 定位文件 pos 处的 box（8/16 字节头），返回类型与总大小。
func readMP4BoxHeaderAt(r io.ReaderAt, pos int64) (string, int64, error) {
	var hdr [16]byte
	if _, err := r.ReadAt(hdr[:8], pos); err != nil {
		return "", 0, err
	}
	size := int64(binary.BigEndian.Uint32(hdr[:4]))
	boxType := string(hdr[4:8])
	if size == 1 {
		if _, err := r.ReadAt(hdr[8:16], pos+8); err != nil {
			return "", 0, err
		}
		size = int64(binary.BigEndian.Uint64(hdr[8:16]))
	}
	if size < 8 {
		return "", 0, fmt.Errorf("invalid box size %d", size)
	}
	return boxType, size, nil
}

// CodecFromMoov 在 moov 子树中找出所有 stsd，取首个视频 sample entry fourcc。
func CodecFromMoov(moov []byte) Codec {
	for _, stsdBody := range boxBodies(moov, "stsd") {
		// stsd = fullbox(4) + entry_count(4) + entries…
		// 首个 sample entry：entry_size(4) + fourcc(4) → fourcc 在 body+12。
		if stsdBody+16 > len(moov) {
			continue
		}
		fourcc := string(moov[stsdBody+12 : stsdBody+16])
		switch fourcc {
		case "avc1":
			return CodecH264
		case "hvc1", "hev1":
			return CodecH265
		case "av01":
			return CodecAV1
		case "vp09":
			return CodecVP9
		case "mp4v":
			return CodecMPEG4
		}
	}
	return ""
}

// boxBodies 在 data 中递归查找类型为 want 的 box，返回其 body 起始偏移。
// 只下钻容器 box（moov/trak/mdia/minf/stbl），避免误入 sample entry 内部。
func boxBodies(data []byte, want string) []int {
	var out []int
	var walk func(start, end int)
	walk = func(start, end int) {
		pos := start
		for pos+8 <= end {
			size := int(binary.BigEndian.Uint32(data[pos : pos+4]))
			boxType := string(data[pos+4 : pos+8])
			hdr := 8
			if size == 1 {
				if pos+16 > end {
					return
				}
				size = int(binary.BigEndian.Uint64(data[pos+8 : pos+16]))
				hdr = 16
			}
			if size < 8 || pos+size > end {
				return
			}
			if boxType == want {
				out = append(out, pos+hdr)
			}
			switch boxType {
			case "moov", "trak", "mdia", "minf", "stbl":
				walk(pos+hdr, pos+size)
			}
			pos += size
		}
	}
	walk(0, len(data))
	return out
}

// EnsurePlaybackCopy 用 ffmpeg 将任意输入转为 H.264/AAC mp4（faststart、yuv420p、偶数尺寸）。
func EnsurePlaybackCopy(ctx context.Context, request TranscodeRequest) (PlaybackArtifact, error) {
	if strings.TrimSpace(request.SourcePath) == "" || strings.TrimSpace(request.DestinationPath) == "" {
		return PlaybackArtifact{}, fmt.Errorf("%w：源或目标路径为空", ErrTranscodeFailed)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := os.MkdirAll(filepath.Dir(request.DestinationPath), 0o750); err != nil {
		return PlaybackArtifact{}, err
	}
	cmd := exec.CommandContext(ctx, "ffmpeg", "-hide_banner", "-loglevel", "error", "-y",
		"-i", request.SourcePath,
		"-c:v", "libx264", "-preset", "veryfast", "-crf", "23",
		"-pix_fmt", "yuv420p", "-vf", "scale=trunc(iw/2)*2:trunc(ih/2)*2",
		"-c:a", "aac", "-b:a", "128k", "-movflags", "+faststart",
		request.DestinationPath)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return PlaybackArtifact{}, fmt.Errorf("%w：%s", ErrTranscodeFailed, clipText(msg, 800))
	}
	return PlaybackArtifact{
		Path:      request.DestinationPath,
		ObjectKey: filepath.Base(request.DestinationPath),
		Codec:     CodecH264,
	}, nil
}

// PlaybackObjectKey 返回资源播放副本的固定对象键。
func PlaybackObjectKey(resourceID string) string {
	return resourceID + ".mp4"
}

// PlaybackPath 返回数据目录下播放副本的本地路径。
func PlaybackPath(dataDir string, objectKey string) string {
	return filepath.Join(dataDir, PlaybackDirName, filepath.FromSlash(objectKey))
}

func clipText(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max]
}
