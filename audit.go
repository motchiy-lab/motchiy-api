package main

import (
	"encoding/json"
	"fmt"
	"os"
	"sync"
	"time"
)

// downloadAuditLogger は監査ログファイルとBetter Stackへの二重書き込みを管理する。
type downloadAuditLogger struct {
	mu          sync.Mutex
	file        *os.File
	betterStack *betterStackLogWriter
}

// downloadAuditRecord は監査ログに保存するダウンロード情報を保持する。
type downloadAuditRecord struct {
	Time      string `json:"time"`
	IPAddress string `json:"ip_address"`
	Title     string `json:"title"`
	Format    string `json:"format"`
}

// newDownloadAuditLogger は監査ログファイルと任意の外部ログライターを初期化する。
func newDownloadAuditLogger(path string, betterStack *betterStackLogWriter) (*downloadAuditLogger, error) {
	file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
	if err != nil {
		return nil, fmt.Errorf("open download audit log: %w", err)
	}
	return &downloadAuditLogger{file: file, betterStack: betterStack}, nil
}

// record はダウンロード情報をJSON形式で監査ログへ記録する。
func (logger *downloadAuditLogger) record(ipAddress, title, format string) error {
	record, err := json.Marshal(downloadAuditRecord{
		Time:      time.Now().Format(time.RFC3339),
		IPAddress: ipAddress,
		Title:     title,
		Format:    format,
	})
	if err != nil {
		return fmt.Errorf("encode download audit record: %w", err)
	}
	record = append(record, '\n')

	logger.mu.Lock()
	defer logger.mu.Unlock()
	if logger.file == nil {
		return fmt.Errorf("download audit log is closed")
	}
	if _, err := logger.file.Write(record); err != nil {
		return fmt.Errorf("write download audit record: %w", err)
	}
	if logger.betterStack != nil {
		if err := logger.betterStack.writeJSON(record); err != nil {
			return err
		}
	}
	return nil
}

// Close は監査ログファイルを閉じる。
func (logger *downloadAuditLogger) Close() error {
	logger.mu.Lock()
	defer logger.mu.Unlock()
	if logger.file == nil {
		return nil
	}
	err := logger.file.Close()
	logger.file = nil
	if err != nil {
		return fmt.Errorf("close download audit log: %w", err)
	}
	return nil
}
