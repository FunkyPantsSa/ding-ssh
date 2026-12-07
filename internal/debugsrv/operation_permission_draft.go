package debugsrv

import "slices"

// Convert only scopes that a restricted client can actually use. The rule
// contains capability and target information, never an operation's payload.
func (s *Server) operationPermissionDraft(action, tool string, args map[string]any) (ClientPermissionDraft, bool) {
	if s.opts.Clients == nil || appctlBool(args, "local") || appctlBool(args, "includeSecrets") || args["node"] != nil {
		return ClientPermissionDraft{}, false
	}
	if tool == "" {
		if mapped, ok := ToolConfirmAction(action); !ok || mapped != action {
			return ClientPermissionDraft{}, false
		}
		tool = action
	}
	servers, session, err := clientToolTargets(tool, args)
	if err != nil || (session == "" && len(servers) == 0) {
		return ClientPermissionDraft{}, false
	}
	draft := ClientPermissionDraft{Name: tool, ServerIDs: servers, DurationMinutes: 60}
	if session != "" {
		draft.SessionIDs = []string{session}
	}
	caps, _ := ToolCapabilities(tool)
	if cap := dedicatedRemoteCapability(tool); cap != "" {
		caps = []Capability{cap}
	}
	for _, cap := range caps {
		draft.Capabilities = append(draft.Capabilities, string(cap))
	}
	for _, field := range sftpWritePathArgs[tool] {
		path, err := s.sftpRequireWritePath(field, appctlString(args, field))
		if err != nil {
			return ClientPermissionDraft{}, false
		}
		if !slices.Contains(draft.WritePaths, path) {
			draft.WritePaths = append(draft.WritePaths, path)
		}
	}
	if slices.Contains(caps, CapRemoteFSRead) {
		draft.ReadPaths = slices.Clone(draft.WritePaths)
	}
	if err := draft.Validate(); err != nil {
		return ClientPermissionDraft{}, false
	}
	return draft, true
}

func clientPolicyCoversDraft(p ClientPolicy, draft ClientPermissionDraft) bool {
	for _, lists := range [][2][]string{
		{draft.Capabilities, p.Capabilities}, {draft.ServerIDs, p.ServerIDs}, {draft.SessionIDs, p.SessionIDs},
	} {
		for _, item := range lists[0] {
			if !slices.Contains(lists[1], item) {
				return false
			}
		}
	}
	for _, lists := range [][2][]string{{draft.ReadPaths, p.ReadPaths}, {draft.WritePaths, p.WritePaths}} {
		for _, path := range lists[0] {
			if !SFTPPathAllowed(lists[1], path) {
				return false
			}
		}
	}
	return true
}
