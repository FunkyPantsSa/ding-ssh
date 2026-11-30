package apphost

import (
	"ding-ssh/internal/logx"
	"ding-ssh/internal/models"
	"ding-ssh/internal/store"
	"fmt"
	"github.com/google/uuid"
	"time"
)

// importDingpack is shared by native file dialogs and browser uploads.
func (a *App) importDingpack(payload *store.DingpackPayload, overwrite bool) (models.ImportConfigResult, error) {
	start := time.Now()
	var result models.ImportConfigResult
	existingServers, err := a.store.List()
	if err != nil {
		return result, fmt.Errorf("read existing servers before import: %w", err)
	}
	existIDs := map[string]bool{}
	for _, s := range existingServers {
		existIDs[s.ID] = true
	}
	for _, s := range payload.Servers {
		if s.ID == "" {
			s.ID = uuid.NewString()
		}
		if existIDs[s.ID] && !overwrite {
			continue
		}
		if err := a.store.Save(s); err != nil {
			logx.Errorf("[apphost] 导入配置包失败（写入服务器）: id=%s err=%v", s.ID, err)
			return result, err
		}
		result.Servers++
	}
	existingCreds, err := a.credentials.List()
	if err != nil {
		return result, fmt.Errorf("read existing credentials before import: %w", err)
	}
	existCred := map[string]bool{}
	for _, c := range existingCreds {
		existCred[c.ID] = true
	}
	for _, c := range payload.Credentials {
		if c.ID == "" {
			c.ID = uuid.NewString()
		}
		if existCred[c.ID] && !overwrite {
			continue
		}
		if err := a.credentials.Save(c); err != nil {
			logx.Errorf("[apphost] 导入配置包失败（写入凭证）: id=%s err=%v", c.ID, err)
			return result, err
		}
		result.Credentials++
	}
	for _, g := range payload.Groups {
		if g == "" {
			continue
		}
		if err := a.groups.Add(g); err != nil {
			// 保持既有行为：分组导入失败不影响整体导入结果，只留痕。
			logx.Warnf("[apphost] 导入配置包时新增分组失败，已跳过: name=%q err=%v", g, err)
			continue
		}
		result.Groups++
	}
	logx.Infof("[apphost] 导入配置包完成: path=%q servers=%d credentials=%d groups=%d elapsed=%s",
		"uploaded configuration", result.Servers, result.Credentials, result.Groups, time.Since(start))
	return result, nil
}
