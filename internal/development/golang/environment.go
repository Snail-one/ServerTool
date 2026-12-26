package golang

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"snail_tool/internal/log"
	"snail_tool/internal/storage"
	"snail_tool/internal/system"
	"snail_tool/internal/ui"
)

var pathMarkers = storage.ConfigMarker("GO", "GO ENVIRONMENT")
var pathBegin, pathEnd = pathMarkers.Pair()

func PathBlock() storage.BlockMarker { return pathMarkers }

const (
	officialRoot = "/usr/local/go"
	pathBody     = `export PATH="/opt/go/current/bin:$PATH"`
)

func confirmOfficialInstallRemoval(view *ui.UI) (bool, error) {
	detected, err := officialMigrationState()
	if err != nil {
		return false, err
	}
	if !detected {
		return false, nil
	}
	confirmed, err := view.Confirm("检测到 /usr/local/go 或 ~/.bashrc 中的官方 Go 环境变量，是否清理并改用本工具安装？(y/N)：")
	if err != nil {
		return false, err
	}
	if !confirmed {
		log.Info("已取消操作，未修改 /usr/local/go 和 ~/.bashrc")
		return false, ui.ErrReturnToMenu
	}
	return true, nil
}

func finishOfficialInstallRemoval(remove bool) error {
	if !remove {
		return nil
	}
	return removeOfficialGoAndEnv()
}

func removeOfficialGoAndEnv() error {
	if err := removeOfficialInstall(officialRoot); err != nil {
		return err
	}
	account, err := system.CurrentTargetUser()
	if err != nil {
		return err
	}
	changed, err := cleanupOfficialGoBashrc(filepath.Join(account.Home, ".bashrc"))
	if err != nil {
		return err
	}
	if changed {
		if err := system.ChownPath(filepath.Join(account.Home, ".bashrc"), account, false); err != nil {
			return err
		}
		log.Info("已清理 ~/.bashrc 中引用 /usr/local/go 的 PATH 和 GOROOT")
	}
	ui.PrintSuccessCard("官方位置 Go 卸载完成",
		ui.CardField{Label: "安装位置", Value: officialRoot},
		ui.CardField{Label: "环境变量", Value: ui.Badge("已清理", true)},
	)
	return nil
}

func officialMigrationDetected() bool {
	detected, err := officialMigrationState()
	return err == nil && detected
}

func officialMigrationState() (bool, error) {
	if officialInstallDetected(officialRoot) {
		return true, nil
	}
	account, err := system.CurrentTargetUser()
	if err != nil {
		return false, err
	}
	content, err := os.ReadFile(filepath.Join(account.Home, ".bashrc"))
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return hasOfficialGoEnv(string(content)), nil
}

func hasOfficialGoEnv(content string) bool {
	_, changed := removeOfficialGoEnv(content)
	return changed
}

func cleanupOfficialGoBashrc(path string) (bool, error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	cleaned, changed := removeOfficialGoEnv(string(data))
	if !changed {
		return false, nil
	}
	if err := storage.AtomicWriteFile(path, []byte(cleaned), storage.AtomicWriteOptions{Mode: 0644}); err != nil {
		return false, err
	}
	return true, nil
}

func removeOfficialGoEnv(content string) (string, bool) {
	lines := strings.SplitAfter(content, "\n")
	kept := make([]string, 0, len(lines))
	changed := false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		candidate := trimmed
		if len(candidate) > len("export") && strings.HasPrefix(candidate, "export") &&
			(candidate[len("export")] == ' ' || candidate[len("export")] == '\t') {
			candidate = strings.TrimSpace(candidate[len("export"):])
		}
		equals := strings.IndexByte(candidate, '=')
		variable := ""
		if equals >= 0 {
			variable = strings.TrimSpace(candidate[:equals])
		}
		isGoAssignment := variable == "PATH" || variable == "GOROOT"
		if !strings.HasPrefix(trimmed, "#") && isGoAssignment && strings.Contains(candidate, "/usr/local/go") {
			value := strings.TrimSpace(candidate[equals+1:])
			quote := ""
			if len(value) >= 2 && (value[0] == '\'' || value[0] == '"') && value[len(value)-1] == value[0] {
				quote, value = value[:1], value[1:len(value)-1]
			}
			// Preserve compound commands and complex shell expressions verbatim.
			if !strings.ContainsAny(value, " \t;|&`\\()\"'") {
				if variable == "GOROOT" && value == "/usr/local/go" {
					changed = true
					continue
				}
				if variable == "PATH" {
					var paths []string
					removed := false
					for _, part := range strings.Split(value, ":") {
						if part == "/usr/local/go/bin" {
							removed = true
						} else {
							paths = append(paths, part)
						}
					}
					if removed {
						changed = true
						remaining := strings.Join(paths, ":")
						if remaining == "" || remaining == "$PATH" || remaining == "${PATH}" {
							continue
						}
						line = strings.Replace(line, candidate, variable+"="+quote+remaining+quote, 1)
					}
				}
			}
		}
		kept = append(kept, line)
	}
	return strings.Join(kept, ""), changed
}

func officialInstallDetected(root string) bool {
	return system.FileExists(filepath.Join(root, "bin", "go"))
}

func removeOfficialInstall(root string) error {
	if err := storage.CheckRemovalTree(root); err != nil {
		return err
	}
	if !officialInstallDetected(root) {
		return nil
	}
	if err := storage.RemovePathTree(root); err != nil {
		return fmt.Errorf("卸载官方位置 Go 失败: %w", err)
	}
	return nil
}

var toolsMarker = storage.ConfigMarker("GO TOOLS", "")

const toolsBody = `case ":$PATH:" in
    *":$HOME/go/bin:"*) ;;
    *) export PATH="$PATH:$HOME/go/bin" ;;
esac`

func configureTargetTools(view *ui.UI) error {
	account, err := system.CurrentTargetUser()
	if err != nil {
		return err
	}
	return promptToolsPath(view, account)
}

func promptToolsPath(view *ui.UI, account *system.Account) error {
	path := filepath.Join(account.Home, ".bashrc")
	data, _, err := storage.ReadRegularFile(path)
	if err != nil {
		return err
	}
	enable := !toolsMarker.Present(string(data))
	question := "在 ~/.bashrc 中将 ~/go/bin 加入 PATH"
	if !enable {
		question = "从 ~/.bashrc 移除本工具添加的 ~/go/bin 配置"
	}
	ok, err := view.Confirm(fmt.Sprintf("为用户 %s %s？(y/N)：", account.Name, question))
	if err != nil {
		return err
	}
	if !ok {
		return ui.ErrCancelAction
	}
	if err = setToolsPath(account, enable); err != nil {
		return err
	}
	log.Info("Go 工具 PATH 配置已更新，请重新登录后使用")
	return nil
}

func setToolsPath(account *system.Account, enable bool) error {
	path := filepath.Join(account.Home, ".bashrc")
	data, _, err := storage.ReadRegularFile(path)
	if err != nil {
		return err
	}
	content, err := toolsMarker.Normalize(string(data))
	if err != nil {
		return err
	}
	present := toolsMarker.Present(content)
	if present {
		_, tail, _ := strings.Cut(content, toolsMarker.Begin)
		body, _, _ := strings.Cut(tail, toolsMarker.End)
		if strings.TrimSpace(body) != toolsBody {
			return fmt.Errorf("Go 工具 PATH 区块已自定义，保留 %s", path)
		}
	}
	if present == enable {
		return nil
	}
	if enable {
		block := storage.FormatManagedBlock(toolsMarker.Begin, toolsBody, toolsMarker.End)
		content = storage.AppendBlock(content, block)
	} else {
		content, err = toolsMarker.Remove(content)
		if err != nil {
			return err
		}
	}
	return storage.AtomicWriteFile(path, []byte(content), storage.AtomicWriteOptions{Mode: 0644, Owner: &storage.FileOwner{UID: account.UID, GID: account.GID}})
}

// Only retire the original, unedited PATH block after system links are ready.
func cleanupManagedPath(path string) (bool, error) {
	data, exists, err := storage.ReadRegularFile(path)
	if err != nil || !exists {
		return false, err
	}
	content, err := pathMarkers.Normalize(string(data))
	if err != nil {
		return false, err
	}
	_, tail, found := strings.Cut(content, pathBegin)
	if !found {
		return false, nil
	}
	body, _, _ := strings.Cut(tail, pathEnd)
	if strings.TrimSpace(body) != pathBody {
		return false, fmt.Errorf("Go PATH 区块已自定义，保留 %s", path)
	}
	clean, err := pathMarkers.Remove(content)
	if err != nil {
		return false, err
	}
	return true, storage.AtomicWriteFile(path, []byte(clean), storage.AtomicWriteOptions{Mode: 0644})
}

func migrateTargetPath() {
	account, err := system.CurrentTargetUser()
	if err == nil {
		var changed bool
		changed, err = cleanupManagedPath(filepath.Join(account.Home, ".bashrc"))
		if changed && err == nil {
			log.Info("已移除旧版 Go PATH 区块，新终端将使用 /usr/local/bin")
		}
	}
	if err != nil {
		log.Warn("未清理旧版 Go PATH：", err)
	}
}

// CleanupEnvironment keeps installed Go versions and removes only the managed
// shell configuration and links that still point at this tool's installation.
func CleanupEnvironment(account *system.Account) error {
	return cleanupEnvironment(account, commandBinDir, currentLink)
}

func cleanupEnvironment(account *system.Account, binDir, current string) error {
	path := filepath.Join(account.Home, ".bashrc")
	if _, err := storage.CleanupManagedBlocks(path, pathMarkers, toolsMarker); err != nil {
		return err
	}
	return cleanupGoCommandLinks(binDir, current)
}
