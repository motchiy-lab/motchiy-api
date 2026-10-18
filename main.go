package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/lrstanley/go-ytdlp"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "サーバーの起動に失敗しました: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	logFile, err := setupLogger()
	if err != nil {
		return err
	}
	defer logFile.Close()

	log.SetOutput(logFile)
	log.SetFlags(log.Ldate | log.Ltime | log.Lshortfile)
	gin.DefaultWriter = logFile
	gin.DefaultErrorWriter = logFile

	downloadAudit, err := setupDownloadAuditLogger()
	if err != nil {
		return err
	}
	defer downloadAudit.Close()

	if err := loadEnv(); err != nil {
		return err
	}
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

	mongoURI := strings.TrimSpace(os.Getenv("MONGODB_URI"))
	mongoDatabaseName := strings.TrimSpace(os.Getenv("MONGODB_DATABASE"))
	if mongoURI == "" && mongoDatabaseName != "" {
		return fmt.Errorf("MONGODB_URI must be set when MONGODB_DATABASE is set")
	}

	var mongoClient *mongo.Client
	if mongoURI != "" {
		if mongoDatabaseName == "" {
			return fmt.Errorf("MONGODB_DATABASE must be set when MONGODB_URI is set")
		}
		mongoClient, err = connectMongoDB(mongoURI)
		if err != nil {
			return err
		}
		defer func() {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			if err := mongoClient.Disconnect(ctx); err != nil {
				log.Printf("MongoDBの切断に失敗しました: %v", err)
			}
		}()
	}

	var mongoDB *mongo.Database
	if mongoClient != nil {
		mongoDB = mongoClient.Database(mongoDatabaseName)
	}

	router, err := newRouter(&application{
		config:        config,
		downloadAudit: downloadAudit,
		mongoDB:       mongoDB,
	})
	if err != nil {
		return err
	}

	// yt-dlpで必要なバイナリをインストール・アップデート
	ytdlp.MustInstall(context.TODO(), nil)
	if _, err := ytdlp.InstallBun(context.TODO(), nil); err != nil {
		return fmt.Errorf("install JavaScript runtime for yt-dlp: %w", err)
	}

	log.Println("サーバーを起動します: localhost:8080")
	return router.Run("localhost:8080")
}

func setupLogger() (*dailyLogWriter, error) {
	return newDailyLogWriter("logs", time.Now)
}

func setupDownloadAuditLogger() (*downloadAuditLogger, error) {
	return newDownloadAuditLogger(filepath.Join("logs", "ytdlp.log"))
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
