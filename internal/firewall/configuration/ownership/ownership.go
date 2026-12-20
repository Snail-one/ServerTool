package ownership

import (
	"os"
	"strings"

	"snail_tool/internal/firewall/configuration"
	"snail_tool/internal/ui"
)

func HasManagedConfig(content string) bool {
	for _, m := range configuration.ManagedBlocks() {
		if m.Present(content) {
			return true
		}
	}
	return false
}

// Field reports configuration metadata, independent of kernel activation and
// synchronization. A matching table name alone does not establish ownership.
func Field(data []byte, fileErr error) ui.CardField {
	field := ui.CardField{Label: "工具接管", Value: "未接管"}
	if os.IsNotExist(fileErr) {
		field.Value = "未接管（配置不存在）"
		return field
	}
	if fileErr != nil {
		field.Value, field.Detail = "无法判断", fileErr.Error()
		return field
	}
	content, err := configuration.NormalizeMarkers(string(data))
	if err != nil {
		field.Value = "标记异常"
		return field
	}
	if !HasManagedConfig(content) {
		return field
	}
	field.Value = "部分接管"
	mainStart := strings.Index(content, configuration.ManagedBegin)
	mainEnd := strings.Index(content, configuration.ManagedEnd) + len(configuration.ManagedEnd)
	if mainStart >= 0 {
		outside, err := configuration.Tokens(content[:mainStart] + content[mainEnd:])
		if err == nil && len(outside) == 0 {
			field.Value = "已接管"
		}
	}
	return field
}
