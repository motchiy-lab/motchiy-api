package main

import(
    "bufio"
    "context"
    "fmt"
    "log"
    "net"
    "net/http"
    "net/url"
    "os"
    "os/exec"
    "path/filepath"
    "regexp"
    "strings"
    "sync"
    "time"

    "github.com/gin-gonic/gin"
    "github.com/google/uuid"
    "github.com/lrstanley/go-ytdlp"
)

var tasks sync.Map

type TaskStatus struct {
    Status string `json:"status"`
    Message string `json:"message"`
    DownloadURL string `json:"download_url,omitempty"`
}

const downloadHost = "dl.motchiy.com"

type application struct {
    config Config
    trustedProxyNetworks[] * net.IPNet
    downloadAudit * downloadAuditLogger
}

type RequestWithURL struct {
    VideoURL string `json:"videoUrl" binding:"required"`
    FileFormat string `json:"fileFormat"`
    VideoQuality string `json:"videoQuality"`
    Platform string `json:"platform"`
}

func(app * application) downloadFromURL(c * gin.Context) {
    var request RequestWithURL
    if err := c.ShouldBindJSON( & request);
    err != nil {
        c.JSON(http.StatusBadRequest, gin.H {
            "error": err.Error(),
        })
        return
    }

    isPlaylist, err := normalizeDownloadRequest( & request)
    if err != nil {
        c.JSON(http.StatusBadRequest, gin.H {
            "error": err.Error(),
        })
        return
    }
    if !app.config.supportsFormat(request.FileFormat) {
        c.JSON(http.StatusBadRequest, gin.H {
            "error": "unsupported file format: " + request.FileFormat,
        })
        return
    }

    extractThumbnail := app.config.isImageFormat(request.FileFormat)
    extractAudio := app.config.isAudioFormat(request.FileFormat)
    cleanupAfter := time.Duration(app.config.TaskCleanupAfterSeconds) * time.Second
    clientIP := requestClientIP(c, app.trustedProxyNetworks)

    taskID := uuid.New().String()
    tasks.Store(taskID, TaskStatus {
        Status: "processing",
        Message: "Processing started",
    })

    go func(id string, request RequestWithURL, extractAudio, extractThumbnail, isPlaylist bool) {
        if isPlaylist {
            tasks.Store(id, TaskStatus {
                Status: "processing",
                Message: "Resolving playlist",
            })
            videoURL, err := resolvePlaylistVideoURL(request.VideoURL, id)
            if err != nil {
                finishTask(id, TaskStatus {
                    Status: "failed",
                    Message: err.Error()
                }, cleanupAfter)
                return
            }
            request.VideoURL = videoURL
        }

        var downloadURL, title string
        var err error
        if extractThumbnail {
            downloadURL,
            title,
            err = downloadThumbnail( & request, id)
        }
        else {
            downloadURL,
            title,
            err = runYtdlp( & request, id, extractAudio)
        }
        if err != nil {
            finishTask(id, TaskStatus {
                Status: "failed",
                Message: err.Error()
            }, cleanupAfter)
            return
        }
        if app.downloadAudit != nil {
            if err := app.downloadAudit.record(clientIP, title, request.FileFormat);
            err != nil {
                log.Printf("ダウンロード履歴の記録に失敗しました (task=%s): %v", id, err)
            }
        }
        finishTask(id, TaskStatus {
            Status: "completed",
            Message: "Finished successfully",
            DownloadURL: downloadURL,
        }, cleanupAfter)
    }(taskID, request, extractAudio, extractThumbnail, isPlaylist)

    c.JSON(http.StatusAccepted, gin.H {
        "task_id": taskID,
        "status": "started",
        "request": request,
    })
}

func finishTask(taskID string, status TaskStatus, cleanupAfter time.Duration) {
    tasks.Store(taskID, status)
    time.AfterFunc(cleanupAfter, func() {
        taskDir := filepath.Join(download_dir, taskID)
        if err := os.RemoveAll(taskDir);err != nil {
            log.Printf("タスクディレクトリの削除に失敗しました (task=%s): %v", taskID, err)
            return
        }
        log.Printf("タスクディレクトリを削除しました (task=%s)", taskID)
    })
}

func(app * application) getTaskStatus(c * gin.Context) {
    taskID := c.Param("id")
    status,
    ok := tasks.Load(taskID)
    if !ok {
        c.JSON(http.StatusNotFound, gin.H {
            "error": "Task not found"
        })
        return
    }

    c.JSON(http.StatusOK, status)
}

func normalizeDownloadRequest(request * RequestWithURL)(bool, error) {
    request.FileFormat = strings.TrimSpace(request.FileFormat)
    if request.FileFormat == "" {
        request.FileFormat = "mp4"
    }
    request.FileFormat = strings.ToLower(strings.TrimPrefix(request.FileFormat, "."))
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

func runYtdlp(request * RequestWithURL, taskID string, extractAudio bool)(string, string, error) {
    taskDir := filepath.Join(download_dir, taskID)
    if err := os.MkdirAll(taskDir, 0755);err != nil {
        return "", "", err
    }

    dl := newYtdlpCommand(taskID).
    Encoding("utf-8").
    Output(filepath.Join(taskDir, "%(title)s.%(ext)s")).
    Cookies("cookies.txt").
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
    err := dl.Print("after_move:filepath").Run(context.TODO(), request.VideoURL)
    if err != nil {
        return "", "", err
    }

    output := strings.TrimSpace(result.Stdout)
    if output == "" {
        return "", "", fmt.Errorf("yt-dlp completed without reporting the downloaded file path")
    }
    outputLines := strings.Split(output, "\n")
    filename := filepath.Base(strings.TrimSpace(outputLines[len(outputLines) - 1]))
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
        if err := verifyAudioStream(context.TODO(), filepath.Join(taskDir, filename));
        err != nil {
            return "", "", err
        }
    }

    return buildDownloadURL(taskID),
    strings.TrimSuffix(filename, filepath.Ext(filename)),
    nil
}

func verifyAudioStream(ctx context.Context, filename string) error {
    ffprobe,
    err := ytdlp.InstallFFprobe(ctx, nil)
    if err != nil {
        return fmt.Errorf("locate ffprobe to verify downloaded video audio: %w", err)
    }

    output,
    err := exec.CommandContext(
        ctx,
        ffprobe.Executable,
        "-v", "error",
        "-select_streams", "a",
        "-show_entries", "stream=codec_type",
        "-of", "csv=p=0",
        filename,
    ).CombinedOutput()
    if err != nil {
        return fmt.Errorf("inspect downloaded video audio: %w: %s", err, strings.TrimSpace(string(output)))
    }
    if !hasAudioStream(string(output)) {
        return fmt.Errorf("downloaded video %q contains no audio stream", filepath.Base(filename))
    }

    return nil
}

func hasAudioStream(output string) bool {
    return strings.TrimSpace(output) != ""
}

func downloadThumbnail(request * RequestWithURL, taskID string)(string, string, error) {
    taskDir := filepath.Join(download_dir, taskID)
    if err := os.MkdirAll(taskDir, 0755);err != nil {
        return "", "", err
    }

    _,
    err := newYtdlpCommand(taskID).
    Encoding("utf-8").
    Output(filepath.Join(taskDir, "%(title)s.%(ext)s")).
    Cookies("cookies.txt").
    SkipDownload().
    WriteThumbnail().
    Run(context.TODO(), request.VideoURL)
    if err != nil {
        return "", "", err
    }

    entries,
    err := os.ReadDir(taskDir)
    if err != nil {
        return "", "", fmt.Errorf("list downloaded thumbnail files: %w", err)
    }

    var sourceFilename string
    for _,
    entry := range entries {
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
    if !strings.EqualFold(filepath.Ext(sourceFilename), "." + request.FileFormat) {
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

func buildDownloadURL(taskID string) string {
    return ( & url.URL {
        Scheme: "https",
        Host: downloadHost,
        Path: "/ytdlp",
        RawQuery: url.Values {
            "id": [] string {
                taskID
            },
        }.Encode(),
    }).String()
}

var youtubeVideoIDPattern = regexp.MustCompile(`^[a-zA-Z0-9_-]{11}$`)

func normalizeYouTubeURL(rawURL string)(string, bool, error) {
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
    queryValues := url.Values {
        "list": [] string {
            playlistID
        }
    }
    return "https://www.youtube.com/playlist?" + queryValues.Encode(), true, nil
}

func resolvePlaylistVideoURL(playlistURL string, taskID string)(string, error) {
    result,
    err := newYtdlpCommand(taskID).
    FlatPlaylist().
    PlaylistItems("1").
    JsRuntimes("node").
    RemoteComponents("ejs:github").
    Print("id").
    Run(context.Background(), playlistURL)
    if err != nil {
        return "", fmt.Errorf("resolve first video in playlist: %w", err)
    }

    scanner := bufio.NewScanner(strings.NewReader(result.Stdout))
    for scanner.Scan() {
        if id := strings.TrimSpace(scanner.Text());
        youtubeVideoIDPattern.MatchString(id) {
            return "https://www.youtube.com/watch?v=" + id, nil
        }
    }
    if err := scanner.Err();err != nil {
        return "", fmt.Errorf("failed to read output: %w", err)
    }

    return "",
    fmt.Errorf("playlist does not contain a resolvable video")
}

func newYtdlpCommand(taskID string) * ytdlp.Command {
    return ytdlp.New().
    NoJsRuntimes().
    JsRuntimes("bun").
    RemoteComponents("ejs:github").
    LogFunc(ytdlpLogFunc(taskID))
}

func ytdlpLogFunc(taskID string) ytdlp.LogCallbackFunc {
    return func(entry * ytdlp.ResultLog) {
        log.Printf("[yt-dlp task=%s %s] %s", taskID, entry.Pipe, strings.TrimSpace(entry.Line))
    }
}
