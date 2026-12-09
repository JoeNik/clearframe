package tts

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// 参考音频统一规格：24kHz 单声道 16-bit PCM WAV。
// MiMo 与 FishAudio 对「数秒清晰人声」的复刻效果最好：
// 统一格式可以排除 24-bit/浮点/多声道/高采样率 WAV 以及伪装成 mp3 的 AAC/MP4 导致的音色失真。
const (
	SampleRate    = 24000
	MaxSampleSec  = 30
	minSampleSec  = 1.0
	silenceThresh = 0.004
)

// ErrFFmpegMissing 服务端没有可用的 ffmpeg
var ErrFFmpegMissing = errors.New("服务器未安装 ffmpeg，暂无法转换该音视频格式，请上传 WAV / MP3")

// FFmpegBin 返回 ffmpeg 可执行文件路径（可用环境变量 FFMPEG_BIN 覆盖）
func FFmpegBin() string {
	if p := strings.TrimSpace(os.Getenv("FFMPEG_BIN")); p != "" {
		return p
	}
	return "ffmpeg"
}

func ffmpegAvailable() bool {
	_, err := exec.LookPath(FFmpegBin())
	return err == nil
}

// NormalizeSample 把上传的音频/视频归一化为标准样本。
// mime 由 DetectMime 按文件头识别，不信任扩展名。
// 返回规范化后的数据与 MIME：通常为 audio/wav；
// 无 ffmpeg 时 MP3 原样返回（MiMo 与 FishAudio 都直接支持 mp3）。
func NormalizeSample(ctx context.Context, data []byte, mime string) ([]byte, string, error) {
	if len(data) == 0 {
		return nil, "", errors.New("音频为空")
	}
	switch mime {
	case "audio/wav":
		if wav, err := CanonicalizeWAV(data); err == nil {
			return wav, "audio/wav", nil
		} else if !ffmpegAvailable() {
			return nil, "", fmt.Errorf("WAV 解析失败（%v）。请换一段标准 PCM WAV，或在服务器安装 ffmpeg 后重试", err)
		}
		// 异常 WAV（非常规块结构/编码）交给 ffmpeg 兜底
		out, err := convertWithFFmpeg(ctx, data, ".wav")
		if err != nil {
			return nil, "", err
		}
		wav, err := CanonicalizeWAV(out)
		if err != nil {
			return nil, "", err
		}
		return wav, "audio/wav", nil
	case "audio/mpeg":
		if ffmpegAvailable() {
			out, cerr := convertWithFFmpeg(ctx, data, ".mp3")
			if cerr == nil {
				wav, werr := CanonicalizeWAV(out)
				if werr != nil {
					return nil, "", werr
				}
				return wav, "audio/wav", nil
			}
		}
		// MiMo / FishAudio 均直接支持 mp3，无法转码时按原样使用
		return data, "audio/mpeg", nil
	default:
		if !ffmpegAvailable() {
			return nil, "", ErrFFmpegMissing
		}
		out, err := convertWithFFmpeg(ctx, data, extForMedia(mime))
		if err != nil {
			return nil, "", err
		}
		wav, err := CanonicalizeWAV(out)
		if err != nil {
			return nil, "", err
		}
		return wav, "audio/wav", nil
	}
}

// convertWithFFmpeg 用 ffmpeg 抽取第一条音轨并转为 24kHz 单声道 PCM16 WAV（最长 30 秒）
func convertWithFFmpeg(ctx context.Context, data []byte, ext string) ([]byte, error) {
	bin := FFmpegBin()
	if _, err := exec.LookPath(bin); err != nil {
		return nil, ErrFFmpegMissing
	}
	dir, err := os.MkdirTemp("", "cf-tts-")
	if err != nil {
		return nil, errors.New("创建临时目录失败")
	}
	defer os.RemoveAll(dir)

	in := filepath.Join(dir, "in"+ext)
	out := filepath.Join(dir, "out.wav")
	if err := os.WriteFile(in, data, 0o600); err != nil {
		return nil, errors.New("写入临时文件失败")
	}

	cctx, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()
	cmd := exec.CommandContext(cctx, bin,
		"-hide_banner", "-loglevel", "error", "-y",
		"-i", in,
		"-vn", "-ac", "1", "-ar", strconv.Itoa(SampleRate),
		"-t", strconv.Itoa(MaxSampleSec),
		"-c:a", "pcm_s16le", "-f", "wav", out)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		if len([]rune(msg)) > 240 {
			msg = string([]rune(msg)[:240])
		}
		return nil, fmt.Errorf("音视频转码失败：%s", msg)
	}
	res, err := os.ReadFile(out)
	if err != nil || len(res) < 44 {
		return nil, errors.New("转码后没有可用音频，请确认文件包含人声")
	}
	return res, nil
}

func extForMedia(mime string) string {
	switch {
	case strings.Contains(mime, "mpeg"):
		return ".mp3"
	case strings.Contains(mime, "mp4"):
		return ".mp4"
	case strings.Contains(mime, "quicktime"):
		return ".mov"
	case strings.Contains(mime, "webm"):
		return ".webm"
	case strings.Contains(mime, "matroska"):
		return ".mkv"
	case strings.Contains(mime, "msvideo"), strings.Contains(mime, "avi"):
		return ".avi"
	case strings.Contains(mime, "flv"):
		return ".flv"
	case strings.Contains(mime, "aac"):
		return ".aac"
	case strings.Contains(mime, "flac"):
		return ".flac"
	case strings.Contains(mime, "ogg"):
		return ".ogg"
	case strings.Contains(mime, "asf"), strings.Contains(mime, "wma"):
		return ".wma"
	case strings.Contains(mime, "wav"):
		return ".wav"
	default:
		return ".bin"
	}
}

// ---------- WAV 解析 / 归一化 ----------

type wavInfo struct {
	formatTag  uint16
	channels   int
	sampleRate int
	bits       int
	data       []byte
}

// CanonicalizeWAV 把 WAV 转为 24kHz 单声道 16-bit，去首尾静音并截到 30 秒。
func CanonicalizeWAV(raw []byte) ([]byte, error) {
	info, err := parseWAV(raw)
	if err != nil {
		return nil, err
	}
	if info.sampleRate < 4000 || info.sampleRate > 384000 {
		return nil, fmt.Errorf("采样率 %dHz 不在支持范围", info.sampleRate)
	}
	mono, err := decodeWAVMono(info)
	if err != nil {
		return nil, err
	}
	mono = trimSilence(mono, info.sampleRate)
	if len(mono) == 0 {
		return nil, errors.New("样本几乎全是静音，请换一段清晰人声")
	}
	if dur := float64(len(mono)) / float64(info.sampleRate); dur < minSampleSec {
		return nil, fmt.Errorf("有效人声只有 %.1f 秒，请上传 1 秒以上的样本（建议 10 秒以上）", dur)
	}
	if info.sampleRate != SampleRate {
		mono = resample(mono, info.sampleRate, SampleRate)
	}
	if max := MaxSampleSec * SampleRate; len(mono) > max {
		mono = mono[:max]
	}
	return encodePCM16Wav(mono, SampleRate), nil
}

// WAVDurationMs 解析 WAV 时长（毫秒）
func WAVDurationMs(b []byte) int {
	info, err := parseWAV(b)
	if err != nil || info.sampleRate <= 0 {
		return 0
	}
	block := info.channels * info.bits / 8
	if block <= 0 {
		return 0
	}
	frames := len(info.data) / block
	return int(int64(frames) * 1000 / int64(info.sampleRate))
}

// WAVSampleRate 返回 WAV 的采样率；解析失败时返回 0。
func WAVSampleRate(b []byte) int {
	info, err := parseWAV(b)
	if err != nil {
		return 0
	}
	return info.sampleRate
}

func parseWAV(b []byte) (*wavInfo, error) {
	if len(b) < 44 || string(b[0:4]) != "RIFF" || string(b[8:12]) != "WAVE" {
		return nil, errors.New("不是有效的 WAV 文件")
	}
	pos := 12
	var fmtChunk, dataChunk []byte
	for pos+8 <= len(b) {
		id := string(b[pos : pos+4])
		size := int(binary.LittleEndian.Uint32(b[pos+4 : pos+8]))
		if size < 0 || pos+8+size > len(b) {
			size = len(b) - pos - 8
		}
		body := b[pos+8 : pos+8+size]
		switch id {
		case "fmt ":
			fmtChunk = body
		case "data":
			dataChunk = body
		}
		pos += 8 + size + (size & 1)
	}
	if len(fmtChunk) < 16 {
		return nil, errors.New("WAV 缺少 fmt 块")
	}
	info := &wavInfo{
		formatTag:  binary.LittleEndian.Uint16(fmtChunk[0:2]),
		channels:   int(binary.LittleEndian.Uint16(fmtChunk[2:4])),
		sampleRate: int(binary.LittleEndian.Uint32(fmtChunk[4:8])),
		bits:       int(binary.LittleEndian.Uint16(fmtChunk[14:16])),
	}
	// WAVE_FORMAT_EXTENSIBLE：真实编码在 SubFormat GUID 的前两个字节
	if info.formatTag == 0xFFFE && len(fmtChunk) >= 40 {
		info.formatTag = binary.LittleEndian.Uint16(fmtChunk[24:26])
	}
	if info.channels <= 0 || info.channels > 8 {
		return nil, errors.New("WAV 声道数异常")
	}
	if info.bits != 8 && info.bits != 16 && info.bits != 24 && info.bits != 32 && info.bits != 64 {
		return nil, fmt.Errorf("不支持 %d-bit WAV", info.bits)
	}
	if info.formatTag != 1 && info.formatTag != 3 {
		return nil, fmt.Errorf("不支持 WAV 编码格式 %d", info.formatTag)
	}
	if len(dataChunk) == 0 {
		return nil, errors.New("WAV 没有音频数据")
	}
	info.data = dataChunk
	return info, nil
}

func decodeWAVMono(info *wavInfo) ([]float32, error) {
	bytesPer := info.bits / 8
	block := bytesPer * info.channels
	if block <= 0 {
		return nil, errors.New("WAV 参数异常")
	}
	frames := len(info.data) / block
	out := make([]float32, frames)
	for i := 0; i < frames; i++ {
		base := i * block
		var sum float64
		for c := 0; c < info.channels; c++ {
			off := base + c*bytesPer
			var v float64
			switch {
			case info.formatTag == 3 && info.bits == 32:
				v = float64(math.Float32frombits(binary.LittleEndian.Uint32(info.data[off : off+4])))
			case info.formatTag == 3 && info.bits == 64:
				v = math.Float64frombits(binary.LittleEndian.Uint64(info.data[off : off+8]))
			case info.formatTag == 1 && info.bits == 8:
				v = (float64(info.data[off]) - 128) / 120
			case info.formatTag == 1 && info.bits == 16:
				v = float64(int16(binary.LittleEndian.Uint16(info.data[off:off+2]))) / 32768
			case info.formatTag == 1 && info.bits == 24:
				u := uint32(info.data[off]) | uint32(info.data[off+1])<<8 | uint32(info.data[off+2])<<16
				if u&0x800000 != 0 {
					u |= 0xFF000000
				}
				v = float64(int32(u)) / 8388608
			case info.formatTag == 1 && info.bits == 32:
				v = float64(int32(binary.LittleEndian.Uint32(info.data[off:off+4]))) / 2147483648
			}
			sum += v
		}
		out[i] = float32(sum / float64(info.channels))
	}
	return out, nil
}

// trimSilence 去掉首尾静音，保留 0.2 秒缓冲，避免把起音和尾音切掉。
func trimSilence(s []float32, rate int) []float32 {
	start := 0
	for start < len(s) && math.Abs(float64(s[start])) < silenceThresh {
		start++
	}
	end := len(s) - 1
	for end > start && math.Abs(float64(s[end])) < silenceThresh {
		end--
	}
	if start > end {
		return nil
	}
	pad := rate / 5
	start -= pad
	if start < 0 {
		start = 0
	}
	end += pad
	if end >= len(s) {
		end = len(s) - 1
	}
	return s[start : end+1]
}

// resample 线性插值/窗口平均重采样；参考音频对精度要求不高，胜在稳定无依赖。
func resample(s []float32, inRate, outRate int) []float32 {
	if inRate == outRate || len(s) == 0 {
		return s
	}
	ratio := float64(inRate) / float64(outRate)
	n := int(float64(len(s)) / ratio)
	if n <= 0 {
		return s
	}
	out := make([]float32, n)
	if inRate > outRate {
		for i := 0; i < n; i++ {
			a := int(float64(i) * ratio)
			b := int(float64(i+1) * ratio)
			if b <= a {
				b = a + 1
			}
			if b > len(s) {
				b = len(s)
			}
			if a >= len(s) {
				a = len(s) - 1
			}
			var sum float32
			for j := a; j < b; j++ {
				sum += s[j]
			}
			out[i] = sum / float32(b-a)
		}
		return out
	}
	for i := 0; i < n; i++ {
		t := float64(i) * ratio
		j := int(t)
		f := float32(t - float64(j))
		v1 := s[j]
		v2 := v1
		if j+1 < len(s) {
			v2 = s[j+1]
		}
		out[i] = v1*(1-f) + v2*f
	}
	return out
}

func encodePCM16Wav(s []float32, rate int) []byte {
	buf := make([]byte, 44+len(s)*2)
	copy(buf[0:4], "RIFF")
	binary.LittleEndian.PutUint32(buf[4:8], uint32(len(buf)-8))
	copy(buf[8:12], "WAVE")
	copy(buf[12:16], "fmt ")
	binary.LittleEndian.PutUint32(buf[16:20], 16)
	binary.LittleEndian.PutUint16(buf[20:22], 1) // PCM
	binary.LittleEndian.PutUint16(buf[22:24], 1) // mono
	binary.LittleEndian.PutUint32(buf[24:28], uint32(rate))
	binary.LittleEndian.PutUint32(buf[28:32], uint32(rate*2))
	binary.LittleEndian.PutUint16(buf[32:34], 2)
	binary.LittleEndian.PutUint16(buf[34:36], 16)
	copy(buf[36:40], "data")
	binary.LittleEndian.PutUint32(buf[40:44], uint32(len(s)*2))
	for i, v := range s {
		if v > 1 {
			v = 1
		} else if v < -1 {
			v = -1
		}
		var n int16
		if v < 0 {
			n = int16(v * 32768)
		} else {
			n = int16(v * 32767)
		}
		binary.LittleEndian.PutUint16(buf[44+i*2:], uint16(n))
	}
	return buf
}

// PCM16WAV 把上游返回的裸 PCM（单声道、16-bit、小端）包装成标准 WAV。
// FishAudio 的文字设计接口直接返回 PCM；浏览器与后续克隆模型都需要完整 WAV。
func PCM16WAV(raw []byte, sampleRate int) []byte {
	if sampleRate <= 0 {
		sampleRate = 44100
	}
	if len(raw)%2 != 0 {
		raw = raw[:len(raw)-1]
	}
	buf := make([]byte, 44+len(raw))
	copy(buf[0:4], "RIFF")
	binary.LittleEndian.PutUint32(buf[4:8], uint32(len(buf)-8))
	copy(buf[8:12], "WAVE")
	copy(buf[12:16], "fmt ")
	binary.LittleEndian.PutUint32(buf[16:20], 16)
	binary.LittleEndian.PutUint16(buf[20:22], 1) // PCM
	binary.LittleEndian.PutUint16(buf[22:24], 1) // mono
	binary.LittleEndian.PutUint32(buf[24:28], uint32(sampleRate))
	binary.LittleEndian.PutUint32(buf[28:32], uint32(sampleRate*2))
	binary.LittleEndian.PutUint16(buf[32:34], 2)
	binary.LittleEndian.PutUint16(buf[34:36], 16)
	copy(buf[36:40], "data")
	binary.LittleEndian.PutUint32(buf[40:44], uint32(len(raw)))
	copy(buf[44:], raw)
	return buf
}

// ---------- 文件头识别 ----------

// DetectMime 依据文件头判断媒体类型（不信任扩展名）。
// 视频容器会返回 video/*，由 ffmpeg 抽取音轨。
func DetectMime(b []byte) string {
	if len(b) < 12 {
		return ""
	}
	// RIFF 家族：WAV / AVI
	if string(b[0:4]) == "RIFF" {
		switch string(b[8:12]) {
		case "WAVE":
			return "audio/wav"
		case "AVI ":
			return "video/x-msvideo"
		}
	}
	if string(b[0:3]) == "ID3" {
		return "audio/mpeg"
	}
	if string(b[4:8]) == "ftyp" {
		brand := string(b[8:12])
		switch brand {
		case "qt  ":
			return "video/quicktime"
		case "M4A ", "M4B ", "M4P ", "M4R ", "F4A ":
			return "audio/mp4"
		}
		return "video/mp4"
	}
	if b[0] == 0x1A && b[1] == 0x45 && b[2] == 0xDF && b[3] == 0xA3 {
		// EBML：优先按 WebM 识别扩展名，内容均由 ffmpeg 处理
		if bytes.Contains(b[:minInt(len(b), 4096)], []byte("webm")) {
			return "video/webm"
		}
		return "video/x-matroska"
	}
	if string(b[0:4]) == "OggS" {
		return "audio/ogg"
	}
	if string(b[0:4]) == "fLaC" {
		return "audio/flac"
	}
	if string(b[0:3]) == "FLV" {
		return "video/x-flv"
	}
	if b[0] == 0x30 && b[1] == 0x26 && b[2] == 0xB2 && b[3] == 0x75 {
		return "video/x-ms-asf"
	}
	// AAC ADTS：同步字 0xFFF?（与 MP3 的 0xFFE? 区分）
	if b[0] == 0xFF && (b[1]&0xF6) == 0xF0 {
		return "audio/aac"
	}
	if b[0] == 0xFF && (b[1]&0xE0) == 0xE0 {
		return "audio/mpeg"
	}
	return ""
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
