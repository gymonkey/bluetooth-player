package library

import (
	"encoding/binary"
	"io"
	"os"
)

// mp3Duration 解析 MP3 帧头估算时长：
// 有 Xing/Info 头时按总帧数精确计算，否则按首个帧头码率估算。
// 解析失败返回 0。
func mp3Duration(path string) float64 {
	f, err := os.Open(path)
	if err != nil {
		return 0
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return 0
	}

	buf := make([]byte, 64<<10)
	n, _ := io.ReadFull(f, buf)
	data := buf[:n]
	if n < 4 {
		return 0
	}

	// 跳过 ID3v2 标签
	offset := 0
	if string(data[:3]) == "ID3" && len(data) > 10 {
		size := int(data[6]&0x7f)<<21 | int(data[7]&0x7f)<<14 | int(data[8]&0x7f)<<7 | int(data[9]&0x7f)
		offset = 10 + size
		if offset >= len(data) {
			return 0
		}
	}

	// 定位首个帧同步字
	pos := -1
	for i := offset; i+4 <= len(data); i++ {
		if data[i] == 0xFF && data[i+1]&0xE0 == 0xE0 {
			pos = i
			break
		}
	}
	if pos < 0 {
		return 0
	}
	h := parseFrameHeader(data[pos : pos+4])
	if h == nil {
		return 0
	}

	// Xing/Info 头位于首帧音频数据起始处（side info 之后）
	sideInfo := 17 // MPEG1 单声道
	if h.version == 3 { // MPEG1
		if h.channels == 1 {
			sideInfo = 17
		} else {
			sideInfo = 32
		}
	} else { // MPEG2/2.5
		sideInfo = 9
	}
	xingPos := pos + 4 + sideInfo
	if xingPos+16 <= len(data) {
		tagName := string(data[xingPos : xingPos+4])
		if tagName == "Xing" || tagName == "Info" {
			flags := binary.BigEndian.Uint32(data[xingPos+4 : xingPos+8])
			if flags&0x1 != 0 {
				frames := binary.BigEndian.Uint32(data[xingPos+8 : xingPos+12])
				if frames > 0 {
					return float64(frames) * float64(h.samplesPerFrame) / float64(h.sampleRate)
				}
			}
		}
	}

	// 无 Xing 头：按码率估算（不含标签体积）
	audioSize := int64(st.Size()) - int64(pos)
	return float64(audioSize) * 8 / float64(h.bitrateKbps*1000)
}

type frameHeader struct {
	version         int // 3=MPEG1, 2=MPEG2, 0=MPEG2.5
	channels        int
	sampleRate      int
	bitrateKbps     int
	samplesPerFrame int
}

func parseFrameHeader(b []byte) *frameHeader {
	if b[0] != 0xFF || b[1]&0xE0 != 0xE0 {
		return nil
	}
	verBits := (b[1] >> 3) & 0x3 // 0=2.5, 2=MPEG2, 3=MPEG1
	layerBits := (b[1] >> 1) & 0x3
	if verBits == 1 || layerBits == 0 {
		return nil
	}
	h := &frameHeader{version: int(verBits)}

	brTable := map[int][]int{ // kbps 表按版本与层索引
		3: {0, 32, 64, 96, 128, 160, 192, 224, 256, 288, 320, 352, 384, 416, 448}, // MPEG1 Layer3
		2: {0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160},
	}
	idx := (b[2] >> 4) & 0xF
	if idx == 0 || idx == 15 {
		return nil
	}
	if h.version == 3 {
		h.bitrateKbps = brTable[3][idx]
	} else {
		h.bitrateKbps = brTable[2][idx]
	}

	srTable := map[int][]int{
		3: {44100, 48000, 32000},
		2: {22050, 24000, 16000},
		0: {11025, 12000, 8000},
	}
	srIdx := (b[2] >> 2) & 0x3
	if srIdx == 3 {
		return nil
	}
	h.sampleRate = srTable[h.version][srIdx]

	chMode := (b[3] >> 6) & 0x3
	if chMode == 3 {
		h.channels = 1
	} else {
		h.channels = 2
	}

	switch h.version {
	case 3: // MPEG1
		h.samplesPerFrame = 1152
	default: // MPEG2/2.5 Layer3
		h.samplesPerFrame = 576
	}
	return h
}
