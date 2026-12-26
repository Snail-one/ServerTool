package tshark

import (
	"strconv"
	"strings"

	"snail_tool/internal/network/nettool"
	"snail_tool/internal/ui"
)

var tool = nettool.Tool{
	Label:          "TShark",
	Binary:         "tshark",
	Description:    "Wireshark 命令行抓包与分析",
	PermissionHint: "抓包需要 root 或 CAP_NET_RAW / CAP_NET_ADMIN",
	DefaultPackage: "tshark",
	PackagesByManager: map[string][]string{
		"apt-get": {"tshark"},
		"apt":     {"tshark"},
		"apk":     {"tshark"},
		"dnf":     {"wireshark-cli"},
		"yum":     {"wireshark-cli"},
		"pacman":  {"wireshark-cli"},
		"zypper":  {"wireshark-cli"},
	},
	VersionArgs: []string{"--version"},
	FilterHint:  "例如 tcp port 443、host 1.1.1.1",
	OutputExt:   ".pcapng",
	BuildCaptureArgs: func(options nettool.CaptureOptions) ([]string, error) {
		return buildCaptureArgs(options)
	},
}

func Badge() string {
	return nettool.Badge(tool)
}

func Run(view *ui.UI) error {
	return nettool.Run(view, tool)
}

func buildCaptureArgs(options nettool.CaptureOptions) ([]string, error) {
	args := []string{"-i", options.Interface}
	if options.Count > 0 {
		args = append(args, "-c", strconv.Itoa(options.Count))
	}
	if options.Output != "" {
		args = append(args, "-w", options.Output)
	}
	if filter := strings.TrimSpace(options.Filter); filter != "" {
		args = append(args, "-f", filter)
	}
	return args, nil
}
