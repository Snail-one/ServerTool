package update

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"snail_tool/internal/ui"
)

func TestUpdateChoices(t *testing.T) {
	projects, err := updateProjects([]composeLsProject{
		{"api", "exited(1), running(2)", "/srv/compose.yml,/etc/app/override.yml"},
		{"down", "exited(2)", "/srv/down.yml"},
		{"empty", "running(0)", "/srv/empty.yml"},
		{"not-live", "not running", "/srv/wrong.yml"},
		{"web", "running(1)", "/srv/web.yml"},
		{"db", "running", "/srv/db.yml"},
	})
	if err != nil || len(projects) != 3 {
		t.Fatalf("projects: %v %v", projects, err)
	}
	if projects[0].counts != "2/3" || projects[0].status != "部分运行" || projects[1].counts != "未知" || projects[2].counts != "1/1" {
		t.Fatal(projects)
	}
	for _, tc := range []struct {
		input string
		want  []updateProject
	}{
		{"1", projects[:1]}, {"A", projects}, {"3，1 3, 1", []updateProject{projects[0], projects[2]}},
	} {
		got, err := selectUpdates(tc.input, projects)
		if err != nil || !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("%q: %v %v", tc.input, got, err)
		}
	}
	for _, bad := range []string{"", " ", "1 0", "1,4", "1,,2", "1,", "a 2", "-1", "1.5"} {
		if got, err := selectUpdates(bad, projects); err == nil || got != nil {
			t.Fatalf("invalid choice %q accepted", bad)
		}
	}
}

func TestUpdateSelectionFlow(t *testing.T) {
	for _, r := range []Runtime{Docker, Podman} {
		t.Run(string(r), func(t *testing.T) {
			root := t.TempDir()
			trace := filepath.Join(root, "commands")
			file := filepath.Join(root, "compose file.yaml")
			extra := filepath.Join(root, "override.yaml")
			rows := []composeLsProject{
				{"web", "running", file},
				{"api", "running(2), exited(1)", file + "," + extra},
				{"db", "running(1)", file},
				{"builder", "running(1)", file},
				{"broken", "running(1)", file},
			}
			data, err := json.Marshal(rows)
			if err != nil {
				t.Fatal(err)
			}
			t.Setenv("PROJECTS", string(data))
			t.Setenv("TRACE", trace)
			t.Setenv("PATH", root)
			script := `#!/bin/sh
case "$*" in
 "compose version") ;;
 "compose config --help") echo --format ;;
 "compose ls --format json") echo "$PROJECTS" ;;
 *" ps --all -q") echo id; echo other ;;
 *" ps --status running -q") if [ "$3" != "db" ]; then echo id; fi ;;
 *" config --format json")
    case "$3" in
      builder) echo '{"services":{"web":{"image":"example"},"worker":{"build":{"context":"."}}}}' ;;
      broken) exit 1 ;;
      *) echo '{"services":{"app":{"image":"example"}}}' ;;
    esac ;;
 *" pull"|*" up -d --no-build --remove-orphans") printf '%s|' "$@" >> "$TRACE"; echo >> "$TRACE" ;;
 *) exit 2 ;;
esac
`
			if err := os.WriteFile(filepath.Join(root, string(r)), []byte(script), 0755); err != nil {
				t.Fatal(err)
			}
			for _, tc := range []struct {
				input  string
				cancel bool
				names  []string
			}{
				{"1\nn\n", true, nil}, {"a\n\n", true, nil}, {"1\nq\nq\n", true, nil},
				{"\n1,5\na\n0\n3\ny\n", false, []string{"web"}},
				{"1 3,1\ny\n", false, []string{"api", "web"}},
				{"a\nyes\n", false, []string{"api", "web"}},
			} {
				t.Run(tc.input, func(t *testing.T) {
					if err := os.WriteFile(trace, nil, 0600); err != nil {
						t.Fatal(err)
					}
					f, err := os.CreateTemp(root, "input")
					if err != nil {
						t.Fatal(err)
					}
					defer f.Close()
					if _, err = f.WriteString(tc.input + "parent\n"); err != nil {
						t.Fatal(err)
					}
					if _, err = f.Seek(0, 0); err != nil {
						t.Fatal(err)
					}
					stdin := os.Stdin
					os.Stdin = f
					view := ui.New()
					os.Stdin = stdin
					err = r.Run(view)
					if tc.cancel && !errors.Is(err, ui.ErrReturnToMenu) || !tc.cancel && err != nil {
						t.Fatalf("run: %v", err)
					}
					if next, err := view.ReadLine(); err != nil || next != "parent" {
						t.Fatalf("unexpected input %q %v", next, err)
					}
					var want string
					for _, name := range tc.names {
						prefix := "compose|-p|" + name + "|-f|" + file + "|"
						if name == "api" {
							prefix += "-f|" + extra + "|"
						}
						want += prefix + "pull|\n" + prefix + "up|-d|--no-build|--remove-orphans|\n"
					}
					got, err := os.ReadFile(trace)
					if err != nil || strings.TrimSpace(string(got)) != strings.TrimSpace(want) {
						t.Fatalf("executed %q, want %q, err=%v", got, want, err)
					}
				})
			}
		})
	}
}

func TestBuildCheckBeforeSelectionAndExecution(t *testing.T) {
	root := t.TempDir()
	bin := filepath.Join(root, "compose")
	trace := filepath.Join(root, "unexpected")
	t.Setenv("TRACE", trace)
	script := `#!/bin/sh
case "$*" in
 *"config --format json") echo "$CONFIG" ;;
 *"ps --status running -q") echo id ;;
 *) echo "$*" >>"$TRACE"; exit 1 ;;
esac
`
	if err := os.WriteFile(bin, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	cmd := ComposeCommand{Name: bin, ConfigFormatJSON: true}
	projects := []updateProject{{name: "api", dir: root, counts: "1/1"}}
	t.Setenv("CONFIG", `{"services":{"api":{"image":"example"}}}`)
	eligible, skipped := checkBuilds(cmd, projects)
	if len(eligible) != 1 || len(skipped) != 0 {
		t.Fatal(eligible, skipped)
	}
	t.Setenv("CONFIG", `{"services":{"api":{"image":"example","build":"."}}}`)
	if ran, err := updateComposeDir(eligible[0].command(cmd), root); err != nil || ran {
		t.Fatalf("changed project ran: %t %v", ran, err)
	}
	if got, skip := checkBuilds(cmd, projects); len(got) != 0 || len(skip) != 1 || !strings.Contains(skip[0], "build") {
		t.Fatal(got, skip)
	}
	for _, raw := range []string{"", "{}", "null", "invalid"} {
		t.Setenv("CONFIG", raw)
		if reason := buildSkipReason(cmd, root); !strings.Contains(reason, "无法检测") {
			t.Fatalf("invalid config %q: %q", raw, reason)
		}
	}
	cmd.ConfigFormatJSON = false
	if reason := buildSkipReason(cmd, root); !strings.Contains(reason, "不支持") {
		t.Fatal(reason)
	}
	if _, err := os.Stat(trace); !os.IsNotExist(err) {
		t.Fatal("unexpected modifying command")
	}
}
