package container

import (
	"os"
	"path/filepath"
	"testing"

	"snail_tool/internal/nginx/common"
)

func TestContainerListSourcesAndOrder(t *testing.T) {
	fallbackFixture(t, "docker")
	dir := filepath.Join(containerDataRoot, "conf.d")
	for _, name := range []string{"default.conf", common.UpgradeFilename, "a-manual.conf", "snail-custom.conf"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("# manual"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	for _, s := range []containerSite{
		{Domain: "app.example.com", Target: "8080"},
		{Domain: "blog.example.com"},
		{Domain: "cloud.example.com", Target: "3000", Local: common.Overrides{Buffer: true}},
	} {
		text, err := s.render()
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(containerConfPath(s.Domain), []byte(text), 0644); err != nil {
			t.Fatal(err)
		}
	}
	list, err := containerSiteConfigs()
	if err != nil || list.managed != 3 || len(list.rows) != 5 || len(list.paths) != 5 {
		t.Fatal(err, list)
	}
	for i, want := range []string{"公共配置", "独立配置", "部分独立", "待核对", "待核对"} {
		row := list.rows[i]
		if row.Source != want {
			t.Fatal(row)
		}
		path := containerConfPath(row.Name)
		if i >= list.managed {
			path = filepath.Join(dir, row.Name)
		}
		if list.paths[i] != path {
			t.Fatal(row, list.paths[i])
		}
	}
}
