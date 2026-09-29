package main

import (
	"context"
	"log"

	"github.com/lrstanley/go-ytdlp"
)

func main() {
	if err := run(); err != nil {
		log.Fatalf("サーバーの起動に失敗しました: %v", err)
	}
}

func run() error {
	if err := loadEnv(); err != nil {
		return err
	}

	config, err := loadConfig()
	if err != nil {
		return err
	}

	db, err := initDatabase()
	if err != nil {
		return err
	}
	defer db.Close()

	router, err := newRouter(&application{
		config: config,
		db:     db,
	})
	if err != nil {
		return err
	}

	// yt-dlpで必要なバイナリをインストール・アップデート
	ytdlp.MustInstall(context.TODO(), nil)

	return router.Run("localhost:8080")
}
