package ecommerceskills

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"yingce/backend/internal/model"
)

// InstalledPrefix keys the stored ecommerce skill records.
const InstalledPrefix = "ecommerce_installed_skill."

// InstalledSkill is one ecommerce skill package installed by an administrator
// or synchronized from a pinned GitHub source. The embedded ManagedSkill keeps
// the same fields the runtime catalog consumes.
type InstalledSkill struct {
	ManagedSkill
	InstalledBy   string    `json:"installedBy"`
	CustomName    string    `json:"customName"`
	AutoUpdate    bool      `json:"autoUpdate"`
	SourceRef     string    `json:"sourceRef"`
	Subdir        string    `json:"subdir"`
	LastCheckedAt time.Time `json:"lastCheckedAt"`
	LastSyncedAt  time.Time `json:"lastSyncedAt"`
	SyncError     string    `json:"syncError"`
	PackageKey    string    `json:"packageKey"`
}

// InstallStore is the narrow persistence surface the installer needs. The
// repository implements it; the skills package never imports persistence.
type InstallStore interface {
	SystemSettingsWithPrefix(prefix string, limit int) ([]model.SystemSetting, error)
	SystemSettingOptional(key string) (*model.SystemSetting, error)
	SaveSystemSetting(setting *model.SystemSetting) error
	CompareAndSwapEcommerceSkill(key, previous, next string) (bool, error)
}

// InvalidError marks a user-facing validation failure. Callers map it to their
// own transport error instead of parsing messages.
type InvalidError struct{ Message string }

func (e *InvalidError) Error() string { return e.Message }

func invalidInput(message string) error { return &InvalidError{Message: message} }

// Installer owns ecommerce skill package installation and its stored records.
type Installer struct {
	store   InstallStore
	dataDir string
}

// NewInstaller validates its dependencies.
func NewInstaller(store InstallStore, dataDir string) (*Installer, error) {
	if store == nil {
		return nil, errors.New("ecommerce skills: install store is required")
	}
	return &Installer{store: store, dataDir: dataDir}, nil
}

// Installed lists every stored ecommerce skill, applying a custom name if set.
func (i *Installer) Installed() ([]InstalledSkill, error) {
	rows, err := i.store.SystemSettingsWithPrefix(InstalledPrefix, 10000)
	if err != nil {
		return nil, err
	}
	result := make([]InstalledSkill, 0, len(rows))
	for _, row := range rows {
		var item InstalledSkill
		if err := json.Unmarshal([]byte(row.ValueJSON), &item); err != nil {
			return nil, err
		}
		if item.CustomName != "" {
			item.Name = item.CustomName
		}
		result = append(result, item)
	}
	return result, nil
}

// Save writes one installed skill record.
func (i *Installer) Save(item InstalledSkill) error {
	raw, err := json.Marshal(item)
	if err != nil {
		return err
	}
	return i.store.SaveSystemSetting(&model.SystemSetting{Key: InstalledPrefix + item.ID, ValueJSON: string(raw), UpdatedBy: item.InstalledBy})
}

// Update applies change to one stored record with compare-and-swap retries.
func (i *Installer) Update(id string, change func(*InstalledSkill)) error {
	for attempt := 0; attempt < 5; attempt++ {
		row, err := i.store.SystemSettingOptional(InstalledPrefix + id)
		if err != nil {
			return err
		}
		if row == nil {
			return invalidInput("用户安装的技能不存在")
		}
		var current InstalledSkill
		if err := json.Unmarshal([]byte(row.ValueJSON), &current); err != nil {
			return err
		}
		change(&current)
		raw, err := json.Marshal(current)
		if err != nil {
			return err
		}
		saved, err := i.store.CompareAndSwapEcommerceSkill(row.Key, row.ValueJSON, string(raw))
		if err != nil {
			return err
		}
		if saved {
			return nil
		}
	}
	return invalidInput("技能正在更新，请稍后重试")
}

// Commit replaces the record of the same source, or inserts a new one. The old
// package file is removed only after the record was replaced successfully.
func (i *Installer) Commit(item InstalledSkill) error {
	items, err := i.Installed()
	if err != nil {
		return err
	}
	for _, existing := range items {
		same := item.SourceURL != "" && item.SourceURL == existing.SourceURL && item.Subdir == existing.Subdir
		same = same || item.SourceURL == "" && existing.SourceURL == "" && item.SourcePath != "" && item.SourcePath == existing.SourcePath
		if !same {
			continue
		}
		oldKey := ""
		err = i.Update(existing.ID, func(current *InstalledSkill) {
			oldKey = current.PackageKey
			item.ID, item.CustomName = current.ID, current.CustomName
			*current = item
		})
		if err == nil && oldKey != "" {
			_ = removePackageFile(i.dataDir, oldKey)
		}
		return err
	}
	return i.Save(item)
}

// Rename sets a display name on one installed skill.
func (i *Installer) Rename(id, name string) error {
	name = strings.TrimSpace(name)
	if name == "" || len([]rune(name)) > 80 {
		return invalidInput("技能名称必须为 1-80 个字符")
	}
	return i.Update(id, func(item *InstalledSkill) { item.CustomName = name })
}

func removePackageFile(dataDir, key string) error {
	return os.Remove(filepath.Join(dataDir, "ecommerce-skill-packages", key))
}
