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

var tasks sync.Map

type TaskStatus struct {
	Status      string `json:"status"`
	Message     string `json:"message"`
	DownloadURL string `json:"download_url,omitempty"`
}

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

func (app *application) getTaskStatus(c *gin.Context) {
	taskID := c.Param("id")
	status, ok := tasks.Load(taskID)
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "Task not found"})
		return
	}

	c.JSON(http.StatusOK, status)
}

func buildDownloadURL(taskID string) string {
	return buildDownloadURLForService(taskID, "ytdlp")
}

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
