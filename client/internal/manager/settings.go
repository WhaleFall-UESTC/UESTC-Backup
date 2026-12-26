package manager

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"client/internal/backup"
	"client/internal/errs"
)

// Settings 是界面保存的默认值，任务文件和记录文件的位置由配置目录决定
type Settings struct {
	DefaultAlgorithm string `json:"default_algorithm"`
	RestoreConflict  int    `json:"restore_conflict"`
	StartWithWindows bool   `json:"start_with_windows"`
	MinimizeToTray   bool   `json:"minimize_to_tray"`
}

var settingsMu sync.Mutex

func defaultSettings() Settings {
	return Settings{DefaultAlgorithm: "lz77", RestoreConflict: int(backup.ConflictSkip)}
}

// ConfigDirPath 返回界面配置目录
func ConfigDirPath() (string, error) {
	return configDir()
}

// SettingsPath 返回设置文件的全路径
func SettingsPath() (string, error) {
	dir, err := configDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "settings.json"), nil
}

// GetSettings 读出设置；文件不存在时返回默认值
func GetSettings() (Settings, error) {
	settingsMu.Lock()
	defer settingsMu.Unlock()
	path, err := SettingsPath()
	if err != nil {
		return Settings{}, err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return defaultSettings(), nil
	}
	if err != nil {
		return Settings{}, err
	}

	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var got Settings
	if err := dec.Decode(&got); err != nil {
		return Settings{}, errs.Wrapf(err, errs.InvalidArgument, "settings file is invalid").At(path)
	}
	if _, err := dec.Token(); err != io.EOF {
		return Settings{}, errs.New(errs.InvalidArgument).At(path)
	}
	if err := validateSettings(got); err != nil {
		return Settings{}, err
	}
	return got, nil
}

// SaveSettings 校验后写回设置文件，先写临时文件再改名
func SaveSettings(got Settings) error {
	if err := validateSettings(got); err != nil {
		return err
	}
	settingsMu.Lock()
	defer settingsMu.Unlock()
	path, err := SettingsPath()
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(got, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	_ = applyStartupSetting(got.StartWithWindows)
	return nil
}

func validateSettings(got Settings) error {
	if _, ok := taskAlgorithms[got.DefaultAlgorithm]; !ok {
		return errs.Newf(errs.InvalidArgument, "unknown default algorithm %q", got.DefaultAlgorithm)
	}
	if got.RestoreConflict < int(backup.ConflictFail) || got.RestoreConflict > int(backup.ConflictRename) {
		return errs.Newf(errs.InvalidArgument, "unknown restore conflict policy %d", got.RestoreConflict)
	}
	return nil
}
