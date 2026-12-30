/** Typed host calls shared by the desktop runtime and the authenticated Web service. */
import {Call} from '@wailsio/runtime'
import * as Native from '../../bindings/ding-ssh/internal/apphost/app'
import {isWebMode} from './web-runtime'
import type {ConnectResult, ServerNode, SessionStatus} from '../types'

export interface PerformanceProcess {
  role?: string
  pid?: number
  parentPid?: number
  name?: string
  command?: string
  appOwned?: boolean
  cpuPercent?: number
  memoryBytes?: number
  rssBytes?: number
  kind?: string
}
export interface PerformanceSnapshot {
  platform?: string
  sampledAt?: number | string
  intervalMs?: number
  capabilities?: {processTree?: boolean; directGpu?: boolean; systemGpu?: boolean; reason?: string}
  supported?: boolean
  supportMessage?: string
  summary?: {
    cpuPercent?: number
    rssBytes?: number
    directGpuTimeMs?: number | null
    directGpuPercent?: number | null
    processCount?: number
    localTaskCpuPercent?: number
    localTaskRssBytes?: number
    combinedCpuPercent?: number
    combinedRssBytes?: number
  }
  gpu?: {directTimeMs?: number | null; directPercent?: number | null; systemLoad?: number | null; status?: 'available' | 'unsupported' | 'unavailable'; detail?: string}
  processes?: PerformanceProcess[]
  frontend?: {
    mainThreadLatencyMs?: number
    terminalCount?: number
    webglMode?: string
    domRenderMode?: string
    outputBacklog?: number
    webglCount?: number
    domCount?: number
    pendingOutputBytes?: number
    jsHeapBytes?: number
    maxDelayMs?: number
    peakOutputBytes?: number
  }
  backend?: {
    heapBytes?: number
    runtimeBytes?: number
    goroutines?: number
    gcCount?: number
    lastGcPauseNs?: number
    sessionCount?: number
    uptimeSec?: number
    processPeakRSSBytes?: number
  }
  history?: Array<{at?: number | string; cpuPercent?: number; rssBytes?: number; gpuTimeMs?: number | null; gpuPercent?: number | null}>
  error?: string
}

export interface DesktopSession {sessionId: string; serverName: string; host: string; user: string; createdAt: number; status: SessionStatus; kind: 'ssh' | 'local'; node: ServerNode}
export const TerminalDirectory = (sessionId: string): Promise<string> =>
  Call.ByName(`ding-ssh/internal/apphost.${isWebMode() ? 'WebFacade' : 'App'}.TerminalDirectory`, sessionId)
export const GetDesktopSession = (id: string): Promise<DesktopSession> => Call.ByName('ding-ssh/internal/apphost.App.GetDesktopSession', id)
export const DesktopRecoveryStatus = (id: string, kind: string, createdAt: number): Promise<SessionStatus> =>
  Call.ByName('ding-ssh/internal/apphost.App.DesktopRecoveryStatus', id, kind, createdAt)
export const AttachDesktopSession = (id: string): Promise<ConnectResult> => Call.ByName('ding-ssh/internal/apphost.App.AttachDesktopSession', id)
export const ResizeDesktopSession = (id: string, cols: number, rows: number): Promise<void> => Call.ByName('ding-ssh/internal/apphost.App.ResizeDesktopSession', id, cols, rows)

export interface WebSession {sessionId: string; serverName: string; host: string; user: string; kind: 'ssh' | 'local'; status: SessionStatus; node?: ServerNode}
export const GetWebSessions = (): Promise<WebSession[]> => Call.ByName('ding-ssh/internal/apphost.WebFacade.GetWebSessions')
export const AttachWebSession = (sessionId: string, cols: number, rows: number): Promise<ConnectResult> => Call.ByName('ding-ssh/internal/apphost.WebFacade.AttachWebSession', sessionId, cols, rows)
export const DetachWebSession = (sessionId: string): Promise<void> => Call.ByName('ding-ssh/internal/apphost.WebFacade.DetachWebSession', sessionId)
export const PreviewSSHConfigContent = (content: string): ReturnType<typeof Native.PreviewSSHConfig> => Call.ByName('ding-ssh/internal/apphost.WebFacade.PreviewSSHConfigContent', content)
export const ImportSSHConfigContent = (content: string, choices: Parameters<typeof Native.ImportSSHConfig>[1]): Promise<number> => Call.ByName('ding-ssh/internal/apphost.WebFacade.ImportSSHConfigContent', content, choices)

function hostMethod<K extends keyof typeof Native>(name: K): typeof Native[K] {
  return ((...args: unknown[]) => isWebMode()
    ? Call.ByName(`ding-ssh/internal/apphost.WebFacade.${name}`, ...args)
    : (Native[name] as (...values: unknown[]) => unknown)(...args)) as typeof Native[K]
}

export const AddCommandHistory = hostMethod('AddCommandHistory')
export const AddGroup = hostMethod('AddGroup')
export const AddGroups = hostMethod('AddGroups')
export const ApplyDebugPreset = hostMethod('ApplyDebugPreset')
export const CancelSudoPrompt = hostMethod('CancelSudoPrompt')
export const ChangeMasterPassword = hostMethod('ChangeMasterPassword')
export const CheckUpdate = hostMethod('CheckUpdate')
export const CheckUpdateWithProxy = hostMethod('CheckUpdateWithProxy')
export const ClearCommandHistory = hostMethod('ClearCommandHistory')
export const ClearLogs = hostMethod('ClearLogs')
export const Connect = hostMethod('Connect')
export const ConnectAuthenticated = hostMethod('ConnectAuthenticated')
export const ConnectLocal = hostMethod('ConnectLocal')
export const CopyText = hostMethod('CopyText')
export const CreateDebugClient = hostMethod('CreateDebugClient')
export interface DebugPermissionDraft {
  name: string
  capabilities: string[]
  serverIds: string[]
  sessionIds: string[]
  serverSessions?: boolean
  readPaths: string[]
  writePaths: string[]
  durationMinutes: number
}
export interface DebugPermissionRequest {
  requestId: string
  requesterId: string
  reason: string
  sourceTool?: string
  draft: DebugPermissionDraft
  expiresAt: number
}
export const ListDebugPermissionRequests = (): Promise<DebugPermissionRequest[]> =>
  Call.ByName('ding-ssh/internal/apphost.App.ListDebugPermissionRequests')
export const ResolveDebugPermissionRequest = (id: string, approve: boolean, policyJSON: string): Promise<void> =>
  Call.ByName('ding-ssh/internal/apphost.App.ResolveDebugPermissionRequest', id, approve, policyJSON)
export const DebugInfo = hostMethod('DebugInfo')
export interface TrustedDebugSession {
  url: string
  expiresAt: number
}
export const GetTrustedDebugSession = (): Promise<TrustedDebugSession | null> =>
  Call.ByName('ding-ssh/internal/apphost.App.TrustedDebugSession')
export const StartTrustedDebugSession = (minutes: number): Promise<TrustedDebugSession & {token: string}> =>
  Call.ByName('ding-ssh/internal/apphost.App.StartTrustedDebugSession', minutes)
export const StopTrustedDebugSession = (): Promise<void> =>
  Call.ByName('ding-ssh/internal/apphost.App.StopTrustedDebugSession')
export const DebugReply = hostMethod('DebugReply')
export const DeleteCredential = hostMethod('DeleteCredential')
export const DeleteHostTrust = hostMethod('DeleteHostTrust')
export const DeleteServer = hostMethod('DeleteServer')
export const RevealSecret = hostMethod('RevealSecret')
export const Disconnect = hostMethod('Disconnect')
export const DisconnectAll = hostMethod('DisconnectAll')
export const DownloadUpdate = hostMethod('DownloadUpdate')
export const EnableWithRecovery = hostMethod('EnableWithRecovery')
export const RegenerateRecoveryCode = hostMethod('RegenerateRecoveryCode')
export const ResetWithRecoveryCode = hostMethod('ResetWithRecoveryCode')
export const DisableMasterPassword = hostMethod('DisableMasterPassword')
export const SkipMasterSetup = hostMethod('SkipMasterSetup')
export const SetQuickUnlock = hostMethod('SetQuickUnlock')
export const QuickUnlock = hostMethod('QuickUnlock')
export const SaveRecoveryCode = hostMethod('SaveRecoveryCode')
export const ExportConfig = hostMethod('ExportConfig')
export const ExportDiagnostics = hostMethod('ExportDiagnostics')
export const GetAgentIdentities = hostMethod('GetAgentIdentities')
export const GetAuditRecords = hostMethod('GetAuditRecords')
export const GetCapabilities = hostMethod('GetCapabilities')
export const GetCredentials = hostMethod('GetCredentials')
export const GetGroups = hostMethod('GetGroups')
export const GetHostTrust = hostMethod('GetHostTrust')
export const GetLocalShellOptions = hostMethod('GetLocalShellOptions')
export const GetLogInfo = hostMethod('GetLogInfo')
export const GetPlatform = hostMethod('GetPlatform')
export const GetRuntimeStatus = hostMethod('GetRuntimeStatus')
/** Runtime resource snapshot used by Settings → Performance. The shape is
 * intentionally data-oriented so the native and web facades can evolve
 * independently while the page remains backwards compatible. */
export const GetPerformanceSnapshot: () => Promise<PerformanceSnapshot> = hostMethod('GetPerformanceSnapshot')
export const SetPerformanceMonitoring = hostMethod('SetPerformanceMonitoring')
export const ExportPerformanceDiagnostics: () => Promise<{path?: string; data?: string}> = hostMethod('ExportPerformanceDiagnostics')
export const GetSecurityStatus = hostMethod('GetSecurityStatus')
export const GetServers = hostMethod('GetServers')
export const GetSettings = hostMethod('GetSettings')
export const GetUpdateChannel = hostMethod('GetUpdateChannel')
export const HandleExternalLaunch = hostMethod('HandleExternalLaunch')
export const ImportConfig = hostMethod('ImportConfig')
export const ImportSSHConfig = hostMethod('ImportSSHConfig')
export const InstallUpdateNow = hostMethod('InstallUpdateNow')
export const ListDebugClients = hostMethod('ListDebugClients')
export const ListLocalIPv4 = hostMethod('ListLocalIPv4')
export const ListSessions = hostMethod('ListSessions')
export const ListTunnels = hostMethod('ListTunnels')
export const LocalPathIsDir = hostMethod('LocalPathIsDir')
export const LogClient = hostMethod('LogClient')
export const Notify = hostMethod('Notify')
export const OpenLogFolder = hostMethod('OpenLogFolder')
export const OpenSFTPWindow = hostMethod('OpenSFTPWindow')
export const OpenTerminalWindow = hostMethod('OpenTerminalWindow')
export const PreviewSSHConfig = hostMethod('PreviewSSHConfig')
export const QueryCommandHistory = hostMethod('QueryCommandHistory')
export const ReadLocalFileBase64 = hostMethod('ReadLocalFileBase64')
export const ReadLogTail = hostMethod('ReadLogTail')
export const Reconnect = hostMethod('Reconnect')
export const RegisterGlobalShortcut = hostMethod('RegisterGlobalShortcut')
export const RemoveGroup = hostMethod('RemoveGroup')
export const RemoveTunnel = hostMethod('RemoveTunnel')
export const RenameGroup = hostMethod('RenameGroup')
export const Resize = hostMethod('Resize')
export const ResolveAppClose = hostMethod('ResolveAppClose')
export const ResolveHostTrust = hostMethod('ResolveHostTrust')
export const RestartTunnel = hostMethod('RestartTunnel')
export const RevealLocalPath = hostMethod('RevealLocalPath')
export const RevokeDebugClient = hostMethod('RevokeDebugClient')
export const SaveCredential = hostMethod('SaveCredential')
export const SaveServer = hostMethod('SaveServer')
export const SaveSettings = hostMethod('SaveSettings')
export const SelectImageFile = hostMethod('SelectImageFile')
export const SelectKeyFile = hostMethod('SelectKeyFile')
export const SelectLocalFile = hostMethod('SelectLocalFile')
export const SelectLocalFiles = hostMethod('SelectLocalFiles')
export const SelectLocalFolder = hostMethod('SelectLocalFolder')
export const SelectSSHConfig = hostMethod('SelectSSHConfig')
export const SelectSaveFolder = hostMethod('SelectSaveFolder')
export const SelectSavePath = hostMethod('SelectSavePath')
export const SetCapability = hostMethod('SetCapability')
export const SetLogOptions = hostMethod('SetLogOptions')
export const SetLogTrace = hostMethod('SetLogTrace')
export const SetSftpPathFromTerminal = hostMethod('SetSftpPathFromTerminal')
export const SetSysInfoIdle = hostMethod('SetSysInfoIdle')
export const SetSysInfoRealtime = hostMethod('SetSysInfoRealtime')
export const SetUILanguage = hostMethod('SetUILanguage')
export const SetWindowContentProtection = hostMethod('SetWindowContentProtection')
export const SftpCancelTransfer = hostMethod('SftpCancelTransfer')
export const SftpDownload = hostMethod('SftpDownload')
export const SftpDownloadFolder = hostMethod('SftpDownloadFolder')
export const SftpFolderDownloadDestination = hostMethod('SftpFolderDownloadDestination')
export const SftpList = hostMethod('SftpList')
export const SftpMkdir = hostMethod('SftpMkdir')
export const SftpRemove = hostMethod('SftpRemove')
export const SftpRename = hostMethod('SftpRename')
export const SftpUploadTarget = hostMethod('SftpUploadTarget')
export const SftpUpload = hostMethod('SftpUpload')
export const SftpUploadFolder = hostMethod('SftpUploadFolder')
export const StartSysInfoCollector = hostMethod('StartSysInfoCollector')
export const StartTunnel = hostMethod('StartTunnel')
export const StartTunnelAuthenticated = hostMethod('StartTunnelAuthenticated')
export const StartTunnelWithListenHost = hostMethod('StartTunnelWithListenHost')
export const StopSysInfoCollector = hostMethod('StopSysInfoCollector')
export const StopTunnel = hostMethod('StopTunnel')
export const SubmitSudoPassword = hostMethod('SubmitSudoPassword')
export const SyncSftpToTerminal = hostMethod('SyncSftpToTerminal')
export const TestServer = hostMethod('TestServer')
export const TestServerLogin = hostMethod('TestServerLogin')
export const TestServerLoginAuthenticated = hostMethod('TestServerLoginAuthenticated')
export const TestServers = hostMethod('TestServers')
export const UndoAuditRecord = hostMethod('UndoAuditRecord')
export const UnlockWithMasterPassword = hostMethod('UnlockWithMasterPassword')
export const UnregisterGlobalShortcut = hostMethod('UnregisterGlobalShortcut')
export const UpdateTunnel = hostMethod('UpdateTunnel')
export const UpdateTunnelWithListenHost = hostMethod('UpdateTunnelWithListenHost')
export const Write = hostMethod('Write')
export const WriteInteractive = hostMethod('WriteInteractive')
export const WriteLocalFileBase64 = hostMethod('WriteLocalFileBase64')
export const WriteRaw = hostMethod('WriteRaw')
export const WriteRawInteractive = hostMethod('WriteRawInteractive')
