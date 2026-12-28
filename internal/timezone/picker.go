package timezone

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"snail_tool/internal/input"
	"snail_tool/internal/ui"
)

const PageSize = 20

func Pick(view *ui.UI, zones []string, system, entered string, showPage func(string)) (string, error) {
	if len(zones) == 0 {
		return "", fmt.Errorf("系统没有可用时区")
	}
	if system == "" {
		system = zones[0]
	}
	matched := ""
	for _, zone := range zones {
		if zone == entered {
			matched = entered
			break
		}
	}
	chosen := system
	if matched != "" {
		chosen = matched
	}
	page := timezonePage(zones, chosen)
	query := ""
	notice := ""
	for {
		list := zones
		if query != "" {
			list = Match(zones, query)
		}
		pageCount := 0
		if len(list) > 0 {
			pageCount = (len(list) + PageSize - 1) / PageSize
		}
		if pageCount == 0 {
			page = 0
		} else if page >= pageCount {
			page = pageCount - 1
		}
		start, end := 0, 0
		if pageCount > 0 {
			start = page * PageSize
			end = start + PageSize
			if end > len(list) {
				end = len(list)
			}
		}
		showPage("选择时区")
		fmt.Println(ui.PrimaryBoldText(timezonePageTitle(query, page, pageCount, len(list))))
		if notice != "" {
			fmt.Println(ui.WarningText(notice))
			notice = ""
		}
		ui.MenuSection("时区列表")
		for index, zone := range list[start:end] {
			key := strconv.Itoa(index + 1)
			hint := timezoneHint(zone, system, matched)
			if hint == "" {
				hint = "选择该时区"
			}
			ui.MenuOptionHint(key, zone, hint)
		}
		fmt.Println()
		if page+1 < pageCount || page > 0 || query != "" {
			ui.MenuSection("快捷操作")
		}
		if page+1 < pageCount {
			ui.MenuShortcutHint("n", "下一页", "查看下一页时区")
		}
		if page > 0 {
			ui.MenuShortcutHint("p", "上一页", "返回上一页时区")
		}
		if query != "" {
			ui.MenuShortcutHint("c", "清除搜索", "清除搜索条件，恢复完整时区列表")
		}
		ui.MenuExit("0/q", "返回上一步")
		raw, err := view.Ask(timezoneChoicePrompt(system, matched, query))
		if err != nil {
			return "", err
		}
		if ui.IsReturnChoice(raw) {
			return "", ui.ErrReturnToMenu
		}
		if strings.TrimSpace(raw) == "" {
			if query != "" && len(list) > 0 {
				return list[0], nil
			}
			return chosen, nil
		}
		switch strings.ToLower(strings.TrimSpace(raw)) {
		case "n":
			if page+1 < pageCount {
				page++
				continue
			}
		case "p":
			if page > 0 {
				page--
				continue
			}
		case "c", "清除":
			if query != "" {
				query = ""
				page = timezonePage(zones, chosen)
				continue
			}
			notice = "当前没有搜索"
			continue
		default:
			if digitsOnly(raw) {
				index, parseErr := input.Number(raw, 1, end-start)
				if parseErr == nil {
					return list[start+index-1], nil
				}
				break
			}
			if found := Match(zones, raw); len(found) > 0 {
				query = strings.TrimSpace(raw)
				page = 0
				continue
			}
			notice = "没有匹配的时区"
			continue
		}
		notice = "无效选项，请重新输入"
	}
}

func timezonePageTitle(query string, page, pageCount, count int) string {
	if pageCount == 0 {
		pageCount = 1
	}
	if query == "" {
		return fmt.Sprintf("系统支持的时区（第 %d/%d 页，共 %d 个）", page+1, pageCount, count)
	}
	return fmt.Sprintf("时区搜索「%s」（第 %d/%d 页，匹配 %d 个）", query, page+1, pageCount, count)
}

func timezoneChoicePrompt(system, matched, query string) string {
	if query != "" {
		return "请选择时区（搜索 " + query + "，回车使用第一个匹配，n/p 翻页，c 清除，0/q 返回）："
	}
	if matched != "" {
		return "请选择时区（回车使用已输入的 " + matched + "，输入关键字搜索，n/p 翻页，0/q 返回）："
	}
	if system != "" {
		return "请选择时区（回车使用系统时区，输入关键字搜索，n/p 翻页，0/q 返回）："
	}
	return "请选择时区（输入关键字搜索，n/p 翻页，0/q 返回）："
}

func digitsOnly(raw string) bool {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return false
	}
	for _, char := range raw {
		if char < '0' || char > '9' {
			return false
		}
	}
	return true
}

func Match(zones []string, query string) []string {
	tokens := timezoneQueryTokens(query)
	if len(tokens) == 0 {
		return nil
	}
	type hit struct {
		zone  string
		score int
		exact bool
	}
	hits := make([]hit, 0, len(zones))
	for _, zone := range zones {
		score, ok := scoreTimezone(zone, tokens)
		if ok {
			hits = append(hits, hit{zone: zone, score: score, exact: strings.EqualFold(zone, strings.TrimSpace(query))})
		}
	}
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].exact != hits[j].exact {
			return hits[i].exact
		}
		return hits[i].score > hits[j].score
	})
	matched := make([]string, len(hits))
	for index, item := range hits {
		matched[index] = item.zone
	}
	return matched
}

func timezoneQueryTokens(query string) []string {
	return strings.FieldsFunc(strings.ToLower(strings.TrimSpace(query)), func(char rune) bool {
		return char == ' ' || char == '/' || char == '_' || char == '-' || char == ','
	})
}

func scoreTimezone(zone string, tokens []string) (int, bool) {
	if len(tokens) == 0 {
		return 0, false
	}
	lower := strings.ToLower(zone)
	segments := strings.FieldsFunc(lower, func(char rune) bool {
		return char == '/' || char == '_' || char == '-'
	})
	compact := strings.NewReplacer("/", "", "_", "", "-", "").Replace(lower)
	total := 0
	for _, token := range tokens {
		score, ok := scoreTimezoneToken(lower, compact, segments, token)
		if !ok {
			return 0, false
		}
		total += score
	}
	if shorter := 40 - len(zone); shorter > 0 {
		total += shorter
	}
	return total, true
}

func scoreTimezoneToken(lower, compact string, segments []string, token string) (int, bool) {
	if token == "" {
		return 0, false
	}
	if token == lower {
		return 1000, true
	}
	for _, segment := range segments {
		if segment == token {
			return 800, true
		}
	}
	for _, segment := range segments {
		if strings.HasPrefix(segment, token) {
			return 600, true
		}
	}
	if strings.Contains(lower, token) || strings.Contains(compact, token) {
		return 400, true
	}
	if len(token) >= 2 && subsequence(compact, token) {
		return 200, true
	}
	return 0, false
}

func subsequence(text, token string) bool {
	if token == "" || len(token) > len(text) {
		return false
	}
	from := 0
	for index := 0; index < len(token); index++ {
		next := strings.IndexByte(text[from:], token[index])
		if next < 0 {
			return false
		}
		from += next + 1
	}
	return true
}

func timezonePage(zones []string, zone string) int {
	for index, item := range zones {
		if item == zone {
			return index / PageSize
		}
	}
	return 0
}

func timezoneHint(zone, system, entered string) string {
	var marks []string
	if zone == system {
		marks = append(marks, "系统时区")
	}
	if entered != "" && zone == entered {
		marks = append(marks, "已输入")
	}
	return strings.Join(marks, " · ")
}
