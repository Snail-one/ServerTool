package common

import (
	"fmt"
	"strconv"
	"strings"
)

// The zero value inherits all three settings. Explicit defaults remain pinned
// when the administrator later changes the shared files.
type Overrides struct {
	Size, Timeout, Buffer bool
}

func OverrideNumber(f *Form, label string, current, inherited, min, max int, local bool) (int, bool) {
	def := "继承"
	if local || current != inherited {
		def = strconv.Itoa(current)
	}
	value := f.Ask(label+"（- 继承公共配置）", def)
	if f.Err != nil {
		return current, local
	}
	if value == "" || value == "继承" {
		return inherited, false
	}
	if value == "=0" {
		value = "0"
	}
	n, err := strconv.Atoi(value)
	if err != nil || n < min || n > max {
		f.Err = fmt.Errorf("%s 数值无效", label)
		return current, local
	}
	return n, true
}

func OverrideBuffer(f *Form, current, local bool) (bool, bool) {
	def := "继承"
	if current {
		def = "on"
	} else if local {
		def = "off"
	}
	value := strings.ToLower(f.Ask("响应缓冲（on/off，- 继承公共配置）", def))
	if f.Err != nil {
		return current, local
	}
	switch value {
	case "on", "y", "yes":
		return true, true
	case "off", "n", "no":
		return false, true
	case "", "继承":
		return false, false
	default:
		f.Err = fmt.Errorf("请输入 on、off 或 -")
		return current, local
	}
}
