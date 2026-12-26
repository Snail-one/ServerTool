package golang

import (
	"fmt"
	"net/http"
	"path/filepath"
	"time"

	"snail_tool/internal/development/internal/versionmanager"
	"snail_tool/internal/log"
)

const downloadBase = "https://go.dev/dl/"

var downloadClient = &http.Client{Timeout: 30 * time.Minute}

func downloadArchive(url, expectedSHA, dir string) error {
	log.Info("访问官方下载地址：", url)
	response, err := downloadClient.Get(url)
	if err != nil {
		return fmt.Errorf("下载 Go 归档失败: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("下载 Go 归档返回 HTTP %d", response.StatusCode)
	}
	log.Info("官方下载响应成功：", response.Status, "，开始接收文件...")
	return versionmanager.Download(response, dir, "go", filepath.Base(url), expectedSHA)
}
