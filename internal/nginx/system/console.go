package system

import (
	"snail_tool/internal/nginx/common"
	"snail_tool/internal/ui"
)

type console struct {
	manager
	v *ui.UI
}

type menuGroup struct {
	title string
	items []string
}

func (c console) confirm(label string) error { return common.Confirm(c.v, label) }
func (c console) pick(items []string) (int, error) {
	return common.Pick(c.v, items)
}
func (c console) pickGroups(groups []menuGroup) (int, error) {
	converted := make([]common.MenuGroup, len(groups))
	for i, group := range groups {
		converted[i] = common.MenuGroup{Title: group.title, Items: group.items}
	}
	return common.PickGroups(c.v, converted)
}
func (c console) choose(total int) (int, error) { return common.Choose(c.v, total) }
