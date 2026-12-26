package system

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"snail_tool/internal/nginx/common"
)

func TestFormatSystemListeners(t *testing.T) {
	items, scope := formatSystemListeners([]common.Listen{
		{Port: 80},
		{Port: 80, Addr: "[::]"},
		{Port: 443, SSL: true},
		{Port: 443, Addr: "[::]", SSL: true},
		{Port: 3306},
		{Port: 53, UDP: true},
		{Port: 8080, Addr: "127.0.0.1"},
	})
	want := []string{
		"53/udp",
		"80/tcp",
		"443/tcp",
		"3306/tcp",
		"127.0.0.1:8080/tcp",
	}
	if !reflect.DeepEqual(items, want) {
		t.Fatalf("listener items = %q, want %q", items, want)
	}
	if scope != "所有接口及 127.0.0.1" {
		t.Fatalf("listener scope = %q", scope)
	}
}

func TestSystemFieldsShowsListeningPorts(t *testing.T) {
	m := fixture(t)
	bin := t.TempDir()
	script := `#!/bin/sh
case "$1" in
-v) echo "nginx version: nginx/1.26.3" >&2 ;;
-T)
  if [ -n "$FAIL_T" ]; then
    echo "nginx: configuration file test failed" >&2
    exit 1
  fi
  printf '%s\n' \
    'events {}' \
    'http {' \
    '    server {' \
    '        listen 80;' \
    '        listen [::]:80;' \
    '        listen 443 ssl;' \
    '        listen [::]:443 ssl;' \
    '    }' \
    '}'
  ;;
esac
exit 0
`
	if err := os.WriteFile(filepath.Join(bin, "nginx"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)

	fields := systemFields(m, true)
	var summary, scope string
	var rows []string
	for index, field := range fields {
		if field.Label == "监听端口" {
			summary = field.Value
			for _, row := range fields[index+1:] {
				if row.Label != "" {
					break
				}
				rows = append(rows, row.Value)
			}
		}
		if field.Label == "监听地址" {
			scope = field.Value
		}
	}
	if summary != "2 项" || scope != "所有接口" {
		t.Fatalf("listen fields summary=%q scope=%q fields=%+v", summary, scope, fields)
	}
	wantRows := []string{"├─ 80/tcp", "└─ 443/tcp"}
	if !reflect.DeepEqual(rows, wantRows) {
		t.Fatalf("listen rows = %q, want %q", rows, wantRows)
	}

	t.Setenv("FAIL_T", "1")
	failed := systemListenFields(m)
	if len(failed) != 1 || failed[0].Label != "监听端口" || failed[0].Value != "检测失败" || !strings.Contains(failed[0].Detail, "检查配置") {
		t.Fatalf("failed listen fields = %+v", failed)
	}
}
