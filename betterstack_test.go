package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestBetterStackLogWriter はBetter Stackへの通常ログと監査ログ送信を検証する。
func TestBetterStackLogWriter(t *testing.T) {
	var gotAuthorization string

	server := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		gotAuthorization = request.Header.Get("Authorization")
		_, _ = io.Copy(io.Discard, request.Body)
		response.WriteHeader(http.StatusAccepted)
	}))
	defer server.Close()

	t.Setenv("BETTERSTACK_SOURCE_TOKEN", "test-source-token")
	t.Setenv("BETTERSTACK_LOGS_ENDPOINT", server.URL)

	writer, err := newBetterStackLogWriterFromEnv()
	if err != nil {
		t.Fatalf("newBetterStackLogWriterFromEnv: %v", err)
	}
	if writer == nil {
		t.Fatal("writer is nil")
	}

	data := []byte("2026-12-12 11:25:33 test log\n")
	if n, err := writer.Write(data); err != nil {
		t.Fatalf("Write: %v", err)
	} else if n != len(data) {
		t.Fatalf("Write n = %d, want %d", n, len(data))
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	if gotAuthorization != "Bearer test-source-token" {
		t.Errorf("Authorization = %q, want %q", gotAuthorization, "Bearer test-source-token")
	}
}

// TestBetterStackLogWriterDisabledWithoutToken はトークン未設定時の送信無効化を検証する。
func TestBetterStackLogWriterDisabledWithoutToken(t *testing.T) {
	t.Setenv("BETTERSTACK_SOURCE_TOKEN", "")
	t.Setenv("BETTERSTACK_LOGS_ENDPOINT", "")

	writer, err := newBetterStackLogWriterFromEnv()
	if err != nil {
		t.Fatalf("newBetterStackLogWriterFromEnv: %v", err)
	}
	if writer != nil {
		t.Fatal("writer is non-nil without a source token")
	}
}
