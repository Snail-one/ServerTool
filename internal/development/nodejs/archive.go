package nodejs

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"snail_tool/internal/ui"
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
	file, err := os.CreateTemp(dir, "download-*")
	if err != nil {
		return err
	}
	defer file.Close()
	hash := sha256.New()
	if _, err = ui.CopyWithProgress(io.MultiWriter(file, hash), resp.Body, os.Stdout, "下载 "+fileName, resp.ContentLength); err != nil {
		return err
	}
	if !strings.EqualFold(hex.EncodeToString(hash.Sum(nil)), expected) {
		return errors.New("Node.js 归档 SHA-256 校验失败")
	}
	if _, err = file.Seek(0, io.SeekStart); err != nil {
		return err
	}
	return extract(file, dir, name)
}

func extract(file io.Reader, dir, name string) error {
	gz, err := gzip.NewReader(file)
	if err != nil {
		return err
	}
	defer gz.Close()
	if err = os.Mkdir(filepath.Join(dir, name), 0755); err != nil {
		return err
	}
	root, err := os.OpenRoot(filepath.Join(dir, name))
	if err != nil {
		return err
	}
	defer root.Close()
	reader := tar.NewReader(gz)
	// Create npm and npx links last so no archive writes follow a symlink.
	var links []*tar.Header
	for {
		h, err := reader.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if strings.TrimSuffix(h.Name, "/") == name && h.Typeflag == tar.TypeDir {
			continue
		}
		rel, ok := strings.CutPrefix(h.Name, name+"/")
		if !ok || !filepath.IsLocal(rel) || filepath.Clean(rel) != strings.TrimSuffix(rel, "/") {
			return fmt.Errorf("无效归档路径 %q", h.Name)
		}
		if err = root.MkdirAll(filepath.Dir(rel), 0755); err != nil {
			return err
		}
		switch h.Typeflag {
		case tar.TypeDir:
			err = root.MkdirAll(rel, 0755)
		case tar.TypeReg:
			out, openErr := root.OpenFile(rel, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644|os.FileMode(h.Mode)&0111)
			if openErr != nil {
				return openErr
			}
			_, copyErr := io.Copy(out, reader)
			err = errors.Join(copyErr, out.Close())
		case tar.TypeSymlink:
			if filepath.IsAbs(h.Linkname) || !filepath.IsLocal(filepath.Join(filepath.Dir(rel), h.Linkname)) {
				return fmt.Errorf("无效归档链接 %q", h.Linkname)
			}
			h.Name = rel
			links = append(links, h)
		default:
			return fmt.Errorf("不支持的归档项 %q", h.Name)
		}
		if err != nil {
			return err
		}
	}
	for _, h := range links {
		if err = root.Symlink(h.Linkname, h.Name); err != nil {
			return err
		}
		if _, err = root.Stat(h.Name); err != nil {
			return err
		}
	}
	return nil
}
