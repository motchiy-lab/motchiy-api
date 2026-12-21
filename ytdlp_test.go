package main

import (
	"context"
	"net/url"
	"slices"
	"testing"
)

// TestYtdlpCommandCookieSource はCookie取得元の優先順位を検証する。
func TestYtdlpCommandCookieSource(t *testing.T) {
	tests := []struct {
		name          string
		browser       string
		wantArg       string
		wantAbsentArg string
	}{
		{
			name:          "cookies file by default",
			wantArg:       "--cookies",
			wantAbsentArg: "--cookies-from-browser",
		},
		{
			name:          "browser cookies when configured",
			browser:       "chrome",
			wantArg:       "--cookies-from-browser",
			wantAbsentArg: "--cookies",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv("YTDLP_COOKIES_FROM_BROWSER", test.browser)
			args := newYtdlpCommand("test").SetExecutable("yt-dlp").BuildCommand(context.Background()).Args
			if !slices.Contains(args, test.wantArg) {
				t.Errorf("command args %q do not contain %q", args, test.wantArg)
			}
			if slices.Contains(args, test.wantAbsentArg) {
				t.Errorf("command args %q unexpectedly contain %q", args, test.wantAbsentArg)
			}
		})
	}
}

// TestYtdlpBunDownloadURL は各OS・アーキテクチャのBun配布URLを検証する。
func TestYtdlpBunDownloadURL(t *testing.T) {
	tests := []struct {
		name string
		os   string
		arch string
		musl bool
		want string
	}{
		{
			name: "windows amd64",
			os:   "windows",
			arch: "amd64",
			want: "https://github.com/oven-sh/bun/releases/download/bun-v1.3.14/bun-windows-x64.zip",
		},
		{
			name: "linux amd64 musl",
			os:   "linux",
			arch: "amd64",
			musl: true,
			want: "https://github.com/oven-sh/bun/releases/download/bun-v1.3.14/bun-linux-x64-musl.zip",
		},
		{
			name: "darwin arm64",
			os:   "darwin",
			arch: "arm64",
			want: "https://github.com/oven-sh/bun/releases/download/bun-v1.3.14/bun-darwin-aarch64.zip",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := ytdlpBunDownloadURL(test.os, test.arch, test.musl)
			if err != nil {
				t.Fatal(err)
			}
			if got != test.want {
				t.Errorf("ytdlpBunDownloadURL() = %q, want %q", got, test.want)
			}
		})
	}

	if _, err := ytdlpBunDownloadURL("unsupported", "arch", false); err == nil {
		t.Fatal("ytdlpBunDownloadURL() succeeded for unsupported platform")
	}
}

// TestBuildDownloadURL はyt-dlpのダウンロードURLを検証する。
func TestBuildDownloadURL(t *testing.T) {
	const taskID = "e91d5f30-7db4-4c1c-9224-04214781a199"

	rawURL := buildDownloadURL(taskID)
	parsedURL, err := url.Parse(rawURL)
	if err != nil {
		t.Fatalf("url.Parse(%q): %v", rawURL, err)
	}

	if parsedURL.Path != "/ytdlp" {
		t.Errorf("Path = %q, want %q", parsedURL.Path, "/ytdlp")
	}
	if got := parsedURL.Query().Get("id"); got != taskID {
		t.Errorf("query id = %q, want %q", got, taskID)
	}
	if parsedURL.EscapedPath() != "/ytdlp" {
		t.Errorf("EscapedPath() = %q, want %q", parsedURL.EscapedPath(), "/ytdlp")
	}
}

// TestBuildDownloadURLForService はサービス別のダウンロードURLを検証する。
func TestBuildDownloadURLForService(t *testing.T) {
	const taskID = "e91d5f30-7db4-4c1c-9224-04214781a199"

	parsedURL, err := url.Parse(buildDownloadURLForService(taskID, "gallery-dl"))
	if err != nil {
		t.Fatalf("url.Parse: %v", err)
	}
	if parsedURL.Path != "/gallery-dl" {
		t.Errorf("Path = %q, want %q", parsedURL.Path, "/gallery-dl")
	}
	if got := parsedURL.Query().Get("id"); got != taskID {
		t.Errorf("query id = %q, want %q", got, taskID)
	}
}

// TestHasAudioStream はffprobe出力から音声ストリームの有無を判定する。
func TestHasAudioStream(t *testing.T) {
	tests := []struct {
		name   string
		output string
		want   bool
	}{
		{name: "audio stream", output: "audio\n", want: true},
		{name: "no audio stream", output: "", want: false},
		{name: "whitespace only", output: " \n\t", want: false},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := hasAudioStream(test.output); got != test.want {
				t.Errorf("hasAudioStream(%q) = %t, want %t", test.output, got, test.want)
			}
		})
	}
}
