package api

import (
	"net/url"
	"strings"
	"testing"
)

func TestIsMusicAudioURL(t *testing.T) {
	cases := []struct {
		raw  string
		want bool
	}{
		{"https://m801.music.126.net/2026/a.mp3", true},
		{"http://m701.music.126.net/a.mp3", true},
		{"https://music.126.net/a.mp3", true},
		{"https://music.163.com/song/media/outer/url?id=1.mp3", true},
		{"https://music.163.com/song?id=1", false},
		{"https://music.163.com/404", false},
		{"https://v9-default.365yg.com/abc/video/tos/x/", true},
		{"https://v11-default.365yg.com/abc/", true},
		{"https://365yg.com.evil.example/a", false},
		{"https://evil365yg.com/a", false},
		{"https://evil.example/a.mp3", false},
		{"https://music.126.net.evil.example/a.mp3", false},
		{"https://evilmusic.126.net/a.mp3", false},
		{"http://127.0.0.1/a.mp3", false},
		{"http://music.126.net@127.0.0.1/a.mp3", false},
		{"ftp://m801.music.126.net/a.mp3", false},
	}
	for _, tc := range cases {
		u, err := url.Parse(tc.raw)
		if err != nil {
			t.Fatalf("parse %q: %v", tc.raw, err)
		}
		if got := isMusicAudioURL(u); got != tc.want {
			t.Errorf("isMusicAudioURL(%q) = %v, want %v", tc.raw, got, tc.want)
		}
	}
}

func TestMusicDownloadName(t *testing.T) {
	cases := []struct {
		name string
		path string
		ct   string
		want string
	}{
		{"若把你 - Kirsty刘瑾睿", "/a.mp3", "audio/mpeg; charset=UTF-8", ".mp3"},
		{"", "/music/file.flac", "audio/flac", "file.flac"},
		{"", "/song/media/outer/url", "audio/mpeg", "url.mp3"},
		{"a/b:c", "/x", "audio/mp4", ".m4a"},
	}
	for _, tc := range cases {
		u, _ := url.Parse("https://m801.music.126.net" + tc.path)
		got := musicDownloadName(tc.name, u, tc.ct)
		if !strings.HasSuffix(got, tc.want) {
			t.Errorf("musicDownloadName(%q, %q, %q) = %q, want suffix %q", tc.name, tc.path, tc.ct, got, tc.want)
		}
		if strings.ContainsAny(got, `/\:`) {
			t.Errorf("musicDownloadName(%q, %q, %q) = %q, contains path separator", tc.name, tc.path, tc.ct, got)
		}
	}
}
