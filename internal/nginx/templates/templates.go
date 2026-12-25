package templates

import (
	"embed"
	"text/template"
)

//go:embed *.conf *.tmpl legacy/*.tmpl
var files embed.FS

var Split = template.Must(template.ParseFS(files, "legacy/split.tmpl"))
var Proxy = template.Must(template.ParseFS(files, "proxy.conf.tmpl"))

func Default(name string) string {
	b, err := files.ReadFile(name)
	if err != nil {
		panic(err)
	}
	return string(b)
}
