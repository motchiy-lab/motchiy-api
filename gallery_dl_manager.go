package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

const galleryDLUpdateInterval = 24 * time.Hour

// pythonCommand はgallery-dlのインストールと更新に使うPython実行コマンドを保持する。
type pythonCommand struct {
	executable string
	args       []string
}

// galleryDLPath と galleryDL実行関数はgallery-dlのローカルパスと実行方法を共有する。
var (
	galleryDLPathMu         sync.RWMutex
	galleryDLPath           string
	executeGalleryDLCommand = func(ctx context.Context, args ...string) ([]byte, error) {
		galleryDLPathMu.RLock()
		executable := galleryDLPath
		galleryDLPathMu.RUnlock()
		if executable == "" {
			executable = "gallery-dl"
		}
		return exec.CommandContext(ctx, executable, args...).CombinedOutput()
	}
)

// ensureGalleryDL はgallery-dlが利用可能か確認し、必要ならインストールする。
func ensureGalleryDL(ctx context.Context) error {
	if executable, err := exec.LookPath("gallery-dl"); err == nil {
		setGalleryDLPath(executable)
		return nil
	}
	return installGalleryDL(ctx)
}

// installGalleryDL はPythonのpip経由でgallery-dlをインストールまたは更新する。
func installGalleryDL(ctx context.Context) error {
	python, err := findPythonCommand()
	if err != nil {
		return err
	}

	args := append(append([]string{}, python.args...), "-m", "pip", "install", "--user", "--upgrade", "gallery-dl")
	output, err := exec.CommandContext(ctx, python.executable, args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("install or update gallery-dl: %w: %s", err, strings.TrimSpace(string(output)))
	}

	executable, err := locateInstalledGalleryDL(ctx, python)
	if err != nil {
		return err
	}
	setGalleryDLPath(executable)
	return nil
}

// findPythonCommand は利用可能なPythonコマンドを優先順で検索する。
func findPythonCommand() (pythonCommand, error) {
	for _, name := range []string{"python3", "python"} {
		if executable, err := exec.LookPath(name); err == nil {
			return pythonCommand{executable: executable}, nil
		}
	}
	if executable, err := exec.LookPath("py"); err == nil {
		return pythonCommand{executable: executable, args: []string{"-3"}}, nil
	}
	return pythonCommand{}, fmt.Errorf("cannot install gallery-dl: Python 3 is not available in PATH")
}

// locateInstalledGalleryDL はユーザーインストール先からgallery-dl実行ファイルを特定する。
func locateInstalledGalleryDL(ctx context.Context, python pythonCommand) (string, error) {
	if executable, err := exec.LookPath("gallery-dl"); err == nil {
		return executable, nil
	}

	args := append(append([]string{}, python.args...), "-m", "site", "--user-base")
	output, err := exec.CommandContext(ctx, python.executable, args...).Output()
	if err != nil {
		return "", fmt.Errorf("locate gallery-dl user installation: %w", err)
	}

	scriptsDir := "bin"
	executableName := "gallery-dl"
	if runtime.GOOS == "windows" {
		scriptsDir = "Scripts"
		executableName += ".exe"
	}
	executable := filepath.Join(strings.TrimSpace(string(output)), scriptsDir, executableName)
	info, err := os.Stat(executable)
	if err != nil {
		return "", fmt.Errorf("locate installed gallery-dl command at %q: %w", executable, err)
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("installed gallery-dl command %q is not a regular file", executable)
	}
	return executable, nil
}

// setGalleryDLPath はgallery-dlの実行パスを並行アクセス安全に更新する。
func setGalleryDLPath(executable string) {
	galleryDLPathMu.Lock()
	galleryDLPath = executable
	galleryDLPathMu.Unlock()
}

// startGalleryDLUpdateChecker は初回更新確認後、定期的にgallery-dlの更新を確認する。
func startGalleryDLUpdateChecker(ctx context.Context) {
	updateGalleryDL(ctx)

	go func() {
		ticker := time.NewTicker(galleryDLUpdateInterval)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				updateGalleryDL(ctx)
			}
		}
	}()
}

// updateGalleryDL はgallery-dlの組み込み更新処理を実行する。
func updateGalleryDL(ctx context.Context) {
	updateCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()

	output, err := executeGalleryDLCommand(updateCtx, "--update")
	if err != nil {
		log.Printf("gallery-dl update failed: %v: %s", err, strings.TrimSpace(string(output)))
		return
	}
	log.Printf("gallery-dl update check completed: %s", strings.TrimSpace(string(output)))
}
