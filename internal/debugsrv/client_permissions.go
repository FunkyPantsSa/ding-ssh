package debugsrv

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"sort"
	"strings"
	"time"
)

const (
	OpClientPermissionRequest = "app.permissions.request"
	OpClientPermissionStatus  = "app.permissions.requestStatus"
	permissionReviewTTL       = 30 * time.Minute
	permissionResultTTL       = 30 * time.Minute
)

type ClientPermissionDraft struct {
	Name            string   `json:"name"`
	Capabilities    []string `json:"capabilities"`
	ServerIDs       []string `json:"serverIds"`
	SessionIDs      []string `json:"sessionIds"`
	ServerSessions  bool     `json:"serverSessions,omitempty"`
	ReadPaths       []string `json:"readPaths"`
	WritePaths      []string `json:"writePaths"`
	DurationMinutes int      `json:"durationMinutes"`
}

type ClientPermissionRequest struct {
	ID          string                `json:"requestId"`
	RequesterID string                `json:"requesterId"`
	Reason      string                `json:"reason"`
	SourceTool  string                `json:"sourceTool,omitempty"`
	Draft       ClientPermissionDraft `json:"draft"`
	Status      string                `json:"status"`
	ExpiresAt   int64                 `json:"expiresAt"`
}

type clientPermissionRequest struct {
	view     ClientPermissionRequest
	approved *ClientPolicy
	removeAt time.Time
	token    string
}

func init() { registerClientPermissionTools() }

func registerClientPermissionTools() {
	RegisterToolCap(OpClientPermissionRequest, CapRead)
	RegisterToolCap(OpClientPermissionStatus, CapRead)
}

func clientPermissionTools() []mcpTool {
	stringsProp := func(desc string) map[string]any {
		return map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": desc}
	}
	return []mcpTool{
		{Name: OpClientPermissionRequest, Description: "提交客户端授权申请。Ding-SSH 用户可在设置中编辑并通过系统弹窗批准规则。提交申请时返回 requestId，可用 app.permissions.requestStatus 查询结果。未填写服务器或会话的规则只适用于无需目标的工具。",
			InputSchema: obj(map[string]any{
				"name": strProp("申请应用名称"), "reason": strProp("用途说明"),
				"capabilities": stringsProp("申请的客户端能力 ID，见 app.permissions"),
				"serverIds":    stringsProp("申请访问的服务器 ID"), "sessionIds": stringsProp("申请访问的会话 ID"),
				"serverSessions": boolProp("允许对所选服务器当前和后续建立的 SSH 会话使用本规则，默认关闭"),
				"readPaths":      stringsProp("申请读取的远端绝对路径"), "writePaths": stringsProp("申请写入的远端绝对路径"),
				"durationMinutes": intProp("授权时长，1 到 1440 分钟，默认 60 分钟"),
			}, "name", "reason", "capabilities"), OutputSchema: outputObj(nil), structured: structuredIdentity},
		{Name: OpClientPermissionStatus, Description: "查询本身份提交的权限申请。approved 返回用户最终批准的规则及客户端 Bearer token；新 token 首次使用后停止回传。按最终规则工作，继续遵守单次操作审批。",
			InputSchema: obj(map[string]any{"requestId": strProp("权限申请 ID")}, "requestId"), OutputSchema: outputObj(nil), structured: structuredIdentity},
	}
}

func (d ClientPermissionDraft) policy(now time.Time) (ClientPolicy, error) {
	if d.DurationMinutes < 1 || d.DurationMinutes > 1440 {
		return ClientPolicy{}, fmt.Errorf("%w: 授权时长必须为 1 到 1440 分钟", ErrBadInput)
	}
	p := ClientPolicy{
		Name: strings.TrimSpace(d.Name), Capabilities: d.Capabilities, ServerIDs: d.ServerIDs, SessionIDs: d.SessionIDs,
		ServerSessions: d.ServerSessions,
		ReadPaths:      d.ReadPaths, WritePaths: d.WritePaths, ExpiresAt: now.Add(time.Duration(d.DurationMinutes) * time.Minute).UnixMilli(),
	}
	if p.Name == "" || len(p.Name) > 200 || len(p.Capabilities) == 0 {
		return ClientPolicy{}, fmt.Errorf("%w: 请填写应用名称（最多 200 字节）和至少一项能力", ErrBadInput)
	}
	for _, list := range [][]string{p.Capabilities, p.ServerIDs, p.SessionIDs, p.ReadPaths, p.WritePaths} {
		if len(list) > 32 {
			return ClientPolicy{}, fmt.Errorf("%w: 每项授权范围最多包含 32 条", ErrBadInput)
		}
		for _, value := range list {
			if value == "" || value != strings.TrimSpace(value) || len(value) > 1024 || strings.ContainsRune(value, 0) {
				return ClientPolicy{}, fmt.Errorf("%w: 授权范围包含空值或无效内容", ErrBadInput)
			}
		}
	}
	if err := validateClientPolicy(&p); err != nil {
		return ClientPolicy{}, fmt.Errorf("%w: %v", ErrBadInput, err)
	}
	return cloneClientPolicy(p), nil
}

func (d ClientPermissionDraft) Validate() error {
	_, err := d.policy(time.Now())
	return err
}

// Normalize prepares the draft shown in the native approval dialog.
func (d *ClientPermissionDraft) Normalize() error {
	p, err := d.policy(time.Now())
	if err != nil {
		return err
	}
	d.Name, d.ReadPaths, d.WritePaths = p.Name, p.ReadPaths, p.WritePaths
	return nil
}

func (r *ClientRegistry) sweepPermissionRequestsLocked(now time.Time) {
	for id, entry := range r.requests {
		_, requesterActive := r.entries[entry.view.RequesterID]
		if !now.Before(entry.removeAt) || (!requesterActive && entry.view.RequesterID != "local-owner") {
			if entry.token != "" {
				delete(r.entries, entry.approved.ID)
			}
			delete(r.requests, id)
			continue
		}
		if entry.view.Status == "pending" && now.UnixMilli() >= entry.view.ExpiresAt {
			entry.view.Status = "expired"
			r.requests[id] = entry
		}
	}
}

func (s *Server) submitClientPermissionRequest(ctx context.Context, args map[string]any) (ClientPermissionRequest, error) {
	if err := ctx.Err(); err != nil {
		return ClientPermissionRequest{}, err
	}
	var input struct {
		ClientPermissionDraft
		Reason string `json:"reason"`
	}
	input.DurationMinutes = 60
	data, err := json.Marshal(args)
	if err != nil || len(data) > 12_000 {
		return ClientPermissionRequest{}, fmt.Errorf("%w: 权限申请内容过长或格式无效", ErrBadInput)
	}
	if err := json.Unmarshal(data, &input); err != nil {
		return ClientPermissionRequest{}, fmt.Errorf("%w: 权限申请格式无效", ErrBadInput)
	}
	input.Reason = strings.TrimSpace(input.Reason)
	if input.Reason == "" || len(input.Reason) > 1000 {
		return ClientPermissionRequest{}, fmt.Errorf("%w: 请填写申请用途，最多 1000 字节", ErrBadInput)
	}
	return s.enqueueClientPermissionRequest(ctx, input.ClientPermissionDraft, input.Reason, "")
}

func (s *Server) enqueueClientPermissionRequest(ctx context.Context, draft ClientPermissionDraft, reason, sourceTool string) (ClientPermissionRequest, error) {
	if err := ctx.Err(); err != nil {
		return ClientPermissionRequest{}, err
	}
	now := time.Now()
	policy, err := draft.policy(now)
	if err != nil {
		return ClientPermissionRequest{}, err
	}
	view := ClientPermissionRequest{
		ID: "request_" + newSessionID(), RequesterID: CallerID(ctx), Reason: reason, SourceTool: sourceTool,
		Draft: ClientPermissionDraft{
			Name: policy.Name, Capabilities: policy.Capabilities, ServerIDs: policy.ServerIDs, SessionIDs: policy.SessionIDs, ServerSessions: policy.ServerSessions,
			ReadPaths: policy.ReadPaths, WritePaths: policy.WritePaths, DurationMinutes: draft.DurationMinutes,
		},
		Status: "pending", ExpiresAt: now.Add(permissionReviewTTL).UnixMilli(),
	}
	r := s.opts.Clients
	if r == nil || s.opts.Approver == nil {
		return ClientPermissionRequest{}, fmt.Errorf("权限申请不可用：未配置客户端注册表或可信审批")
	}
	stored, created, err := r.addPermissionRequest(now, view)
	if err != nil {
		return ClientPermissionRequest{}, err
	}
	if notifier, ok := s.opts.Handler.(interface{ ClientPermissionRequested(bool) }); ok && created {
		notifier.ClientPermissionRequested(sourceTool != "")
	}
	return stored, nil
}

func (r *ClientRegistry) addPermissionRequest(now time.Time, view ClientPermissionRequest) (ClientPermissionRequest, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sweepLocked()
	if _, active := r.entries[view.RequesterID]; !active && view.RequesterID != "local-owner" {
		return ClientPermissionRequest{}, false, ErrForbidden
	}
	count := 0
	for _, entry := range r.requests {
		if entry.view.RequesterID != view.RequesterID || (entry.view.SourceTool == "") != (view.SourceTool == "") {
			continue
		}
		if entry.view.Status == "pending" {
			count++
		}
		if entry.view.SourceTool != view.SourceTool || !reflect.DeepEqual(entry.view.Draft, view.Draft) {
			continue
		}
		if view.SourceTool == "" {
			if entry.view.Status == "pending" && entry.view.Reason == view.Reason {
				return entry.view, false, nil
			}
		} else if entry.view.Status == "pending" || entry.view.Status == "denied" {
			return entry.view, false, nil
		} else if entry.approved != nil {
			if _, active := r.entries[entry.approved.ID]; active && clientPolicyCoversDraft(*entry.approved, view.Draft) {
				return entry.view, false, nil
			}
		}
	}
	limit := 4
	if view.SourceTool != "" {
		limit = 16
	}
	if len(r.requests) >= 64 || count >= limit {
		return ClientPermissionRequest{}, false, fmt.Errorf("权限申请数量已达上限，请等待已有申请处理或过期")
	}
	r.requests[view.ID] = clientPermissionRequest{view: view, removeAt: now.Add(permissionReviewTTL + permissionResultTTL)}
	return view, true, nil
}

func (s *Server) clientPermissionStatus(ctx context.Context, id string) (map[string]any, error) {
	r := s.opts.Clients
	if r == nil {
		return nil, ErrNotFound
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sweepLocked()
	entry, ok := r.requests[id]
	if !ok || entry.view.RequesterID != CallerID(ctx) {
		return nil, ErrNotFound
	}
	result := map[string]any{"requestId": id, "status": entry.view.Status, "expiresAt": entry.view.ExpiresAt}
	if p := entry.approved; p != nil {
		if _, active := r.entries[p.ID]; !active {
			result["status"] = "expired"
		} else {
			result["client"] = cloneClientPolicy(*p)
			if entry.token != "" {
				result["token"] = entry.token
			}
		}
	}
	return result, nil
}

func (s *Server) ListClientPermissionRequests() []ClientPermissionRequest {
	requests := []ClientPermissionRequest{}
	r := s.opts.Clients
	if r == nil {
		return requests
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sweepLocked()
	for _, entry := range r.requests {
		if entry.view.Status == "pending" {
			view := entry.view
			view.Draft.Capabilities = slices.Clone(view.Draft.Capabilities)
			view.Draft.ServerIDs = slices.Clone(view.Draft.ServerIDs)
			view.Draft.SessionIDs = slices.Clone(view.Draft.SessionIDs)
			view.Draft.ReadPaths = slices.Clone(view.Draft.ReadPaths)
			view.Draft.WritePaths = slices.Clone(view.Draft.WritePaths)
			requests = append(requests, view)
		}
	}
	sort.Slice(requests, func(i, j int) bool { return requests[i].ExpiresAt < requests[j].ExpiresAt })
	return requests
}

// ResolveClientPermissionRequest is a host-only entry point. The native UI
// must confirm the final policy before invoking it with an approved draft.
func (s *Server) ResolveClientPermissionRequest(id string, draft *ClientPermissionDraft) error {
	r := s.opts.Clients
	if r == nil {
		return ErrNotFound
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now()
	r.sweepLocked()
	entry, ok := r.requests[id]
	if !ok || entry.view.Status != "pending" {
		return fmt.Errorf("%w: 申请已处理或已过期", ErrNotFound)
	}
	status, clientID := "denied", entry.view.RequesterID
	if draft != nil {
		p, err := draft.policy(now)
		if err != nil {
			return err
		}
		p, token, err := r.issueLocked(p)
		if err != nil {
			return err
		}
		status, clientID = "approved", p.ID
		entry.approved, entry.token = &p, token
	}
	entry.view.Status, entry.removeAt = status, now.Add(permissionResultTTL)
	r.requests[id] = entry
	if s.opts.Audits != nil {
		s.opts.Audits.Append(AuditRecord{Source: "authorization", Tool: "authorization.issue", ClientID: clientID, OperationID: id, OK: draft != nil})
	}
	return nil
}
