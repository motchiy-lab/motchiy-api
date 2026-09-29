package main

import (
	"context"
	"database/sql"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/lrstanley/go-ytdlp"
)

var tasks sync.Map

type TaskStatus struct {
	Status  string `json:"status"`
	Message string `json:"message"`
}

type application struct {
	config Config
	db     *sql.DB
}

type RequestWithURL struct {
	VideoURL     string `json:"videoUrl" binding:"required"`
	UserIP       string `json:"userIp" binding:"required"`
	FileFormat   string `json:"fileFormat"`
	VideoQuality string `json:"videoQuality"`
	Platform     string `json:"platform"`
}

func (app *application) downloadFromURL(c *gin.Context) {
	var request RequestWithURL
	if err := c.ShouldBindJSON(&request); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	if err := normalizeDownloadRequest(&request); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if !app.config.supportsFormat(request.FileFormat) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "unsupported file format: " + request.FileFormat})
		return
	}
	extractAudio := app.config.isAudioFormat(request.FileFormat)

	banned, intervalNotElapsed, err := reserveRequestSlot(
		app.db,
		app.config.DownloadIntervalSeconds,
		request.UserIP,
		app.config.isRateLimitExemptIP(request.UserIP),
	)
	if err != nil {
		log.Printf("ユーザー情報の取得に失敗しました: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "Failed to check user status",
		})
		return
	}
	if banned {
		c.JSON(http.StatusForbidden, gin.H{"error": "User is banned"})
		return
	}
	if intervalNotElapsed {
		c.JSON(http.StatusTooManyRequests, gin.H{"error": "Download interval has not elapsed"})
		return
	}

	taskID := uuid.New().String()
	tasks.Store(taskID, TaskStatus{
		Status:  "processing",
		Message: "Processing started",
	})

	go func(id string, request RequestWithURL, extractAudio bool) {
		if err := runYtdlp(&request, id, extractAudio); err != nil {
			tasks.Store(id, TaskStatus{Status: "failed", Message: err.Error()})
			return
		}
		tasks.Store(id, TaskStatus{Status: "completed", Message: "Finished successfully"})
	}(taskID, request, extractAudio)

	c.JSON(http.StatusAccepted, gin.H{
		"task_id": taskID,
		"status":  "started",
		"request": request,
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

func normalizeDownloadRequest(request *RequestWithURL) error {
	request.FileFormat = strings.TrimSpace(request.FileFormat)
	if request.FileFormat == "" {
		request.FileFormat = "mp4"
	}
	request.FileFormat = strings.ToLower(strings.TrimPrefix(request.FileFormat, "."))
	if request.VideoQuality == "" {
		request.VideoQuality = "best"
	}
	if request.Platform == "" {
		request.Platform = "unknown"
	}

	request.UserIP = strings.TrimSpace(request.UserIP)
	return nil
}

func runYtdlp(request *RequestWithURL, taskID string, extractAudio bool) error {
	taskDir := filepath.Join(download_dir, taskID)
	if err := os.MkdirAll(taskDir, 0755); err != nil {
		return err
	}

	dl := ytdlp.New().
		Output(filepath.Join(taskDir, "%(title)S.%(ext)s"))

	if extractAudio {
		dl = dl.
			ExtractAudio().
			Format("bestaudio/best").
			AudioFormat(request.FileFormat)
	} else {
		dl = dl.
			FormatSort("res,ext:mp4:m4a").
			RecodeVideo(request.FileFormat)
	}

	_, err := dl.Run(context.TODO(), request.VideoURL)
	return err
}
