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

// makeWavChannels 生成多声道测试 WAV：每个声道独立振幅与频率（振幅为负表示反相）。
func makeWavChannels(rate int, amps, freqs []float64, seconds float64) []byte {
	channels := len(amps)
	frames := int(float64(rate) * seconds)
	data := make([]byte, frames*channels*2)
	for i := 0; i < frames; i++ {
		for c := 0; c < channels; c++ {
			v := amps[c] * math.Sin(2*math.Pi*freqs[c]*float64(i)/float64(rate))
			binary.LittleEndian.PutUint16(data[(i*channels+c)*2:], uint16(int16(v*32767)))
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

// pcm16RMS 只统计中间段，避开首尾淡入淡出。
func pcm16RMS(data []byte) float64 {
	n := len(data) / 2
	if n < 4 {
		return 0
	}
	start, end := n/4, n-n/4
	var sum float64
	for i := start; i < end; i++ {
		v := float64(int16(binary.LittleEndian.Uint16(data[i*2:]))) / 32768
		sum += v * v
	}
	return math.Sqrt(sum / float64(end-start))
}

func TestCanonicalizeWAVPhaseInvertedStereo(t *testing.T) {
	// 左右声道反相。若简单相加会得到静音，克隆样本就废了。
	raw := makeWavChannels(48000, []float64{0.3, -0.3}, []float64{440, 440}, 2.0)
	out, err := CanonicalizeWAV(raw)
	if err != nil {
		t.Fatalf("canonicalize phase-inverted stereo: %v", err)
	}
	info, err := parseWAV(out)
	if err != nil {
		t.Fatalf("parse output: %v", err)
	}
	if rms := pcm16RMS(info.data); rms < 0.1 {
		t.Fatalf("phase-inverted sample lost its voice, rms=%.3f", rms)
	}
}

func TestCanonicalizeWAVPrefersVoiceChannel(t *testing.T) {
	// 左声道是很响的低频轰鸣，右声道是较轻的人声频段信号。选错声道会留下轰鸣。
	raw := makeWavChannels(48000, []float64{1.0, 0.25}, []float64{20, 1000}, 2.0)
	out, err := CanonicalizeWAV(raw)
	if err != nil {
		t.Fatalf("canonicalize stereo: %v", err)
	}
	info, err := parseWAV(out)
	if err != nil {
		t.Fatalf("parse output: %v", err)
	}
	if rms := pcm16RMS(info.data); rms > 0.35 {
		t.Fatalf("picked the rumble channel, rms=%.3f (voice channel should be ~0.18)", rms)
	}
}

func TestResampleRemovesAliasing(t *testing.T) {
	const inRate, outRate = 48000, 24000
	s := make([]float32, inRate)
	for i := range s {
		s[i] = 0.5 * float32(math.Sin(2*math.Pi*20000*float64(i)/float64(inRate)))
	}
	out := resample(s, inRate, outRate)
	start, end := len(out)/10, len(out)-len(out)/10
	var sum float64
	for i := start; i < end; i++ {
		sum += float64(out[i]) * float64(out[i])
	}
	rms := math.Sqrt(sum / float64(end-start))
	if rms > 0.1 {
		t.Fatalf("20kHz tone aliased into audible band, rms=%.3f", rms)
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
