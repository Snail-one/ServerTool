//go:build !linux

package ui

import (
	"fmt"
	"os"
)

func prepareInput(input *os.File, secret bool) (int, func(), error) {
	if !secret || input == nil {
		return 0, nil, nil
	}
	info, err := input.Stat()
	if err != nil {
		return 0, nil, err
	}
	if info.Mode()&os.ModeCharDevice != 0 {
		return 0, nil, fmt.Errorf("当前平台不支持隐藏终端输入")
	}
	return 0, nil, nil
}
