package main

import (
	"context"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/lrstanley/go-ytdlp"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "サーバーの起動に失敗しました: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	if err := loadEnv(); err != nil {
		return err
	}

	logFile, err := setupLogger()
	if err != nil {
		return err
	}
	defer logFile.Close()

	betterStackLog, err := newBetterStackLogWriterFromEnv()
	if err != nil {
		return err
	}
	logOutputs := []io.Writer{logFile}
	if betterStackLog != nil {
		logOutputs = append(logOutputs, betterStackLog)
		defer betterStackLog.Close()
	}
	log.SetOutput(io.MultiWriter(logOutputs...))
	log.SetFlags(log.Ldate | log.Ltime | log.Lshortfile)
	gin.DefaultWriter = io.MultiWriter(logOutputs...)
	gin.DefaultErrorWriter = io.MultiWriter(logOutputs...)

	downloadAudit, err := setupDownloadAuditLogger(betterStackLog)
	if err != nil {
		return err
	}
	defer downloadAudit.Close()

	if mode := strings.TrimSpace(os.Getenv("GIN_MODE")); mode != "" {
		switch mode {
		case gin.DebugMode, gin.ReleaseMode, gin.TestMode:
			gin.SetMode(mode)
		default:
			return fmt.Errorf("GIN_MODE must be one of %q, %q, or %q", gin.DebugMode, gin.ReleaseMode, gin.TestMode)
		}
	}

	config, err := loadConfig()
	if err != nil {
		return err
	}

	router, err := newRouter(&application{
		config:        config,
		downloadAudit: downloadAudit,
	})
	if err != nil {
		return err
	}

	// yt-dlpで必要なバイナリをインストール・アップデート
	ctx := context.Background()
	ytdlp.MustInstall(ctx, nil)
	startYtdlpUpdateChecker(ctx)
	if _, err := ytdlp.InstallBun(ctx, nil); err != nil {
		return fmt.Errorf("install JavaScript runtime for yt-dlp: %w", err)
	}

	if err := ensureGalleryDL(context.Background()); err != nil {
		return fmt.Errorf("ensure gallery-dl is installed: %w", err)
	}
	startGalleryDLUpdateChecker(context.Background())

	log.Printf("サーバーを起動します: %v", config.BindPort)
	return router.Run(config.BindPort)
}

func setupLogger() (*dailyLogWriter, error) {
	return newDailyLogWriter("logs", time.Now)
}

func setupDownloadAuditLogger(betterStackLog *betterStackLogWriter) (*downloadAuditLogger, error) {
	return newDownloadAuditLogger(filepath.Join("logs", "ytdlp.log"), betterStackLog)
}

type dailyLogWriter struct {
	mu   sync.Mutex
	dir  string
	now  func() time.Time
	date string
	file *os.File
}

func newDailyLogWriter(dir string, now func() time.Time) (*dailyLogWriter, error) {
	if err := os.MkdirAll(dir, 0755); err != nil {
		return nil, err
	}

	writer := &dailyLogWriter{dir: dir, now: now}
	if err := writer.rotate(now()); err != nil {
		return nil, err
	}
	return writer, nil
}

func (writer *dailyLogWriter) Write(data []byte) (int, error) {
	writer.mu.Lock()
	defer writer.mu.Unlock()

	if err := writer.rotate(writer.now()); err != nil {
		return 0, err
	}
	return writer.file.Write(data)
}

func (writer *dailyLogWriter) rotate(now time.Time) error {
	date := now.Format("2006-01-02")
	if date == writer.date {
		return nil
	}

	file, err := os.OpenFile(filepath.Join(writer.dir, date+".log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	if writer.file != nil {
		if err := writer.file.Close(); err != nil {
			file.Close()
			return err
		}
	}
	writer.file = file
	writer.date = date
	return nil
}

func (writer *dailyLogWriter) Close() error {
	writer.mu.Lock()
	defer writer.mu.Unlock()

	if writer.file == nil {
		return nil
	}
	err := writer.file.Close()
	writer.file = nil
	return err
}
