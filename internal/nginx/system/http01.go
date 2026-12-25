package system

import (
	"fmt"
	"path/filepath"
	"strings"

	"snail_tool/internal/nginx/common"
	"snail_tool/internal/nginx/ssl"
	"snail_tool/internal/storage"
	"snail_tool/internal/ui"
)

func HTTP01Targets(v *ui.UI, domain string, remove bool) ([]common.HTTP01Target, error) {
	if !Installed() || !active() {
		return nil, nil
	}
	m, err := detect()
	if err != nil {
		return nil, err
	}
	c := console{manager: m, v: v}
	return c.http01Targets(domain, remove)
}

func (c console) http01Targets(domain string, remove bool) ([]common.HTTP01Target, error) {
	main, err := read(c.main)
	if err != nil {
		return nil, err
	}
	if !strings.Contains(main.Text, c.block("http")) {
		return nil, nil
	}
	files, err := c.list()
	if err != nil {
		return nil, err
	}
	root := ssl.AcmeWebroot
	// Do not loosen the permissions of the private ServerTool state directory.
	if filepath.Dir(root) == storage.DataDir {
		root = storage.DataDir + "-acme-webroot"
	}
	in := common.HTTP01Instance{Label: "系统 Nginx", LegacyRoot: ssl.AcmeWebroot, Dir: c.dir("common"), IncludeDir: common.SystemDir, Root: root, HostRoot: root, Port: 80,
		Save: func(edits []common.Edit) error {
			batch, err := changesFor(edits)
			if err != nil {
				return err
			}
			if !active() {
				return fmt.Errorf("系统 Nginx 未运行")
			}
			return c.save(batch)
		}}
	var inputs []common.Edit
	for _, f := range c.siteFiles(files) {
		if filepath.Dir(f.Path) == c.dir("http") {
			inputs = append(inputs, common.Edit{Path: f.Path, Before: f.Text, Exists: f.Exists})
		}
	}
	return in.Targets(inputs, domain, remove), nil
}
