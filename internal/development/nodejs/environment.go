package nodejs

import (
	"path/filepath"

	"snail_tool/internal/storage"
	"snail_tool/internal/system"
)

var npmMarker = storage.ConfigMarker("NODEJS", "")

const npmBody = `if [[ "$(command -v node)" == /usr/local/bin/node && "$(readlink /usr/local/bin/node)" == /opt/nodejs/current/bin/node ]]; then
    if [[ "$(readlink /opt/nodejs/current)" =~ ^/opt/nodejs/(v[0-9]+)\. ]]; then
        export NPM_CONFIG_PREFIX="$HOME/.local/share/nodejs/${BASH_REMATCH[1]}"
        case ":$PATH:" in
            *":$NPM_CONFIG_PREFIX/bin:"*) ;;
            *) export PATH="$NPM_CONFIG_PREFIX/bin:$PATH" ;;
        esac
    fi
fi`

func writeNPM(account *system.Account) error {
	path := filepath.Join(account.Home, ".bashrc")
	data, _, err := storage.ReadRegularFile(path)
	if err != nil {
		return err
	}
	clean, err := npmMarker.Remove(string(data))
	if err != nil {
		return err
	}
	block := storage.FormatManagedBlock(npmMarker.Begin, npmBody, npmMarker.End)
	return storage.AtomicWriteFile(path, []byte(storage.AppendBlock(clean, block)), storage.AtomicWriteOptions{Mode: 0644, Owner: &storage.FileOwner{UID: account.UID, GID: account.GID}})
}

func CleanupEnvironment(account *system.Account) error {
	if _, err := storage.CleanupManagedBlocks(filepath.Join(account.Home, ".bashrc"), npmMarker); err != nil {
		return err
	}
	return systemNode.clearLinks()
}
