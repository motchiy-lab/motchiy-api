package main

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"strings"

	slogbetterstack "github.com/BetterStackHQ/slog-betterstack"
)

const defaultBetterStackLogsEndpoint = "https://in.logs.betterstack.com/"

// betterStackLogWriter はBetter Stackへの構造化ログと監査ログ送信を担当する。
type betterStackLogWriter struct {
	handler *slogbetterstack.BetterstackHandler
	logger  *slog.Logger
}

// newBetterStackLogWriterFromEnv は環境変数からBetter Stackログライターを生成する。
func newBetterStackLogWriterFromEnv() (*betterStackLogWriter, error) {
	sourceToken := strings.TrimSpace(os.Getenv("BETTERSTACK_SOURCE_TOKEN"))
	if sourceToken == "" {
		return nil, nil
	}

	endpoint := strings.TrimRight(strings.TrimSpace(os.Getenv("BETTERSTACK_LOGS_ENDPOINT")), "/")
	if endpoint == "" {
		endpoint = defaultBetterStackLogsEndpoint
	}
	if !strings.HasPrefix(endpoint, "http://") && !strings.HasPrefix(endpoint, "https://") {
		endpoint = "https://" + endpoint
	}
	endpoint += "/"

	handler := slogbetterstack.Option{
		Token:    sourceToken,
		Endpoint: endpoint,
		Level:    slog.LevelInfo,
	}.NewBetterstackHandler()

	return &betterStackLogWriter{
		handler: handler,
		logger:  slog.New(handler).With("service", "motchiy-api"),
	}, nil
}

// Write は標準ログ文字列をBetter Stackへ送信する。
func (writer *betterStackLogWriter) Write(data []byte) (int, error) {
	message := strings.TrimSpace(string(data))
	if message == "" {
		return len(data), nil
	}
	writer.logger.Info(message)
	return len(data), nil
}

// writeJSON は監査ログのJSONペイロードを構造化ログ属性へ変換して送信する。
func (writer *betterStackLogWriter) writeJSON(data []byte) error {
	var payload map[string]any
	if err := json.Unmarshal(data, &payload); err != nil {
		return fmt.Errorf("encode Better Stack audit payload: %w", err)
	}
	attrs := make([]any, 0, len(payload))
	for key, value := range payload {
		attrs = append(attrs, slog.Any(key, value))
	}
	writer.logger.Info("download audit", attrs...)
	return nil
}

// Close はBetter Stackハンドラーを閉じる。
func (writer *betterStackLogWriter) Close() error {
	return writer.handler.Close()
}
