package docker

import (
	"errors"
	"os"
	"testing"

	"snail_tool/internal/ui"
)

func TestStatusFieldsIncludeLogAndProxy(t *testing.T) {
	fields := statusFields(
		"Docker",
		"json-file，100m × 3",
		"http://admin:******@127.0.0.1:7890/",
		"HTTP http://192.168.1.100:7890",
	)
	if len(fields) != 4 {
		t.Fatalf("fields = %#v", fields)
	}
	if fields[0].Label != "当前运行时" || fields[0].Value != "Docker" {
		t.Fatalf("runtime field = %#v", fields[0])
	}
	if fields[1].Label != "容器日志" || fields[1].Value != "json-file，100m × 3" {
		t.Fatalf("log field = %#v", fields[1])
	}
	if fields[2].Label != "服务代理" || fields[2].Value != "http://admin:******@127.0.0.1:7890/" {
		t.Fatalf("proxy field = %#v", fields[2])
	}
	if fields[3].Label != "构建与容器代理" || fields[3].Value != "HTTP http://192.168.1.100:7890" {
		t.Fatalf("client proxy field = %#v", fields[3])
	}
}

func TestUninstallLabelKeepsDockerServiceDetail(t *testing.T) {
	if got := uninstallLabel("Docker"); got != "Docker 卸载" {
		t.Fatalf("docker label = %q", got)
	}
	if got := uninstallLabel("Docker（服务异常：daemon 不可达）"); got != "Docker 卸载（服务异常：daemon 不可达）" {
		t.Fatalf("abnormal docker label = %q", got)
	}
}

func TestInstallConfirmationNavigation(t *testing.T) {
	for _, tc := range []struct {
		answer string
		want   error
	}{
		{"q", errBackToInstallMethods}, {"0", errBackToInstallMethods}, {"", ui.ErrReturnToMenu}, {"n", ui.ErrReturnToMenu}, {"y", nil},
	} {
		t.Run(tc.answer, func(t *testing.T) {
			input, err := os.CreateTemp(t.TempDir(), "input")
			if err != nil {
				t.Fatal(err)
			}
			defer input.Close()
			if _, err := input.WriteString(tc.answer + "\nnext\n"); err != nil {
				t.Fatal(err)
			}
			if _, err := input.Seek(0, 0); err != nil {
				t.Fatal(err)
			}
			old := os.Stdin
			os.Stdin = input
			view := ui.New()
			os.Stdin = old
			ok, err := confirmInstall(view, "确认安装？")
			if !errors.Is(err, tc.want) || ok != (tc.want == nil) {
				t.Fatalf("confirmed=%v err=%v", ok, err)
			}
			if next, err := view.ReadLine(); err != nil || next != "next" {
				t.Fatalf("unexpected input %q: %v", next, err)
			}
		})
	}
}
