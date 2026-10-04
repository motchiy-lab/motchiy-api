package main

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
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
	Status      string `json:"status"`
	Message     string `json:"message"`
	DownloadURL string `json:"download_url,omitempty"`
}

const downloadHost = "dist.motchiy.com"

type application struct {
	config Config
}

type RequestWithURL struct {
	VideoURL     string `json:"videoUrl" binding:"required"`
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

	taskID := uuid.New().String()
	tasks.Store(taskID, TaskStatus{
		Status:  "processing",
		Message: "Processing started",
	})

	go func(id string, request RequestWithURL, extractAudio bool) {
		downloadURL, err := runYtdlp(&request, id, extractAudio)
		if err != nil {
			tasks.Store(id, TaskStatus{Status: "failed", Message: err.Error()})
			return
		}
		tasks.Store(id, TaskStatus{
			Status:      "completed",
			Message:     "Finished successfully",
			DownloadURL: downloadURL,
		})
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

	return nil
}

func runYtdlp(request *RequestWithURL, taskID string, extractAudio bool) (string, error) {
	taskDir := filepath.Join(download_dir, taskID)
	if err := os.MkdirAll(taskDir, 0755); err != nil {
		return "", err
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

	result, err := dl.Print("after_move:filepath").Run(context.TODO(), request.VideoURL)
	if err != nil {
		return "", err
	}

	output := strings.TrimSpace(result.Stdout)
	if output == "" {
		return "", fmt.Errorf("yt-dlp completed without reporting the downloaded file path")
	}
	outputLines := strings.Split(output, "\n")
	filename := filepath.Base(strings.TrimSpace(outputLines[len(outputLines)-1]))
	if filename == "." || filename == string(filepath.Separator) {
		return "", fmt.Errorf("yt-dlp reported an invalid downloaded file path")
	}
	fileInfo, err := os.Stat(filepath.Join(taskDir, filename))
	if err != nil {
		return "", fmt.Errorf("locate downloaded file %q: %w", filename, err)
	}
	if !fileInfo.Mode().IsRegular() {
		return "", fmt.Errorf("downloaded file %q is not a regular file", filename)
	}

	return buildDownloadURL(taskID, filename), nil
}

func buildDownloadURL(taskID, filename string) string {
	return (&url.URL{
		Scheme: "https",
		Host:   downloadHost,
		Path:   "/ytdlp/" + taskID + "/" + filename,
	}).String()
}
