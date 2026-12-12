package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

const defaultBetterStackLogsEndpoint = "https://in.logs.betterstack.com"

type betterStackLogWriter struct {
	endpoint    string
	sourceToken string
	hostname    string
	client      *http.Client
}

func newBetterStackLogWriterFromEnv() (*betterStackLogWriter, error) {
	sourceToken := strings.TrimSpace(os.Getenv("BETTERSTACK_SOURCE_TOKEN"))
	if sourceToken == "" {
		return nil, nil
	}

	endpoint := strings.TrimRight(strings.TrimSpace(os.Getenv("BETTERSTACK_LOGS_ENDPOINT")), "/")
	if endpoint == "" {
		endpoint = defaultBetterStackLogsEndpoint
	}

	hostname, err := os.Hostname()
	if err != nil {
		hostname = ""
	}

	return &betterStackLogWriter{
		endpoint:    endpoint,
		sourceToken: sourceToken,
		hostname:    hostname,
		client: &http.Client{
			Timeout: 5 * time.Second,
		},
	}, nil
}

func (writer *betterStackLogWriter) Write(data []byte) (int, error) {
	lines := bytes.Split(data, []byte{'\n'})
	for _, line := range lines {
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		if err := writer.writeMessage(string(line), nil); err != nil {
			return 0, err
		}
	}
	return len(data), nil
}

func (writer *betterStackLogWriter) writeJSON(data []byte) error {
	var payload map[string]any
	if err := json.Unmarshal(data, &payload); err != nil {
		return fmt.Errorf("encode Better Stack audit payload: %w", err)
	}
	return writer.writeMessage("", payload)
}

func (writer *betterStackLogWriter) writeMessage(message string, fields map[string]any) error {
	payload := make(map[string]any)
	for key, value := range fields {
		payload[key] = value
	}
	if message != "" {
		payload["message"] = message
	}
	payload["host"] = writer.hostname
	payload["service"] = "motchiy-api"
	payload["dt"] = time.Now().UTC().Format(time.RFC3339Nano)

	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("encode Better Stack log payload: %w", err)
	}

	request, err := http.NewRequest(http.MethodPost, writer.endpoint, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("create Better Stack log request: %w", err)
	}
	request.Header.Set("Authorization", "Bearer "+writer.sourceToken)
	request.Header.Set("Content-Type", "application/json")

	response, err := writer.client.Do(request)
	if err != nil {
		return fmt.Errorf("send Better Stack log: %w", err)
	}
	defer response.Body.Close()
	_, _ = io.Copy(io.Discard, response.Body)

	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return fmt.Errorf("send Better Stack log: unexpected HTTP status %d", response.StatusCode)
	}
	return nil
}
