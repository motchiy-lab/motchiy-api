package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/gin-gonic/gin"
)

// RequestForGalleryDL はgallery-dlダウンロードAPIのリクエストを保持する。
type RequestForGalleryDL struct {
	URL        string `json:"url" binding:"required"`
	FileFormat string `json:"fileFormat"`
}

// downloadWithGalleryDL はgallery-dlのリクエストを検証し、非同期ダウンロードを開始する。
func (app *application) downloadWithGalleryDL(c *gin.Context) {
	var request RequestForGalleryDL
	if err := c.ShouldBindJSON(&request); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	request.URL = strings.TrimSpace(request.URL)
	request.FileFormat = normalizeMediaFormat(request.FileFormat, "mp4")
	if request.URL == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "video URL is required"})
		return
	}
	if app.galleryDL == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "gallery-dl is not configured"})
		return
	}

	extractThumbnail := app.config.isImageFormat(request.FileFormat)
	app.startDownloadTask(c, request, request.FileFormat, func(taskID string) (string, string, error) {
		if extractThumbnail {
			return app.downloadGalleryThumbnail(&request, taskID)
		}
		return app.runGalleryDL(&request, taskID)
	})
}

// runGalleryDL はgallery-dlでファイルを取得し、ダウンロードURLとタイトルを返す。
func (app *application) runGalleryDL(request *RequestForGalleryDL, taskID string) (string, string, error) {
	files, err := app.downloadGalleryFiles(request, taskID)
	if err != nil {
		return "", "", err
	}

	filename := filepath.Base(files[0])
	return buildDownloadURLForService(taskID, "gallery-dl"), strings.TrimSuffix(filename, filepath.Ext(filename)), nil
}

// downloadGalleryThumbnail はダウンロード画像を指定形式のサムネイルへ変換する。
func (app *application) downloadGalleryThumbnail(request *RequestForGalleryDL, taskID string) (string, string, error) {
	files, err := app.downloadGalleryFiles(request, taskID)
	if err != nil {
		return "", "", err
	}
	if len(files) != 1 {
		return "", "", fmt.Errorf("expected one downloaded thumbnail, found %d files", len(files))
	}

	sourceFilename := filepath.Base(files[0])
	title := strings.TrimSuffix(sourceFilename, filepath.Ext(sourceFilename))
	sourcePath := files[0]
	sourceInfo, err := os.Stat(sourcePath)
	if err != nil {
		return "", "", fmt.Errorf("stat downloaded thumbnail %q: %w", sourceFilename, err)
	}
	if !sourceInfo.Mode().IsRegular() {
		return "", "", fmt.Errorf("downloaded thumbnail %q is not a regular file", sourceFilename)
	}

	filename := title + "." + request.FileFormat
	if !strings.EqualFold(filepath.Ext(sourceFilename), "."+request.FileFormat) {
		outputPath := filepath.Join(filepath.Dir(sourcePath), filename)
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

// downloadGalleryFiles は指定URLからファイル群をタスクディレクトリへダウンロードする。
func (app *application) downloadGalleryFiles(request *RequestForGalleryDL, taskID string) ([]string, error) {
	taskDir := filepath.Join(download_dir, taskID)
	if err := os.MkdirAll(taskDir, 0755); err != nil {
		return nil, err
	}

	output, err := app.galleryDL.Execute(context.Background(),
		"--directory", taskDir,
		"--verbose",
		request.URL,
	)
	if err != nil {
		return nil, fmt.Errorf("gallery-dl download failed: %w: %s", err, strings.TrimSpace(string(output)))
	}

	var files []string
	err = filepath.WalkDir(taskDir, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if info.Mode().IsRegular() {
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("locate gallery-dl downloaded files: %w", err)
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("gallery-dl completed without downloading any files")
	}

	return files, nil
}
