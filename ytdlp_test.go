package main

import (
	"net/url"
	"testing"
)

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
