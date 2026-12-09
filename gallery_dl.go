package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/lrstanley/go-ytdlp"
)

type RequestForGalleryDL struct {
	VideoURL   string `json:"videoUrl" binding:"required"`
	FileFormat string `json:"fileFormat"`
}

func (app *application) downloadWithGalleryDL(c *gin.Context) {
	var request RequestForGalleryDL
	if err := c.ShouldBindJSON(&request); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	request.VideoURL = strings.TrimSpace(request.VideoURL)
	request.FileFormat = normalizeMediaFormat(request.FileFormat, "mp4")
	if request.VideoURL == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "video URL is required"})
		return
	}

	extractThumbnail := app.config.isImageFormat(request.FileFormat)
	extractAudio := app.config.isAudioFormat(request.FileFormat)
	app.startDownloadTask(c, request, request.FileFormat, func(taskID string) (string, string, error) {
		if extractThumbnail {
			return downloadGalleryThumbnail(&request, taskID)
		}
		return runGalleryDL(&request, taskID, extractAudio)
	})
}

func runGalleryDL(request *RequestForGalleryDL, taskID string, extractAudio bool) (string, string, error) {
	taskDir := filepath.Join(download_dir, taskID)
	if err := os.MkdirAll(taskDir, 0755); err != nil {
		return "", "", err
	}

	dl := newYtdlpCommand(taskID).
		Encoding("utf-8").
		Output(filepath.Join(taskDir, "%(title)S.%(ext)s")).
		Cookies("cookies.txt")

	if extractAudio {
		dl = dl.
			ExtractAudio().
			Format("bestaudio/best").
			AudioFormat(request.FileFormat)
	} else {
		dl = dl.
			Format("bestvideo+bestaudio/best").
			FormatSort("res,ext:mp4:m4a").
			MergeOutputFormat(request.FileFormat)
	}

	result, err := dl.Print("after_move:filepath").Run(context.TODO(), request.VideoURL)
	if err != nil {
		return "", "", err
	}

	output := strings.TrimSpace(result.Stdout)
	if output == "" {
		return "", "", fmt.Errorf("yt-dlp completed without reporting the downloaded file path")
	}
	outputLines := strings.Split(output, "\n")
	filename := filepath.Base(strings.TrimSpace(outputLines[len(outputLines)-1]))
	if filename == "." || filename == string(filepath.Separator) {
		return "", "", fmt.Errorf("yt-dlp reported an invalid downloaded file path")
	}
	fileInfo, err := os.Stat(filepath.Join(taskDir, filename))
	if err != nil {
		return "", "", fmt.Errorf("locate downloaded file %q: %w", filename, err)
	}
	if !fileInfo.Mode().IsRegular() {
		return "", "", fmt.Errorf("downloaded file %q is not a regular file", filename)
	}
	if !extractAudio {
		if err := verifyAudioStream(context.TODO(), filepath.Join(taskDir, filename)); err != nil {
			return "", "", err
		}
	}

	return buildDownloadURLForService(taskID, "gallery-dl"), strings.TrimSuffix(filename, filepath.Ext(filename)), nil
}

func downloadGalleryThumbnail(request *RequestForGalleryDL, taskID string) (string, string, error) {
	taskDir := filepath.Join(download_dir, taskID)
	if err := os.MkdirAll(taskDir, 0755); err != nil {
		return "", "", err
	}

	_, err := newYtdlpCommand(taskID).
		Encoding("utf-8").
		Output(filepath.Join(taskDir, "%(title)S.%(ext)s")).
		Cookies("cookies.txt").
		SkipDownload().
		WriteThumbnail().
		Run(context.TODO(), request.VideoURL)
	if err != nil {
		return "", "", err
	}

	entries, err := os.ReadDir(taskDir)
	if err != nil {
		return "", "", fmt.Errorf("list downloaded thumbnail files: %w", err)
	}

	var sourceFilename string
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		if sourceFilename != "" {
			return "", "", fmt.Errorf("multiple downloaded thumbnails found in task directory")
		}
		sourceFilename = entry.Name()
	}
	if sourceFilename == "" {
		return "", "", fmt.Errorf("locate downloaded thumbnail")
	}

	title := strings.TrimSuffix(sourceFilename, filepath.Ext(sourceFilename))
	sourcePath := filepath.Join(taskDir, sourceFilename)
	sourceInfo, err := os.Stat(sourcePath)
	if err != nil {
		return "", "", fmt.Errorf("stat downloaded thumbnail %q: %w", sourceFilename, err)
	}
	if !sourceInfo.Mode().IsRegular() {
		return "", "", fmt.Errorf("downloaded thumbnail %q is not a regular file", sourceFilename)
	}

	filename := title + "." + request.FileFormat
	if !strings.EqualFold(filepath.Ext(sourceFilename), "."+request.FileFormat) {
		outputPath := filepath.Join(taskDir, filename)
		output, err := exec.CommandContext(
			context.TODO(),
			"ffmpeg",
			"-y",
			"-i", sourcePath,
			"-frames:v", "1",
			outputPath,
		).CombinedOutput()
		if err != nil {
			return "", "", fmt.Errorf("convert thumbnail to %q: %w: %s", request.FileFormat, err, strings.TrimSpace(string(output)))
		}
	}

	return buildDownloadURLForService(taskID, "gallery-dl"), title, nil
}

func gallerydlLogFunc(taskID string) ytdlp.LogCallbackFunc {
	return func(entry *ytdlp.ResultLog) {
		log.Printf("[yt-dlp task=%s %s] %s", taskID, entry.Pipe, strings.TrimSpace(entry.Line))
	}
}
