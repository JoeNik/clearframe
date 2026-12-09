package tts

import (
	"encoding/binary"
	"math"
	"testing"
)

// makeWav 生成测试用 PCM16 WAV（可指定声道数、采样率与首尾静音）
func makeWav(rate, channels int, seconds, leadSilence, trailSilence, freq float64) []byte {
	lead := int(float64(rate) * leadSilence)
	trail := int(float64(rate) * trailSilence)
	body := int(float64(rate) * seconds)
	frames := lead + body + trail
	data := make([]byte, frames*channels*2)
	for i := 0; i < frames; i++ {
		var v float64
		if i >= lead && i < lead+body {
			v = 0.3 * math.Sin(2*math.Pi*freq*float64(i-lead)/float64(rate))
		}
		n := int16(v * 32767)
		for c := 0; c < channels; c++ {
			binary.LittleEndian.PutUint16(data[(i*channels+c)*2:], uint16(n))
		}
	}
	buf := make([]byte, 44+len(data))
	copy(buf[0:4], "RIFF")
	binary.LittleEndian.PutUint32(buf[4:8], uint32(len(buf)-8))
	copy(buf[8:12], "WAVE")
	copy(buf[12:16], "fmt ")
	binary.LittleEndian.PutUint32(buf[16:20], 16)
	binary.LittleEndian.PutUint16(buf[20:22], 1)
	binary.LittleEndian.PutUint16(buf[22:24], uint16(channels))
	binary.LittleEndian.PutUint32(buf[24:28], uint32(rate))
	block := channels * 2
	binary.LittleEndian.PutUint32(buf[28:32], uint32(rate*block))
	binary.LittleEndian.PutUint16(buf[32:34], uint16(block))
	binary.LittleEndian.PutUint16(buf[34:36], 16)
	copy(buf[36:40], "data")
	binary.LittleEndian.PutUint32(buf[40:44], uint32(len(data)))
	copy(buf[44:], data)
	return buf
}

func TestCanonicalizeWAV24kMono(t *testing.T) {
	raw := makeWav(48000, 2, 3.0, 0.5, 0.5, 440)
	info, err := parseWAV(raw)
	if err != nil {
		t.Fatalf("parse source: %v", err)
	}
	if info.channels != 2 || info.sampleRate != 48000 {
		t.Fatalf("unexpected source wav: %+v", info)
	}

	out, err := CanonicalizeWAV(raw)
	if err != nil {
		t.Fatalf("canonicalize: %v", err)
	}
	got, err := parseWAV(out)
	if err != nil {
		t.Fatalf("parse output: %v", err)
	}
	if got.channels != 1 || got.sampleRate != SampleRate || got.bits != 16 {
		t.Fatalf("output should be mono 24kHz 16-bit, got channels=%d rate=%d bits=%d",
			got.channels, got.sampleRate, got.bits)
	}
	dur := float64(len(got.data)) / float64(SampleRate*2)
	// 3 秒人声 + 首尾各 0.2 秒保护余量
	if dur < 3.2 || dur > 3.6 {
		t.Fatalf("trimmed duration = %.2fs, want ~3.4s", dur)
	}
}

func TestCanonicalizeWAVRejectsSilence(t *testing.T) {
	raw := makeWav(24000, 1, 2.0, 0, 0, 0) // 全零
	// makeWav 的频率为 0 时 sin 恒为 0，等价纯静音
	if _, err := CanonicalizeWAV(raw); err == nil {
		t.Fatal("all-silence sample should be rejected")
	}
}

func TestDetectMime(t *testing.T) {
	cases := []struct {
		data []byte
		want string
	}{
		{makeWav(24000, 1, 0.1, 0, 0, 440), "audio/wav"},
		{[]byte("ID3\x04\x00\x00\x00\x00\x00\x00\x00\x00"), "audio/mpeg"},
		{[]byte("\x00\x00\x00\x18ftypM4A \x00\x00\x00\x00"), "audio/mp4"},
		{[]byte("\x00\x00\x00\x18ftypmp42\x00\x00\x00\x00"), "video/mp4"},
		{[]byte("\x1aE\xdf\xa3\x81\x01webm\x00\x00\x00\x00"), "video/webm"},
	}
	for _, c := range cases {
		if got := DetectMime(c.data); got != c.want {
			t.Errorf("DetectMime(%q) = %q, want %q", c.data, got, c.want)
		}
	}
}
