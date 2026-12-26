package nodejs

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"strings"
	"time"

	"snail_tool/internal/development/internal/versionmanager"
)

func checksum(url, name string) (string, error) {
	resp, err := get(url, 30*time.Second)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	scanner := bufio.NewScanner(io.LimitReader(resp.Body, 2<<20))
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) == 2 && fields[1] == name {
			if digest, err := hex.DecodeString(fields[0]); err == nil && len(digest) == sha256.Size {
				return fields[0], nil
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return "", err
	}
	return "", fmt.Errorf("官方校验清单缺少 %s 的有效 SHA-256", name)
}

func download(url, name, dir string) error {
	fileName := name + ".tar.gz"
	expected, err := checksum(url+"SHASUMS256.txt", fileName)
	if err != nil {
		return err
	}
	resp, err := get(url+fileName, 30*time.Minute)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return versionmanager.Download(resp, dir, name, fileName, expected)
}
