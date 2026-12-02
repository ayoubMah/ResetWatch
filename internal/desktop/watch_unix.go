//go:build linux || darwin

package desktop

import (
	"os"
	"path/filepath"
	"strings"

	"resetwatch/internal/codex"
)

func resolveWatchCommand(home string) (watchCommand, error) {
	command := watchCommand{home: home}
	var err error
	command.executable, err = os.Executable()
	if err != nil {
		return watchCommand{}, err
	}
	if bin, err := codex.Find(); err == nil {
		command.codexBin, err = filepath.Abs(bin)
		if err != nil {
			return watchCommand{}, err
		}
	}
	if codexHome := os.Getenv("CODEX_HOME"); codexHome != "" {
		command.codexHome, err = filepath.Abs(codexHome)
		if err != nil {
			return watchCommand{}, err
		}
	}
	var path []string
	for _, entry := range filepath.SplitList(os.Getenv("PATH")) {
		if filepath.IsAbs(entry) {
			path = append(path, entry)
		}
	}
	command.path = strings.Join(path, ":")
	return command, nil
}
