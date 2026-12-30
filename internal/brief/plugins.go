package brief

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"agent-desk/internal/config"
)

// The folder of a skill of a plugin, and the one of the plugin, which no link of the skill may leave.
func inPlugin(home, plugin, skill string) (dir, within string, err error) {
	places, err := foldersOf(home, plugin)
	if err != nil {
		return "", "", err
	}
	if len(places) == 0 {
		return "", "", useless(fmt.Sprintf("the plugin %s is not installed", plugin))
	}
	for _, place := range places {
		dir := filepath.Join(place, "skills", skill)
		info, err := stat(filepath.Join(dir, "SKILL.md"))
		if err != nil {
			return "", "", err
		}
		if info != nil {
			within, err := filepath.EvalSymlinks(place)
			return dir, within, err
		}
	}
	return "", "", useless(fmt.Sprintf("the plugin %s has no skill called %s", plugin, skill))
}

func pluginsIn(home string) string { return filepath.Join(home, ".claude", "plugins") }

func readJSON(path ...string) (config.Object, error) {
	raw, err := os.ReadFile(filepath.Join(path...))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return config.ReadObject(raw)
}

// Where Claude Code has each plugin, by its id, `plugin@marketplace`.
func installed(home string) (config.Object, error) {
	o, err := readJSON(pluginsIn(home), "installed_plugins.json")
	return config.Field[config.Object](o, "plugins"), err
}

// The folders of a plugin in the version installed now, the ones for all the folders of the owner first.
func foldersOf(home, plugin string) ([]string, error) {
	plugins, err := installed(home)
	if err != nil {
		return nil, err
	}
	var user, others []string
	for _, p := range plugins {
		market, ours := strings.CutPrefix(p.Name, plugin+"@")
		if !ours {
			continue
		}
		live, err := inPlace(home, plugin, market)
		if err != nil {
			return nil, err
		}
		if live != "" {
			others = append(others, live)
			continue
		}
		list, _ := p.Value.([]any)
		for _, v := range list {
			o, _ := v.(config.Object)
			switch path := config.Field[string](o, "installPath"); {
			case path == "":
			case config.Field[string](o, "scope") == "user":
				user = append(user, path)
			default:
				others = append(others, path)
			}
		}
	}
	return append(user, others...), nil
}

// The folder of a plugin whose marketplace is a folder of this computer. Claude Code loads it from there and not from the copy it keeps, which
// stays as it was the day it was installed (https://code.claude.com/docs/en/plugins/loading.md). "": there is only the copy.
func inPlace(home, plugin, market string) (string, error) {
	known, err := readJSON(pluginsIn(home), "known_marketplaces.json")
	if err != nil {
		return "", err
	}
	of := config.Field[config.Object](known, market)
	at := config.Field[string](of, "installLocation")
	if at == "" || config.Field[string](config.Field[config.Object](of, "source"), "source") != "directory" {
		return "", nil
	}
	list, err := readJSON(at, ".claude-plugin", "marketplace.json")
	if err != nil {
		return "", err
	}
	for _, v := range config.Field[[]any](list, "plugins") {
		if o, _ := v.(config.Object); config.Field[string](o, "name") == plugin {
			source, _ := o.Get("source")
			if folder, ok := source.(string); ok {
				return filepath.Join(at, folder), nil
			}
			break
		}
	}
	return "", nil
}
