// Package internal holds the pure-Go MP4 parser of the probe subpackage. It
// reads the top-level boxes, the moov box and the stsd sample entries directly
// from bytes: no ffmpeg, no shell, no temporary file.
package internal

import (
	"encoding/binary"
	"fmt"
	"time"

	"bashart/backend/capability/assets/api"
)

// Limits is the probe budget injected by the capability.
type Limits struct {
	Timeout      time.Duration
	MaxDimension int
	MaxMoovSize  int64
}

// box is one ISO-BMFF box: a four-character type plus its payload.
type box struct {
	typ  string
	body []byte
}

// Probe parses data and returns the media verdict. elapsed reports how much of
// the probe budget has been spent so far.
func Probe(data []byte, limits Limits, elapsed func() time.Duration) (api.ProbeInfo, error) {
	if len(data) < 16 {
		return api.ProbeInfo{}, fmt.Errorf("%w: media is too short", api.ErrInvalidInput)
	}
	if limits.MaxMoovSize <= 0 {
		limits.MaxMoovSize = 128 << 20
	}
	if limits.MaxDimension <= 0 {
		limits.MaxDimension = 16384
	}
	top, err := walk(data)
	if err != nil {
		return api.ProbeInfo{}, err
	}
	info := api.ProbeInfo{Container: "mp4"}
	moovIndex, mdatIndex := -1, -1
	for i, b := range top {
		switch b.typ {
		case "ftyp":
			if len(b.body) >= 4 {
				info.Container = "mp4:" + string(b.body[:4])
			}
		case "moov":
			moovIndex = i
		case "mdat":
			if mdatIndex < 0 {
				mdatIndex = i
			}
		}
	}
	if moovIndex < 0 {
		return api.ProbeInfo{}, fmt.Errorf("%w: moov box not found", api.ErrInvalidInput)
	}
	info.FastStart = mdatIndex < 0 || moovIndex < mdatIndex
	if int64(len(top[moovIndex].body)) > limits.MaxMoovSize {
		return api.ProbeInfo{}, fmt.Errorf("%w: moov is %d bytes, limit %d", api.ErrInvalidInput, len(top[moovIndex].body), limits.MaxMoovSize)
	}
	if elapsed != nil && elapsed() > limits.Timeout {
		return api.ProbeInfo{}, fmt.Errorf("%w: probe exceeded %s", api.ErrInvalidInput, limits.Timeout)
	}

	children, err := walk(top[moovIndex].body)
	if err != nil {
		return api.ProbeInfo{}, err
	}
	var (
		timescale, duration int64
		hasVideo, hasAudio  bool
	)
	for _, child := range children {
		switch child.typ {
		case "mvhd":
			timescale, duration = movieHeader(child.body)
		case "trak":
			track, err := walk(child.body)
			if err != nil {
				return api.ProbeInfo{}, err
			}
			for _, part := range track {
				switch part.typ {
				case "tkhd":
					if w, h := trackHeader(part.body); w > 0 && h > 0 && info.Width == 0 {
						info.Width, info.Height = w, h
					}
				case "mdia":
					handler, codec, width, height, err := mediaHeader(part.body)
					if err != nil {
						return api.ProbeInfo{}, err
					}
					switch handler {
					case "vide":
						hasVideo = true
						if codec != "" {
							info.VideoCodec = codec
						}
						if width > 0 && height > 0 {
							info.Width, info.Height = width, height
						}
					case "soun":
						hasAudio = true
						if codec != "" {
							info.AudioCodec = codec
						}
					}
				}
			}
		}
	}
	if timescale > 0 && duration > 0 {
		info.DurationMillis = duration * 1000 / timescale
	}
	if info.Width > limits.MaxDimension || info.Height > limits.MaxDimension {
		return api.ProbeInfo{}, fmt.Errorf("%w: %dx%d exceeds %d px", api.ErrInvalidInput, info.Width, info.Height, limits.MaxDimension)
	}
	if elapsed != nil && elapsed() > limits.Timeout {
		return api.ProbeInfo{}, fmt.Errorf("%w: probe exceeded %s", api.ErrInvalidInput, limits.Timeout)
	}

	videoNeeds := hasVideo && info.VideoCodec != "avc1" && info.VideoCodec != "avc3"
	audioNeeds := hasAudio && info.AudioCodec != "mp4a"
	info.NeedsTranscode = videoNeeds || audioNeeds || !info.FastStart
	return info, nil
}

// walk splits one byte range into boxes.
func walk(data []byte) ([]box, error) {
	var out []box
	for len(data) >= 8 {
		size := int64(binary.BigEndian.Uint32(data[:4]))
		typ := string(data[4:8])
		header := int64(8)
		switch {
		case size == 1:
			if len(data) < 16 {
				return nil, fmt.Errorf("%w: truncated 64-bit box %q", api.ErrInvalidInput, typ)
			}
			size = int64(binary.BigEndian.Uint64(data[8:16]))
			header = 16
		case size == 0:
			size = int64(len(data))
		}
		if size < header || size > int64(len(data)) {
			return nil, fmt.Errorf("%w: box %q has invalid size %d", api.ErrInvalidInput, typ, size)
		}
		out = append(out, box{typ: typ, body: data[header:size]})
		data = data[size:]
	}
	if len(data) != 0 {
		return nil, fmt.Errorf("%w: %d trailing bytes", api.ErrInvalidInput, len(data))
	}
	return out, nil
}

// child returns the first box of a given type.
func child(data []byte, typ string) (box, bool) {
	boxes, err := walk(data)
	if err != nil {
		return box{}, false
	}
	for _, b := range boxes {
		if b.typ == typ {
			return b, true
		}
	}
	return box{}, false
}

// movieHeader reads timescale and duration from mvhd.
func movieHeader(body []byte) (timescale, duration int64) {
	if len(body) < 4 {
		return 0, 0
	}
	version := body[0]
	if version == 1 {
		if len(body) < 32 {
			return 0, 0
		}
		timescale = int64(binary.BigEndian.Uint32(body[20:24]))
		duration = int64(binary.BigEndian.Uint64(body[24:32]))
		return timescale, duration
	}
	if len(body) < 20 {
		return 0, 0
	}
	timescale = int64(binary.BigEndian.Uint32(body[12:16]))
	duration = int64(binary.BigEndian.Uint32(body[16:20]))
	return timescale, duration
}

// trackHeader reads the 16.16 fixed-point display size from tkhd.
func trackHeader(body []byte) (width, height int) {
	if len(body) < 4 {
		return 0, 0
	}
	base := 4 + 20
	if body[0] == 1 {
		base = 4 + 32
	}
	// reserved(8) layer(2) alt_group(2) volume(2) reserved(2) matrix(36)
	offset := base + 52
	if len(body) < offset+8 {
		return 0, 0
	}
	return int(binary.BigEndian.Uint32(body[offset:offset+4]) >> 16),
		int(binary.BigEndian.Uint32(body[offset+4:offset+8]) >> 16)
}

// mediaHeader walks mdia and returns the handler type plus the first sample
// entry of the track.
func mediaHeader(body []byte) (handler, codec string, width, height int, err error) {
	parts, err := walk(body)
	if err != nil {
		return "", "", 0, 0, err
	}
	var stsd []byte
	for _, part := range parts {
		switch part.typ {
		case "hdlr":
			if len(part.body) >= 12 {
				handler = string(part.body[8:12])
			}
		case "minf":
			minf, err := walk(part.body)
			if err != nil {
				return "", "", 0, 0, err
			}
			for _, m := range minf {
				if m.typ != "stbl" {
					continue
				}
				stbl, err := walk(m.body)
				if err != nil {
					return "", "", 0, 0, err
				}
				for _, s := range stbl {
					if s.typ == "stsd" {
						stsd = s.body
					}
				}
			}
		}
	}
	if len(stsd) < 8 {
		return handler, "", 0, 0, nil
	}
	count := int(binary.BigEndian.Uint32(stsd[4:8]))
	rest := stsd[8:]
	for i := 0; i < count && len(rest) >= 8; i++ {
		size := int64(binary.BigEndian.Uint32(rest[:4]))
		if size < 8 || size > int64(len(rest)) {
			return "", "", 0, 0, fmt.Errorf("%w: invalid sample entry size %d", api.ErrInvalidInput, size)
		}
		entryType := string(rest[4:8])
		payload := rest[8:size]
		if codec == "" {
			codec = entryType
		}
		if handler == "vide" && len(payload) >= 28 {
			width = int(binary.BigEndian.Uint16(payload[24:26]))
			height = int(binary.BigEndian.Uint16(payload[26:28]))
		}
		rest = rest[size:]
	}
	return handler, codec, width, height, nil
}
