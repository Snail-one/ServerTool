package tcpdump

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"

	"snail_tool/internal/network/nettool"
	"snail_tool/internal/ui"
)

var tool = nettool.Tool{
	Label:          "tcpdump",
	Binary:         "tcpdump",
	Description:    "命令行数据包抓取",
	PermissionHint: "抓包需要 root 或 CAP_NET_RAW",
	DefaultPackage: "tcpdump",
	VersionArgs:    []string{"--version"},
	FilterHint:     "例如 tcp port 80、host 1.1.1.1",
	OutputExt:      ".pcap",
	AllowAny:       true,
	ValidateFilter: validateFilter,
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
	args := []string{"-i", options.Interface, "-nn"}
	if options.Count > 0 {
		args = append(args, "-c", strconv.Itoa(options.Count))
	}
	if options.Output != "" {
		args = append(args, "-w", options.Output)
	}
	if filter := strings.TrimSpace(options.Filter); filter != "" {
		tokens, err := splitFilter(filter)
		if err != nil {
			return nil, err
		}
		args = append(args, tokens...)
	}
	return args, nil
}

func validateFilter(expression string) error {
	_, err := splitFilter(expression)
	return err
}

func splitFilter(expression string) ([]string, error) {
	runes := []rune(expression)
	var tokens []string
	var current strings.Builder
	var quote rune
	started := false
	flush := func() {
		if started {
			tokens = append(tokens, current.String())
			current.Reset()
			started = false
		}
	}
	for index := 0; index < len(runes); index++ {
		char := runes[index]
		if quote != 0 {
			if char == '\\' && quote == '"' && index+1 < len(runes) {
				index++
				current.WriteRune(runes[index])
				started = true
				continue
			}
			if char == quote {
				quote = 0
				started = true
				continue
			}
			current.WriteRune(char)
			started = true
			continue
		}
		switch {
		case unicode.IsSpace(char):
			flush()
		case char == '\'' || char == '"':
			quote = char
			started = true
		case char == '\\':
			if index+1 >= len(runes) {
				return nil, fmt.Errorf("过滤表达式末尾不能是反斜杠")
			}
			index++
			current.WriteRune(runes[index])
			started = true
		default:
			current.WriteRune(char)
			started = true
		}
	}
	if quote != 0 {
		return nil, fmt.Errorf("过滤表达式引号未配对")
	}
	flush()
	if len(tokens) == 0 {
		return nil, fmt.Errorf("过滤表达式不能为空")
	}
	return tokens, nil
}
