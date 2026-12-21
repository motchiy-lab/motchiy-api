package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/lrstanley/go-ytdlp"
)

// startDownloadTask は形式を検証し、バックグラウンドでダウンロードタスクを開始する。
func (app *application) startDownloadTask(
	c *gin.Context,
	responseRequest any,
	fileFormat string,
	execute func(taskID string) (string, string, error),
) {
	if !app.config.supportsFormat(fileFormat) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "unsupported file format: " + fileFormat})
		return
	}

	cleanupAfter := time.Duration(app.config.TaskCleanupAfterSeconds) * time.Second
	clientIP := requestClientIP(c, app.trustedProxyNetworks)
	taskID := uuid.New().String()
	tasks.Store(taskID, TaskStatus{
		Status:  "processing",
		Message: "Processing started",
	})

	go func(id string) {
		downloadURL, title, err := execute(id)
		if err != nil {
			finishTask(id, TaskStatus{Status: "failed", Message: err.Error()}, cleanupAfter)
			return
		}
		if app.downloadAudit != nil {
			if err := app.downloadAudit.record(clientIP, title, fileFormat); err != nil {
				log.Printf("ダウンロード履歴の記録に失敗しました (task=%s): %v", id, err)
			}
		}
		finishTask(id, TaskStatus{
			Status:      "completed",
			Message:     "Finished successfully",
			DownloadURL: downloadURL,
		}, cleanupAfter)
	}(taskID)

	c.JSON(http.StatusAccepted, gin.H{
		"task_id": taskID,
		"status":  "started",
		"request": responseRequest,
	})
}

// normalizeMediaFormat は形式名を既定値・小文字・拡張子なしの形に正規化する。
func normalizeMediaFormat(fileFormat, defaultFormat string) string {
	fileFormat = strings.TrimSpace(fileFormat)
	if fileFormat == "" {
		fileFormat = defaultFormat
	}
	return strings.ToLower(strings.TrimPrefix(fileFormat, "."))
}

// verifyAudioStream はダウンロード済み動画に音声ストリームが含まれるか確認する。
func verifyAudioStream(ctx context.Context, filename string) error {
	ffprobe, err := ytdlp.InstallFFprobe(ctx, nil)
	if err != nil {
		return fmt.Errorf("locate ffprobe to verify downloaded video audio: %w", err)
	}

	output, err := exec.CommandContext(
		ctx,
		ffprobe.Executable,
		"-v", "error",
		"-select_streams", "a",
		"-show_entries", "stream=codec_type",
		"-of", "csv=p=0",
		filename,
	).CombinedOutput()
	if err != nil {
		return fmt.Errorf("inspect downloaded video audio: %w: %s", err, strings.TrimSpace(string(output)))
	}
	if !hasAudioStream(string(output)) {
		return fmt.Errorf("downloaded video %q contains no audio stream", filepath.Base(filename))
	}

	return nil
}

// hasAudioStream はffprobeの出力にストリーム情報が含まれるか判定する。
func hasAudioStream(output string) bool {
	return strings.TrimSpace(output) != ""
}
