package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"
)

type Config struct {
	DownloadIntervalSeconds int64    `json:"downloadIntervalSeconds"`
	RateLimitExemptIPs      []string `json:"rateLimitExemptIPs"`
}

func loadConfig() (Config, error) {
	file, err := os.Open("./config.json")
	if err != nil {
		return Config{}, err
	}
	defer file.Close()

	var config Config
	if err := json.NewDecoder(file).Decode(&config); err != nil {
		return Config{}, err
	}

	maxIntervalSeconds := int64(^uint64(0)>>1) / int64(time.Second)
	if config.DownloadIntervalSeconds < 0 || config.DownloadIntervalSeconds > maxIntervalSeconds {
		return Config{}, fmt.Errorf("downloadIntervalSeconds must be between 0 and %d", maxIntervalSeconds)
	}

	for i, ip := range config.RateLimitExemptIPs {
		address, err := netip.ParseAddr(strings.TrimSpace(ip))
		if err != nil {
			return Config{}, fmt.Errorf("rateLimitExemptIPs[%d] is not a valid IP address: %w", i, err)
		}
		config.RateLimitExemptIPs[i] = address.Unmap().String()
	}

	return config, nil
}

func (config Config) isRateLimitExemptIP(ip string) bool {
	address, err := netip.ParseAddr(strings.TrimSpace(ip))
	if err != nil {
		return false
	}

	address = address.Unmap()
	for _, exemptIP := range config.RateLimitExemptIPs {
		if address.String() == exemptIP {
			return true
		}
	}
	return false
}

var (
	debugEnabled bool
	download_dir string
)

func loadEnv() {
	err := godotenv.Load()
	if err != nil {
		log.Fatal("Error loading .env file")
	}

	// デバックモード
	debug := os.Getenv("DEBUG")
	debugEnabled, err = strconv.ParseBool(debug)
	if err != nil {
		fmt.Println("Parse error or empty, falling back to default:", err)
		debugEnabled = false
	}

	// ダウンロードディレクトリ
	download_dir = os.Getenv("DOWNLOAD_DIR")
}
