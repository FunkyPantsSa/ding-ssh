package apphost

import (
	"errors"
	"fmt"
	"os"

	"ding-ssh/internal/i18n"
	"ding-ssh/internal/models"
	"ding-ssh/internal/store"
)

var errSerialSession = errors.New("serial session requires the desktop serial service")

func (a *App) connectionGroupPaths(nodes []models.ServerNode) ([]string, error) {
	paths := serverGroupPaths(nodes)
	if a.serialProfiles != nil {
		profiles, err := a.serialProfiles.List()
		if err != nil {
			return nil, errors.New(i18n.T("无法读取串口配置，分组操作已取消"))
		}
		for _, profile := range profiles {
			paths = append(paths, profile.Group)
		}
	}
	return paths, nil
}

func (a *App) changeSerialGroups(change func(string) string) error {
	if profiles, ok := a.serialProfiles.(interface {
		ChangeGroups(func(string) string) error
	}); ok {
		if err := profiles.ChangeGroups(change); err != nil {
			return errors.New(i18n.T("无法更新串口配置分组"))
		}
	}
	return nil
}

func (a *App) snapshotConnectionGroups() (string, error) {
	groups, groupsOK := a.groups.(*store.JSONGroupStore)
	servers, serversOK := a.store.(*store.JSONStore)
	profiles, profilesOK := a.serialProfiles.(*store.JSONSerialProfiles)
	if !groupsOK || !serversOK || !profilesOK {
		return "", nil
	}
	backup, err := store.BackupJSONConnectionFiles(a.dataDir, groups, servers, profiles)
	if err != nil {
		return "", errors.New(i18n.T("无法备份配置，分组操作已取消"))
	}
	return backup, nil
}

func (a *App) restoreConnectionGroups(paths []string, nodes []models.ServerNode, backup *string) error {
	var failure error
	if groups, ok := a.groups.(interface{ RestoreGroupPaths([]string) error }); ok {
		failure = groups.RestoreGroupPaths(paths)
	}
	// Group mutations hold connectionGroupsMu, so rollback cannot overwrite an edit
	// from the main configuration APIs.
	if batch, ok := a.store.(interface {
		SaveBatch([]models.ServerNode) error
	}); ok && len(nodes) > 0 {
		failure = errors.Join(failure, batch.SaveBatch(nodes))
	} else {
		for _, node := range nodes {
			failure = errors.Join(failure, a.store.Save(node))
		}
	}
	if failure == nil {
		return nil
	}
	if *backup != "" {
		path := *backup
		*backup = "" // Keep the recovery directory on disk.
		return fmt.Errorf(i18n.T("分组回滚未完成，恢复副本位于 %s"), path)
	}
	return errors.New(i18n.T("分组回滚未完成，请检查配置目录的写入权限"))
}

func removeGroupBackup(backup *string) {
	if *backup != "" {
		_ = os.RemoveAll(*backup)
	}
}

func (a *App) serialDebugGuard(window string) (func(), error) {
	if window != "main" {
		return func() {}, nil
	}
	a.serialPrivacyMu.RLock()
	if a.serialPrivacy {
		a.serialPrivacyMu.RUnlock()
		return nil, errors.New("SERIAL_PRIVACY: window automation is disabled for serial console content")
	}
	return a.serialPrivacyMu.RUnlock, nil
}
