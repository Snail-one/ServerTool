//go:build !linux

package ui

import (
	"fmt"
	"os"
)

type terminal struct {
	file        *os.File
	interrupted bool
	active      bool
	tty         bool
	resize      func(int)
}

func (t *terminal) Read(p []byte) (int, error) { return t.file.Read(p) }
func (t *terminal) ready(ms int) (bool, error) { return true, nil }
func (t *terminal) prepare(secret bool) (int, func(), error) {
	input := t.file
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

func columns() int { return 0 }
