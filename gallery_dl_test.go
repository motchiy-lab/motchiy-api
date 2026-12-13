package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestGalleryDLRequestEndpoint(t *testing.T) {
	originalDownloadDir := download_dir
	download_dir = t.TempDir()
	t.Cleanup(func() {
		download_dir = originalDownloadDir
	})

	argsReceived := make(chan []string, 1)
	originalCommand := executeGalleryDLCommand
	executeGalleryDLCommand = func(_ context.Context, args ...string) ([]byte, error) {
		argsReceived <- append([]string(nil), args...)

		destination := ""
		for i := 0; i < len(args)-1; i++ {
			if args[i] == "--directory" {
				destination = args[i+1]
				break
			}
		}
		if destination == "" {
			return nil, fmt.Errorf("missing --destination")
		}
		if err := os.WriteFile(filepath.Join(destination, "downloaded-image.jpg"), []byte("test image"), 0600); err != nil {
			return nil, err
		}
		return nil, nil
	}
	t.Cleanup(func() {
		executeGalleryDLCommand = originalCommand
	})

	router, err := newRouter(&application{config: Config{
		TaskCleanupAfterSeconds: 30,
		VideoFormats:            []string{"mp4"},
	}})
	if err != nil {
		t.Fatalf("newRouter: %v", err)
	}

	invalidRequest := httptest.NewRecorder()
	invalidHTTPReq := httptest.NewRequest(http.MethodPost, "/gallery-dl/request", strings.NewReader(`{"fileFormat":"mp4"}`))
	invalidHTTPReq.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(invalidRequest, invalidHTTPReq)
	if invalidRequest.Code != http.StatusBadRequest {
		t.Fatalf("invalid request status = %d, want %d", invalidRequest.Code, http.StatusBadRequest)
	}

	response := httptest.NewRecorder()
	validHTTPReq := httptest.NewRequest(
		http.MethodPost,
		"/gallery-dl/request",
		strings.NewReader(`{"url":"https://example.com/gallery/1","fileFormat":"mp4"}`),
	)
	validHTTPReq.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(response, validHTTPReq)
	if response.Code != http.StatusAccepted {
		t.Fatalf("request status = %d, want %d: %s", response.Code, http.StatusAccepted, response.Body.String())
	}

	var accepted struct {
		TaskID string `json:"task_id"`
		Status string `json:"status"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &accepted); err != nil {
		t.Fatalf("decode accepted response: %v", err)
	}
	if accepted.TaskID == "" || accepted.Status != "started" {
		t.Fatalf("accepted response = %+v, want task ID and started status", accepted)
	}

	select {
	case args := <-argsReceived:
		if got, want := args[len(args)-1], "https://example.com/gallery/1"; got != want {
			t.Errorf("gallery-dl URL = %q, want %q", got, want)
		}
		if !containsArgument(args, "--directory") {
			t.Errorf("gallery-dl arguments = %q, expected an exact output directory", args)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("gallery-dl command was not invoked")
	}

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		taskResponse := httptest.NewRecorder()
		router.ServeHTTP(taskResponse, httptest.NewRequest(http.MethodGet, "/gallery-dl/tasks/"+accepted.TaskID, nil))
		if taskResponse.Code == http.StatusOK {
			var task TaskStatus
			if err := json.Unmarshal(taskResponse.Body.Bytes(), &task); err != nil {
				t.Fatalf("decode task response: %v", err)
			}
			if task.Status != "completed" {
				time.Sleep(10 * time.Millisecond)
				continue
			}
			if got, want := task.DownloadURL, buildDownloadURLForService(accepted.TaskID, "gallery-dl"); got != want {
				t.Errorf("download URL = %q, want %q", got, want)
			}
			tasks.Delete(accepted.TaskID)
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	tasks.Delete(accepted.TaskID)
	t.Fatal("gallery-dl task did not complete")
}

func containsArgument(args []string, want string) bool {
	for _, arg := range args {
		if arg == want {
			return true
		}
	}
	return false
}
