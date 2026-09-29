package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestYtdlpCORS(t *testing.T) {
	router, err := newRouter(&application{
		config: Config{CORSAllowedOrigin: "https://app.example.com"},
	})
	if err != nil {
		t.Fatalf("newRouter() error = %v", err)
	}

	t.Run("allows configured origin preflight", func(t *testing.T) {
		request := httptest.NewRequest(http.MethodOptions, "/ytdlp/request", nil)
		request.Header.Set("Origin", "https://app.example.com")
		request.Header.Set("Access-Control-Request-Method", http.MethodPost)
		request.Header.Set("Access-Control-Request-Headers", "content-type")
		response := httptest.NewRecorder()

		router.ServeHTTP(response, request)

		if response.Code != http.StatusNoContent {
			t.Fatalf("status = %d, want %d", response.Code, http.StatusNoContent)
		}
		if got := response.Header().Get("Access-Control-Allow-Origin"); got != "https://app.example.com" {
			t.Errorf("Access-Control-Allow-Origin = %q", got)
		}
		if got := response.Header().Get("Access-Control-Allow-Methods"); got != "GET, POST, OPTIONS" {
			t.Errorf("Access-Control-Allow-Methods = %q", got)
		}
		if got := response.Header().Get("Access-Control-Allow-Headers"); got != "Content-Type" {
			t.Errorf("Access-Control-Allow-Headers = %q", got)
		}
	})

	t.Run("rejects other origin preflight", func(t *testing.T) {
		request := httptest.NewRequest(http.MethodOptions, "/ytdlp/request", nil)
		request.Header.Set("Origin", "https://other.example.com")
		request.Header.Set("Access-Control-Request-Method", http.MethodPost)
		response := httptest.NewRecorder()

		router.ServeHTTP(response, request)

		if response.Code != http.StatusForbidden {
			t.Fatalf("status = %d, want %d", response.Code, http.StatusForbidden)
		}
		if got := response.Header().Get("Access-Control-Allow-Origin"); got != "" {
			t.Errorf("Access-Control-Allow-Origin = %q, want empty", got)
		}
	})

	t.Run("adds CORS header to ytdlp response only", func(t *testing.T) {
		request := httptest.NewRequest(http.MethodGet, "/ytdlp/tasks/missing", nil)
		request.Header.Set("Origin", "https://app.example.com")
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)

		if got := response.Header().Get("Access-Control-Allow-Origin"); got != "https://app.example.com" {
			t.Errorf("ytdlp Access-Control-Allow-Origin = %q", got)
		}

		request = httptest.NewRequest(http.MethodGet, "/hello", nil)
		request.Header.Set("Origin", "https://app.example.com")
		response = httptest.NewRecorder()
		router.ServeHTTP(response, request)
		if got := response.Header().Get("Access-Control-Allow-Origin"); got != "" {
			t.Errorf("/hello Access-Control-Allow-Origin = %q, want empty", got)
		}
	})
}

func TestNormalizeCORSOrigin(t *testing.T) {
	tests := []struct {
		name    string
		origin  string
		want    string
		wantErr bool
	}{
		{name: "empty disables CORS"},
		{name: "trims whitespace and trailing slash", origin: " https://App.Example.com/ ", want: "https://app.example.com"},
		{name: "rejects path", origin: "https://app.example.com/path", wantErr: true},
		{name: "rejects non-http scheme", origin: "file://app.example.com", wantErr: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := normalizeCORSOrigin(test.origin)
			if (err != nil) != test.wantErr {
				t.Fatalf("normalizeCORSOrigin() error = %v, wantErr %v", err, test.wantErr)
			}
			if got != test.want {
				t.Errorf("normalizeCORSOrigin() = %q, want %q", got, test.want)
			}
		})
	}
}
