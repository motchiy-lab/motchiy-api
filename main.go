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

// run は環境設定、ログ、ダウンローダー、HTTPルーターを初期化してサーバーを起動する。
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

	galleryDL := newGalleryDLManager(os.Getenv("GALLERY_DL_PATH"))
	router, err := newRouter(&application{
		config:        config,
		downloadAudit: downloadAudit,
		galleryDL:     galleryDL,
	})
	if err != nil {
		return err
	}

	if !offline_mode {
		setupYtdlp()
		if err := setupGalleryDL(galleryDL); err != nil {
			return err
		}
	}

	log.Printf("サーバーを起動します: %v", config.BindPort)
	return router.Run(config.BindPort)
}

// yt-dlpで必要なバイナリをインストール・アップデート
func setupYtdlp() error {
	ctx := context.Background()
	ytdlp.MustInstall(ctx, nil)
	startYtdlpUpdateChecker(ctx)
	if err := installSupportedYtdlpBun(ctx); err != nil {
		return fmt.Errorf("install JavaScript runtime for yt-dlp: %w", err)
	}
	return nil
}

// Gallery-DL をアップデート
func setupGalleryDL(manager *galleryDLManager) error {
	if err := manager.ensure(context.Background()); err != nil {
		return fmt.Errorf("ensure gallery-dl is installed: %w", err)
	}
	manager.startUpdateChecker(context.Background())
	return nil
}

// setupLogger は日付単位でログファイルを切り替えるライターを生成する。
func setupLogger() (*dailyLogWriter, error) {
	return newDailyLogWriter("logs", time.Now)
}

// setupDownloadAuditLogger はダウンロード履歴用の監査ログライターを生成する。
func setupDownloadAuditLogger(betterStackLog *betterStackLogWriter) (*downloadAuditLogger, error) {
	return newDownloadAuditLogger(filepath.Join("logs", "ytdlp.log"), betterStackLog)
}

// dailyLogWriter は日付が変わると書き込み先のログファイルを切り替える。
type dailyLogWriter struct {
	mu   sync.Mutex
	dir  string
	now  func() time.Time
	date string
	file *os.File
}

// newDailyLogWriter は指定ディレクトリに日付ベースのログライターを初期化する。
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

// Write は現在の日付に合ったログファイルへデータを書き込む。
func (writer *dailyLogWriter) Write(data []byte) (int, error) {
	writer.mu.Lock()
	defer writer.mu.Unlock()

	if err := writer.rotate(writer.now()); err != nil {
		return 0, err
	}
	return writer.file.Write(data)
}

// rotate は対象の日付に対応するログファイルへ切り替える。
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

// Close は現在開いているログファイルを閉じる。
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
