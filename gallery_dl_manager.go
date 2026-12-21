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

type galleryDLExecutor interface {
	Execute(ctx context.Context, args ...string) ([]byte, error)
}

type galleryDLManager struct {
	configuredPath string
	mu             sync.RWMutex
	executable     string
}

func newGalleryDLManager(configuredPath string) *galleryDLManager {
	return &galleryDLManager{configuredPath: strings.TrimSpace(configuredPath)}
}

func (manager *galleryDLManager) Execute(ctx context.Context, args ...string) ([]byte, error) {
	executable, err := manager.resolvePath()
	if err != nil {
		return nil, err
	}
	return exec.CommandContext(ctx, executable, args...).CombinedOutput()
}

func (manager *galleryDLManager) resolvePath() (string, error) {
	if manager.configuredPath != "" {
		executable, err := exec.LookPath(manager.configuredPath)
		if err != nil {
			return "", fmt.Errorf("locate gallery-dl specified by GALLERY_DL_PATH %q: %w", manager.configuredPath, err)
		}
		manager.setExecutable(executable)
		return executable, nil
	}

	manager.mu.RLock()
	executable := manager.executable
	manager.mu.RUnlock()
	if executable != "" {
		return executable, nil
	}

	executable, err := exec.LookPath("gallery-dl")
	if err != nil {
		return "", fmt.Errorf("locate gallery-dl in PATH: %w", err)
	}
	manager.setExecutable(executable)
	return executable, nil
}

func (manager *galleryDLManager) ensure(ctx context.Context) error {
	if _, err := manager.resolvePath(); err == nil {
		return nil
	} else if manager.configuredPath != "" {
		return err
	}
	return manager.install(ctx)
}

// install はPythonのpip経由でgallery-dlをインストールまたは更新する。
func (manager *galleryDLManager) install(ctx context.Context) error {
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
	manager.setExecutable(executable)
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
func (manager *galleryDLManager) setExecutable(executable string) {
	manager.mu.Lock()
	manager.executable = executable
	manager.mu.Unlock()
}

// startUpdateChecker は初回更新確認後、定期的にgallery-dlの更新を確認する。
func (manager *galleryDLManager) startUpdateChecker(ctx context.Context) {
	manager.update(ctx)

	go func() {
		ticker := time.NewTicker(galleryDLUpdateInterval)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				manager.update(ctx)
			}
		}
	}()
}

// update はgallery-dlの組み込み更新処理を実行する。
func (manager *galleryDLManager) update(ctx context.Context) {
	updateCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()

	output, err := manager.Execute(updateCtx, "--update")
	if err != nil {
		log.Printf("gallery-dl update failed: %v: %s", err, strings.TrimSpace(string(output)))
		return
	}
	log.Printf("gallery-dl update check completed: %s", strings.TrimSpace(string(output)))
}
