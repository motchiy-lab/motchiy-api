package main

import (
	"bufio"
	"context"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/lrstanley/go-ytdlp"
)

const ytdlpUpdateInterval = 24 * time.Hour
const supportedYtdlpBunVersion = "1.3.14"

// ytdlpCommandMu はyt-dlpコマンドの実行と更新が競合しないよう直列化する。
var ytdlpCommandMu sync.RWMutex

// RequestForYtdlp はyt-dlpダウンロードAPIのリクエストを保持する。
type RequestForYtdlp struct {
	VideoURL     string `json:"url" binding:"required"`
	FileFormat   string `json:"fileFormat"`
	VideoQuality string `json:"videoQuality"`
	Platform     string `json:"platform"`
}

// downloadWithYtdlp はyt-dlpリクエストを正規化し、非同期ダウンロードを開始する。
func (app *application) downloadWithYtdlp(c *gin.Context) {
	var request RequestForYtdlp
	if err := c.ShouldBindJSON(&request); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": err.Error(),
		})
		return
	}

	isPlaylist, err := normalizeDownloadRequest(&request)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": err.Error(),
		})
		return
	}
	extractThumbnail := app.config.isImageFormat(request.FileFormat)
	extractAudio := app.config.isAudioFormat(request.FileFormat)
	app.startDownloadTask(c, request, request.FileFormat, func(id string) (string, string, error) {
		if isPlaylist {
			tasks.Store(id, TaskStatus{
				Status:  "processing",
				Message: "Resolving playlist",
			})
			videoURL, err := resolvePlaylistVideoURL(request.VideoURL, id)
			if err != nil {
				return "", "", err
			}
			request.VideoURL = videoURL
		}

		if extractThumbnail {
			return downloadThumbnail(&request, id)
		}
		return runYtdlp(&request, id, extractAudio)
	})
}

// normalizeDownloadRequest は形式・画質・プラットフォームとYouTube URLを正規化する。
func normalizeDownloadRequest(request *RequestForYtdlp) (bool, error) {
	request.FileFormat = normalizeMediaFormat(request.FileFormat, "mp4")
	if request.VideoQuality == "" {
		request.VideoQuality = "best"
	}
	if request.Platform == "" {
		request.Platform = "unknown"
	}

	normalizedURL, isPlaylist, err := normalizeYouTubeURL(request.VideoURL)
	if err != nil {
		return false, err
	}
	request.VideoURL = normalizedURL

	return isPlaylist, nil
}

// runYtdlp は動画または音声をダウンロードし、ダウンロードURLとタイトルを返す。
func runYtdlp(request *RequestForYtdlp, taskID string, extractAudio bool) (string, string, error) {
	taskDir := filepath.Join(download_dir, taskID)
	if err := os.MkdirAll(taskDir, 0755); err != nil {
		return "", "", err
	}

	dl := newYtdlpCommand(taskID).
		Encoding("utf-8").
		Output(filepath.Join(taskDir, "%(title)s.%(ext)s")).
		EmbedThumbnail().
		EmbedMetadata().
		ConvertThumbnails("jpg").
		EmbedThumbnail().
		EmbedMetadata().
		ConvertThumbnails("jpg")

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

	result,
		err := runYtdlpCommand(context.TODO(), dl.Print("after_move:filepath"), request.VideoURL)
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
	fileInfo,
		err := os.Stat(filepath.Join(taskDir, filename))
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

	return buildDownloadURL(taskID),
		strings.TrimSuffix(filename, filepath.Ext(filename)),
		nil
}

// downloadThumbnail は動画または音声リクエストからサムネイルを取得・変換する。
func downloadThumbnail(request *RequestForYtdlp, taskID string) (string, string, error) {
	taskDir := filepath.Join(download_dir, taskID)
	if err := os.MkdirAll(taskDir, 0755); err != nil {
		return "", "", err
	}

	_,
		err := runYtdlpCommand(
		context.TODO(),
		newYtdlpCommand(taskID).
			Encoding("utf-8").
			Output(filepath.Join(taskDir, "%(title)s.%(ext)s")).
			SkipDownload().
			WriteThumbnail(),
		request.VideoURL,
	)
	if err != nil {
		return "", "", err
	}

	entries,
		err := os.ReadDir(taskDir)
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
	sourceInfo,
		err := os.Stat(sourcePath)
	if err != nil {
		return "", "", fmt.Errorf("stat downloaded thumbnail %q: %w", sourceFilename, err)
	}
	if !sourceInfo.Mode().IsRegular() {
		return "", "", fmt.Errorf("downloaded thumbnail %q is not a regular file", sourceFilename)
	}

	filename := title + "." + request.FileFormat
	if !strings.EqualFold(filepath.Ext(sourceFilename), "."+request.FileFormat) {
		outputPath := filepath.Join(taskDir, filename)
		output,
			err := exec.CommandContext(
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
	os.Remove(sourcePath)
	return buildDownloadURL(taskID),
		title,
		nil
}

// youtubeVideoIDPattern は有効なYouTube動画IDの形式を表す。
var youtubeVideoIDPattern = regexp.MustCompile(`^[a-zA-Z0-9_-]{11}$`)

// normalizeYouTubeURL はYouTube URLを標準形式へ正規化し、プレイリストか判定する。
func normalizeYouTubeURL(rawURL string) (string, bool, error) {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return "", false, fmt.Errorf("video URL is required")
	}
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return rawURL, false, nil
	}

	host := strings.TrimSuffix(strings.ToLower(parsed.Hostname()), ".")
	isShortURL := host == "youtu.be"
	isYouTubeHost := host == "youtube.com" || strings.HasSuffix(host, ".youtube.com")
	if !isShortURL && !isYouTubeHost {
		return rawURL, false, nil
	}

	if parsed.User != nil || parsed.Port() != "" {
		return "", false, fmt.Errorf("invalid YouTube URL")
	}

	query := parsed.Query()
	videoID := query.Get("v")
	if isShortURL {
		videoID = strings.Split(strings.Trim(parsed.Path, "/"), "/")[0]
	} else if videoID == "" {
		segments := strings.Split(strings.Trim(parsed.Path, "/"), "/")
		if len(segments) == 2 && (segments[0] == "shorts" || segments[0] == "embed" || segments[0] == "live") {
			videoID = segments[1]
		}
	}

	if videoID != "" {
		if !youtubeVideoIDPattern.MatchString(videoID) {
			return "", false, fmt.Errorf("invalid YouTube video URL")
		}
		return "https://www.youtube.com/watch?v=" + videoID, false, nil
	}

	playlistID := query.Get("list")
	if playlistID == "" {
		return "", false, fmt.Errorf("YouTube URL must contain a video or playlist ID")
	}
	queryValues := url.Values{
		"list": []string{
			playlistID,
		},
	}
	return "https://www.youtube.com/playlist?" + queryValues.Encode(), true, nil
}

// resolvePlaylistVideoURL はプレイリストの先頭動画URLを解決する。
func resolvePlaylistVideoURL(playlistURL string, taskID string) (string, error) {
	result,
		err := runYtdlpCommand(
		context.Background(),
		newYtdlpCommand(taskID).
			FlatPlaylist().
			PlaylistItems("1").
			JsRuntimes("node").
			RemoteComponents("ejs:github").
			Print("id"),
		playlistURL,
	)
	if err != nil {
		return "", fmt.Errorf("resolve first video in playlist: %w", err)
	}

	scanner := bufio.NewScanner(strings.NewReader(result.Stdout))
	for scanner.Scan() {
		if id := strings.TrimSpace(scanner.Text()); youtubeVideoIDPattern.MatchString(id) {
			return "https://www.youtube.com/watch?v=" + id, nil
		}
	}
	if err := scanner.Err(); err != nil {
		return "", fmt.Errorf("failed to read output: %w", err)
	}

	return "",
		fmt.Errorf("playlist does not contain a resolvable video")
}

// newYtdlpCommand はタスク固有のログとブラウザーCookie設定を持つyt-dlpコマンドを作る。
func newYtdlpCommand(taskID string) *ytdlp.Command {
	command := ytdlp.New().
		NoJsRuntimes().
		JsRuntimes("bun").
		RemoteComponents("ejs:github").
		LogFunc(ytdlpLogFunc(taskID))
	if browser := strings.TrimSpace(os.Getenv("YTDLP_COOKIES_FROM_BROWSER")); browser != "" {
		return command.CookiesFromBrowser(browser)
	}
	return command.Cookies("cookies.txt")
}

// runYtdlpCommand はyt-dlpコマンドを直列化して実行する。
func runYtdlpCommand(ctx context.Context, command *ytdlp.Command, urls ...string) (*ytdlp.Result, error) {
	ytdlpCommandMu.RLock()
	defer ytdlpCommandMu.RUnlock()
	return command.Run(ctx, urls...)
}

// startYtdlpUpdateChecker は初回更新確認後、yt-dlpの定期更新を開始する。
func startYtdlpUpdateChecker(ctx context.Context) {
	updateYtdlp(ctx)

	go func() {
		ticker := time.NewTicker(ytdlpUpdateInterval)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				updateYtdlp(ctx)
			}
		}
	}()
}

// updateYtdlp はyt-dlp本体の更新を実行する。
func updateYtdlp(ctx context.Context) {
	ytdlpCommandMu.Lock()
	defer ytdlpCommandMu.Unlock()

	updateCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()

	result, err := ytdlp.New().Update(updateCtx)
	if err != nil {
		log.Printf("yt-dlp update failed: %v", err)
		if result != nil && strings.TrimSpace(result.Stderr) != "" {
			log.Printf("yt-dlp update output: %s", strings.TrimSpace(result.Stderr))
		}
		return
	}
	log.Printf("yt-dlp update check completed: %s", strings.TrimSpace(result.Stdout))
}

// installSupportedYtdlpBun はyt-dlp向けに互換性確認済みのBunランタイムを準備する。
func installSupportedYtdlpBun(ctx context.Context) error {
	cacheDir, err := ytdlp.GetCacheDir()
	if err != nil {
		return fmt.Errorf("get yt-dlp cache directory: %w", err)
	}

	binaryName := "bun"
	if runtime.GOOS == "windows" {
		binaryName += ".exe"
	}
	cachedBinary := filepath.Join(cacheDir, binaryName)
	if _, err := os.Stat(cachedBinary); err == nil {
		output, versionErr := exec.CommandContext(ctx, cachedBinary, "--version").Output()
		if versionErr == nil && strings.TrimSpace(string(output)) == supportedYtdlpBunVersion {
			_, err := ytdlp.InstallBun(ctx, &ytdlp.InstallBunOptions{DisableSystem: true})
			if err != nil {
				return fmt.Errorf("resolve supported Bun runtime: %w", err)
			}
			return nil
		}
		if err := os.Remove(cachedBinary); err != nil {
			return fmt.Errorf("remove unsupported cached Bun runtime: %w", err)
		}
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("inspect cached Bun runtime: %w", err)
	}

	downloadURL, err := ytdlpBunDownloadURL(runtime.GOOS, runtime.GOARCH, isMuslLinux())
	if err != nil {
		return err
	}
	resolved, err := ytdlp.InstallBun(ctx, &ytdlp.InstallBunOptions{
		DisableSystem: true,
		DownloadURL:   downloadURL,
	})
	if err != nil {
		return fmt.Errorf("install Bun %s: %w", supportedYtdlpBunVersion, err)
	}
	if resolved.Version != supportedYtdlpBunVersion {
		return fmt.Errorf("installed Bun version %q, want %q", resolved.Version, supportedYtdlpBunVersion)
	}
	log.Printf("installed Bun %s for yt-dlp", resolved.Version)
	return nil
}

// ytdlpBunDownloadURL は実行環境に対応したBun配布アーカイブのURLを返す。
func ytdlpBunDownloadURL(goos, goarch string, musl bool) (string, error) {
	var asset string
	switch goos {
	case "darwin":
		switch goarch {
		case "amd64":
			asset = "bun-darwin-x64.zip"
		case "arm64":
			asset = "bun-darwin-aarch64.zip"
		}
	case "linux":
		switch goarch {
		case "amd64":
			if musl {
				asset = "bun-linux-x64-musl.zip"
			} else {
				asset = "bun-linux-x64.zip"
			}
		case "arm64":
			asset = "bun-linux-aarch64.zip"
		}
	case "windows":
		if goarch == "amd64" {
			asset = "bun-windows-x64.zip"
		}
	}
	if asset == "" {
		return "", fmt.Errorf("no Bun %s download for %s/%s", supportedYtdlpBunVersion, goos, goarch)
	}
	return fmt.Sprintf(
		"https://github.com/oven-sh/bun/releases/download/bun-v%s/%s",
		supportedYtdlpBunVersion,
		asset,
	), nil
}

// isMuslLinux は実行環境がmusl版Linuxか判定する。
func isMuslLinux() bool {
	if runtime.GOOS != "linux" {
		return false
	}
	output, err := exec.Command("ldd", "/bin/ls").CombinedOutput()
	return err == nil && strings.Contains(string(output), "musl")
}

// ytdlpLogFunc はyt-dlpのログ出ラインをタスクID付きでアプリケーションログへ転送する。
func ytdlpLogFunc(taskID string) ytdlp.LogCallbackFunc {
	return func(entry *ytdlp.ResultLog) {
		log.Printf("[yt-dlp task=%s %s] %s", taskID, entry.Pipe, strings.TrimSpace(entry.Line))
	}
}
