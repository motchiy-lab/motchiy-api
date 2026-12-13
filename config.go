package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/joho/godotenv"
)

const downloadHost = "dl.motchiy.com"

type application struct {
	config               Config
	trustedProxyNetworks []*net.IPNet
	downloadAudit        *downloadAuditLogger
}

type Config struct {
	BindPort                string                     `json:"-"`
	VideoFormats            []string                   `json:"video_formats"`
	AudioFormats            []string                   `json:"audio_formats"`
	ImageFormats            []string                   `json:"image_formats"`
	TrustedProxyCIDRs       []string                   `json:"trusted_proxy_cidrs"`
	RateLimits              map[string]RateLimitConfig `json:"rate_limits"`
	TaskCleanupAfterSeconds int                        `json:"task_cleanup_after_seconds"`
	CORSAllowedOrigin       []string                   `json:"-"`
}

type RateLimitConfig struct {
	Requests      int `json:"requests"`
	WindowSeconds int `json:"window_seconds"`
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
	if err := config.validate(); err != nil {
		return Config{}, err
	}

	config.BindPort = strings.TrimSpace(os.Getenv("BIND_PORT"))
	if config.BindPort == "" {
		config.BindPort = "localhost:11000"
	}

	config.CORSAllowedOrigin, err = normalizeCORSOrigins(os.Getenv("CORS_ALLOWED_ORIGIN"))
	if err != nil {
		return Config{}, err
	}

	return config, nil
}

func (config Config) validate() error {
	if config.TaskCleanupAfterSeconds < 1 {
		return fmt.Errorf("task_cleanup_after_seconds must be greater than 0")
	}

	for index, cidr := range config.TrustedProxyCIDRs {
		if _, _, err := net.ParseCIDR(cidr); err != nil {
			return fmt.Errorf("invalid trusted_proxy_cidrs[%d] %q: %w", index, cidr, err)
		}
	}

	for path, limit := range config.RateLimits {
		if !strings.HasPrefix(path, "/") {
			return fmt.Errorf("rate_limits path %q must start with /", path)
		}
		if limit.Requests < 1 || limit.WindowSeconds < 1 {
			return fmt.Errorf("rate_limits[%q] requests and window_seconds must be greater than 0", path)
		}
	}

	return nil
}

func normalizeCORSOrigins(origins string) ([]string, error) {
	origins = strings.TrimSpace(origins)
	if origins == "" {
		return nil, nil
	}

	allowedOrigins := make([]string, 0)
	for _, origin := range strings.Split(origins, ",") {
		origin = strings.TrimSpace(origin)
		if origin == "" {
			return nil, fmt.Errorf("CORS_ALLOWED_ORIGIN must contain comma-separated http or https origins without paths, queries, or fragments")
		}

		parsed, err := url.Parse(origin)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") ||
			parsed.Host == "" || parsed.User != nil || parsed.Opaque != "" ||
			(parsed.Path != "" && parsed.Path != "/") || parsed.RawQuery != "" ||
			parsed.ForceQuery || parsed.Fragment != "" {
			return nil, fmt.Errorf("CORS_ALLOWED_ORIGIN must contain comma-separated http or https origins without paths, queries, or fragments")
		}

		allowedOrigins = append(allowedOrigins, strings.ToLower(parsed.Scheme)+"://"+strings.ToLower(parsed.Host))
	}

	return allowedOrigins, nil
}

func (config Config) supportsFormat(format string) bool {
	return containsFormat(config.VideoFormats, format) || containsFormat(config.AudioFormats, format) || containsFormat(config.ImageFormats, format)
}

func (config Config) isAudioFormat(format string) bool {
	return containsFormat(config.AudioFormats, format)
}

func (config Config) isImageFormat(format string) bool {
	return containsFormat(config.ImageFormats, format)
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
