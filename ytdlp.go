package main

import (
	"bytes"
	"database/sql"
	"log"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/lrstanley/go-ytdlp"
)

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

	streamDownload(c, &request)
}

func normalizeDownloadRequest(request *RequestWithURL) error {
	if request.FileFormat == "" {
		request.FileFormat = "mp4"
	}
	if request.VideoQuality == "" {
		request.VideoQuality = "best"
	}
	if request.Platform == "" {
		request.Platform = "unknown"
	}

	request.UserIP = strings.TrimSpace(request.UserIP)
	return nil
}

type flushingWriter struct {
	writer  gin.ResponseWriter
	written int64
}

func (w *flushingWriter) Write(data []byte) (int, error) {
	n, err := w.writer.Write(data)
	w.written += int64(n)
	if n > 0 {
		w.writer.Flush()
	}
	return n, err
}

func streamDownload(c *gin.Context, request *RequestWithURL) {
	dl := ytdlp.New().
		FormatSort("res,ext:mp4:m4a").
		RecodeVideo("mp4").
		Output("-")
	cmd := dl.BuildCommand(c.Request.Context(), request.VideoURL)
	stream := &flushingWriter{writer: c.Writer}
	var stderr bytes.Buffer
	cmd.Stdout = stream
	cmd.Stderr = &stderr

	c.Header("Content-Type", "video/mp4")
	c.Header("Content-Disposition", `attachment; filename="download.mp4"`)
	c.Header("Cache-Control", "no-store")
	c.Status(http.StatusOK)

	if err := cmd.Start(); err != nil {
		writeDownloadError(c, err, stderr.String(), stream.written)
		return
	}

	if err := cmd.Wait(); err != nil {
		writeDownloadError(c, err, stderr.String(), stream.written)
		return
	}
	c.Writer.WriteHeaderNow()
}

func writeDownloadError(c *gin.Context, err error, stderr string, bytesWritten int64) {
	if stderr != "" {
		log.Printf("yt-dlp download failed: %v: %s", err, strings.TrimSpace(stderr))
	} else {
		log.Printf("yt-dlp download failed: %v", err)
	}

	if bytesWritten > 0 || c.Request.Context().Err() != nil {
		return
	}

	c.Header("Content-Disposition", "")
	c.JSON(http.StatusBadGateway, gin.H{"error": "Failed to download video"})
}
