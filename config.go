package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/joho/godotenv"
)

type Config struct {
	DownloadIntervalSeconds int64    `json:"download_interval_seconds"`
	RateLimitExemptIPs      []string `json:"rate_limit_exempt_ips"`
	VideoFormats            []string `json:"video_formats"`
	AudioFormats            []string `json:"audio_formats"`
	CORSAllowedOrigin       string   `json:"-"`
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

	config.CORSAllowedOrigin, err = normalizeCORSOrigin(os.Getenv("CORS_ALLOWED_ORIGIN"))
	if err != nil {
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

func normalizeCORSOrigin(origin string) (string, error) {
	origin = strings.TrimSpace(origin)
	if origin == "" {
		return "", nil
	}

	parsed, err := url.Parse(origin)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") ||
		parsed.Host == "" || parsed.User != nil || parsed.Opaque != "" ||
		(parsed.Path != "" && parsed.Path != "/") || parsed.RawQuery != "" ||
		parsed.ForceQuery || parsed.Fragment != "" {
		return "", fmt.Errorf("CORS_ALLOWED_ORIGIN must be an http or https origin without a path, query, or fragment")
	}

	return strings.ToLower(parsed.Scheme) + "://" + strings.ToLower(parsed.Host), nil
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

func (config Config) supportsFormat(format string) bool {
	return containsFormat(config.VideoFormats, format) || containsFormat(config.AudioFormats, format)
}

func (config Config) isAudioFormat(format string) bool {
	return containsFormat(config.AudioFormats, format)
}

func containsFormat(formats []string, format string) bool {
	for _, supportedFormat := range formats {
		if strings.EqualFold(strings.TrimSpace(supportedFormat), format) {
			return true
		}
	}
	return false
}

var download_dir string

func loadEnv() error {
	err := godotenv.Load()
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("load .env: %w", err)
	}

	// ダウンロードディレクトリ
	download_dir = strings.TrimSpace(os.Getenv("DOWNLOAD_DIR"))
	if strings.TrimSpace(download_dir) == "" {
		return fmt.Errorf("DOWNLOAD_DIR must be set")
	}
	if filepath.VolumeName(download_dir) != "" && !filepath.IsAbs(download_dir) {
		return fmt.Errorf("DOWNLOAD_DIR must be an absolute path when using a drive letter; use single quotes around Windows paths in .env")
	}

	return nil
}
