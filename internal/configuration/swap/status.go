package swap

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"unicode"

	"snail_tool/internal/ui"
)

type swapEntry struct {
	path     string
	kind     string
	totalKiB uint64
	usedKiB  uint64
	priority int64
}

var swapPathEscapes = strings.NewReplacer(`\040`, " ", `\134`, `\`)

func activeSwaps() ([]swapEntry, error) {
	data, err := os.ReadFile("/proc/swaps")
	if err != nil {
		return nil, fmt.Errorf("读取当前 Swap 失败: %w", err)
	}
	return parseActiveSwaps(string(data))
}

// ActiveFilePaths lists the active file-backed swap areas reported by the kernel.
func ActiveFilePaths() ([]string, error) {
	entries, err := activeSwaps()
	if err != nil {
		return nil, err
	}
	var paths []string
	for _, entry := range entries {
		if entry.kind == "file" {
			paths = append(paths, entry.path)
		}
	}
	return paths, nil
}

func parseActiveSwaps(data string) ([]swapEntry, error) {
	header, rows, _ := strings.Cut(data, "\n")
	if strings.Join(strings.Fields(header), " ") != "Filename Type Size Used Priority" {
		return nil, fmt.Errorf("Swap 信息表头无效")
	}
	var entries []swapEntry
	for row := range strings.SplitSeq(rows, "\n") {
		fields := strings.FieldsFunc(row, func(r rune) bool { return r == ' ' || r == '\t' })
		if len(fields) == 0 {
			continue
		}
		if len(fields) != 5 {
			return nil, fmt.Errorf("第 %d 条 Swap 记录格式无效", len(entries)+1)
		}
		total, totalErr := strconv.ParseUint(fields[2], 10, 64)
		used, usedErr := strconv.ParseUint(fields[3], 10, 64)
		priority, priorityErr := strconv.ParseInt(fields[4], 10, 64)
		if totalErr != nil || usedErr != nil || priorityErr != nil || used > total {
			return nil, fmt.Errorf("第 %d 条 Swap 记录的容量、用量或优先级无效", len(entries)+1)
		}
		path := swapPathEscapes.Replace(fields[0])
		if strings.IndexFunc(path, func(r rune) bool { return !unicode.IsGraphic(r) }) >= 0 {
			path = strconv.QuoteToGraphic(path)
		}
		entries = append(entries, swapEntry{
			path:     path,
			kind:     fields[1],
			totalKiB: total,
			usedKiB:  used,
			priority: priority,
		})
	}
	return entries, nil
}

func printSwapInfo(entries []swapEntry) {
	var total, used uint64
	var files, devices int
	status := "未启用"
	if len(entries) > 0 {
		status = "已启用"
	}
	details := make([]ui.CardField, 0, len(entries))
	for _, entry := range entries {
		total += entry.totalKiB
		used += entry.usedKiB
		kind := entry.kind
		switch kind {
		case "file":
			kind = "Swap 文件"
			files++
		case "partition":
			kind = "Swap 分区或块设备"
			devices++
		}
		details = append(details, ui.CardField{
			Label: entry.path,
			Value: fmt.Sprintf("%s · 优先级 %d", kind, entry.priority),
			Detail: fmt.Sprintf("容量 %s · 已用 %s · 剩余 %s", formatSwapSize(entry.totalKiB),
				formatSwapSize(entry.usedKiB), formatSwapSize(entry.totalKiB-entry.usedKiB)),
		})
	}
	usage := "0.0%"
	if total != 0 {
		usage = fmt.Sprintf("%.1f%%", float64(used)*100/float64(total))
	}
	ui.PrintInfoCard("Swap 概览",
		ui.CardField{Label: "当前状态", Value: status},
		ui.CardField{Label: "已启用数量", Value: strconv.Itoa(len(entries))},
		ui.CardField{Label: "Swap 文件", Value: strconv.Itoa(files)},
		ui.CardField{Label: "Swap 分区或块设备", Value: strconv.Itoa(devices)},
		ui.CardField{Label: "总容量", Value: formatSwapSize(total)},
		ui.CardField{Label: "已用容量", Value: formatSwapSize(used)},
		ui.CardField{Label: "剩余容量", Value: formatSwapSize(total - used)},
		ui.CardField{Label: "使用率", Value: usage},
	)
	if len(details) > 0 {
		fmt.Println()
		ui.PrintInfoCard("Swap 明细", details...)
	}
}

func formatSwapSize(kib uint64) string {
	switch {
	case kib == 0:
		return "0 B"
	case kib < 1<<10:
		return fmt.Sprintf("%d KiB", kib)
	case kib < 1<<20:
		return fmt.Sprintf("%.2f MiB", float64(kib)/(1<<10))
	case kib < 1<<30:
		return fmt.Sprintf("%.2f GiB", float64(kib)/(1<<20))
	default:
		return fmt.Sprintf("%.2f TiB", float64(kib)/(1<<30))
	}
}
