package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestBetterStackLogWriter(t *testing.T) {
	var gotAuthorization string
	var gotPayload map[string]any

	server := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		gotAuthorization = request.Header.Get("Authorization")
		if err := json.NewDecoder(request.Body).Decode(&gotPayload); err != nil {
			t.Errorf("decode request: %v", err)
		}
		response.WriteHeader(http.StatusAccepted)
	}))
	defer server.Close()

	writer := &betterStackLogWriter{
		endpoint:    server.URL,
		sourceToken: "test-source-token",
		hostname:    "test-host",
		client:      server.Client(),
	}

	data := []byte("2026-12-12 11:25:33 test log\n")
	if n, err := writer.Write(data); err != nil {
		t.Fatalf("Write: %v", err)
	} else if n != len(data) {
		t.Fatalf("Write n = %d, want %d", n, len(data))
	}

	if gotAuthorization != "Bearer test-source-token" {
		t.Errorf("Authorization = %q, want %q", gotAuthorization, "Bearer test-source-token")
	}
	if gotPayload["message"] != "2026-12-12 11:25:33 test log" {
		t.Errorf("message = %v", gotPayload["message"])
	}
	if gotPayload["host"] != "test-host" {
		t.Errorf("host = %v", gotPayload["host"])
	}
	if gotPayload["service"] != "motchiy-api" {
		t.Errorf("service = %v", gotPayload["service"])
	}
}

func TestBetterStackLogWriterHTTPError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		response.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()

	writer := &betterStackLogWriter{
		endpoint:    server.URL,
		sourceToken: "invalid-token",
		hostname:    "test-host",
		client:      server.Client(),
	}

	if _, err := writer.Write([]byte("test log\n")); err == nil {
		t.Fatal("Write returned nil error for HTTP 401")
	}
}
