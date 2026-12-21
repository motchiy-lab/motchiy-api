package main

import (
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

// tasks はタスクIDから現在の処理状態を参照する並行安全な共有ストアを保持する。
var tasks sync.Map

// TaskStatus は非同期ダウンロードタスクの状態と完了後のURLを保持する。
type TaskStatus struct {
	Status      string `json:"status"`
	Message     string `json:"message"`
	DownloadURL string `json:"download_url,omitempty"`
}

// finishTask はタスク状態を更新し、期限経過後に作業ディレクトリを削除する。
func finishTask(taskID string, status TaskStatus, cleanupAfter time.Duration) {
	tasks.Store(taskID, status)
	time.AfterFunc(cleanupAfter, func() {
		taskDir := filepath.Join(download_dir, taskID)
		if err := os.RemoveAll(taskDir); err != nil {
			log.Printf("タスクディレクトリの削除に失敗しました (task=%s): %v", taskID, err)
			return
		}
		log.Printf("タスクディレクトリを削除しました (task=%s)", taskID)
	})
}

// getTaskStatus はタスクIDに対応する処理状態を返す。
func (app *application) getTaskStatus(c *gin.Context) {
	taskID := c.Param("id")
	status, ok := tasks.Load(taskID)
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "Task not found"})
		return
	}

	c.JSON(http.StatusOK, status)
}

// buildDownloadURL はyt-dlpタスクのダウンロードURLを生成する。
func buildDownloadURL(taskID string) string {
	return buildDownloadURLForService(taskID, "ytdlp")
}

// buildDownloadURLForService は指定サービスのダウンロードURLを生成する。
func buildDownloadURLForService(taskID, service string) string {
	return (&url.URL{
		Scheme: "https",
		Host:   downloadHost,
		Path:   "/" + service,
		RawQuery: url.Values{
			"id": []string{taskID},
		}.Encode(),
	}).String()
}
