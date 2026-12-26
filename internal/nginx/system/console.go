package system

import (
	"snail_tool/internal/nginx/common"
	"snail_tool/internal/ui"
)

type console struct {
	manager
	v        *ui.UI
	path     []string
	absolute bool
}

func (c console) page(parts ...string) {
	var segments []string
	if c.absolute {
		segments = append(segments, c.path...)
	} else {
		segments = append(segments, "Nginx", "系统 Nginx")
		segments = append(segments, c.path...)
	}
	segments = append(segments, parts...)
	ui.StartPage(segments...)
}

func (c console) child(parts ...string) console {
	next := c
	next.path = append(append([]string{}, c.path...), parts...)
	return next
}

type menuGroup struct {
	title string
	items []string
	hints []string
}

func (c console) confirm(label string) error { return common.Confirm(c.v, label) }
func (c console) pick(items []string) (int, error) {
	return common.Pick(c.v, items)
}
func (c console) pickPage(items []string, drawPage func()) (int, error) {
	return common.PickPage(c.v, items, drawPage)
}
func (c console) pickGroups(groups []menuGroup) (int, error) {
	converted := make([]common.MenuGroup, len(groups))
	for i, group := range groups {
		converted[i] = common.MenuGroup{Title: group.title, Items: group.items, Hints: group.hints}
	}
	return common.PickGroups(c.v, converted)
}
func (c console) pickGroupsPage(groups []menuGroup, drawPage func()) (int, error) {
	converted := make([]common.MenuGroup, len(groups))
	for i, group := range groups {
		converted[i] = common.MenuGroup{Title: group.title, Items: group.items, Hints: group.hints}
	}
	return common.PickGroupsPage(c.v, converted, drawPage)
}
func (c console) choose(total int) (int, error) { return common.Choose(c.v, total) }
func (c console) chooseDrawing(total int, draw func()) (int, error) {
	return common.ChooseDrawing(c.v, total, draw)
}
