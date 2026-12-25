export type NavRoute = 'hosts' | 'desktop' | 'terminal' | 'vault' | 'settings';
export type ThemeMode = 'system' | 'light' | 'dark';
export type Locale = 'en' | 'zh-CN' | 'zh-TW' | 'ja' | 'ko' | 'ru' | 'es' | 'fr' | 'de';
export type LocalePreference = 'system' | Locale;

export interface PermissionItem {
  id: string;
  status: 'granted' | 'denied' | 'unsupported' | 'not_required' | string;
}

export interface PermissionsSummary {
  screenRecording: boolean;
  accessibility: boolean;
  required?: boolean;
  platform?: string;
  items?: PermissionItem[];
}

export interface DisplayInfo {
  id: string;
  name: string;
  width: number;
  height: number;
  primary: boolean;
}

export interface HostInfo {
  hostname: string;
  os: string;
  arch: string;
  nodeId: string;
  meshId?: string;
  meshName?: string;
  app?: string;
  version?: string;
  protocolVersion?: number;
  minClientProtocol?: number;
  permissions: PermissionsSummary;
  displays: DisplayInfo[];
  pebbleLinked?: boolean;
  localPebbleDetected?: boolean;
  compat?: {
    minClientVersion: string;
  };
}

export interface MeshProfileMetadata {
  meshId: string;
  meshName?: string;
  savedAt: string;
  peerCount: number;
  active?: boolean;
}

export interface MeshProfilesListResponse {
  currentMeshId: string;
  profiles: MeshProfileMetadata[];
}

export interface AuthFailureDiagnostic {
  code: string;
  error: string;
  previousMeshId?: string;
  currentMeshId?: string;
  canRestoreBackup?: boolean;
  switchedAt?: string;
  graceRemainingMs?: number;
}

export interface HostCapabilities {
  hevc: boolean;
  h264: boolean;
  audio: boolean;
  files: boolean;
  curtain: boolean;
  autofill: boolean;
  pebbleLinked: boolean;
  autoUpdate?: boolean;
}

export type UpdateState =
  | 'idle'
  | 'checking'
  | 'up_to_date'
  | 'available'
  | 'downloading'
  | 'staging'
  | 'ready_to_install'
  | 'applying'
  | 'error';

export interface UpdateReleaseInfo {
  version: string;
  build?: number;
  tag: string;
  name?: string;
  url?: string;
  htmlUrl?: string;
  notes?: string;
  publishedAt?: string;
  prerelease?: boolean;
  yanked?: boolean;
  compat?: {
    minPeerVersion?: string;
    minNodeVersion?: string;
    minClientVersion?: string;
  };
}

export interface UpdateConfig {
  autoCheck: boolean;
  autoApply: boolean;
  autoFollowPeers: boolean;
  interval: string;
  channel: 'stable' | 'prerelease';
  proxy?: string;
}

export interface UpdateDrainStatus {
  activeViewers: number;
  activeControllers: number;
  activeTurns: number;
  deferred: boolean;
  reason?: string;
}

export interface UpdateStatus {
  currentVersion: string;
  currentBuild?: number;
  state: UpdateState;
  hasUpdate: boolean;
  latest?: UpdateReleaseInfo;
  checkedAt?: string;
  error?: string;
  errorCode?: string;
  config: UpdateConfig;
  selfUpdateSupported: boolean;
  selfUpdateReason?: string;
  installKind?: string;
  targetVersion?: string;
  progress?: number;
  drain?: UpdateDrainStatus;
}

export interface HostSettings {
  defaultPreset: 'auto' | 'low' | 'medium' | 'high' | 'ultra';
  defaultFps: 15 | 30 | 60 | 120;
  audioEnabled: boolean;
  curtainEnabled: boolean;
  allowPeerView: boolean;
  allowPeerControl: boolean;
  requireBiometricAutofill: boolean;
  clipboardClearSeconds: number;
}

export interface MeshPeer {
  id: string;
  peerId: string;
  deviceName: string;
  os?: string;
  arch?: string;
  joinedAt: string;
  lastSeenAt: string;
  online?: boolean;
  isSelf?: boolean;
  hostUrl?: string;
  desktopTarget?: string;
  source?: string;
  allowPeerView?: boolean;
  allowPeerControl?: boolean;
}

export interface TerminalTarget {
  id: string;
  name: string;
  local?: boolean;
  hostId?: string;
  os?: string;
  arch?: string;
  online: boolean;
  kind?: string;
  hostUrl?: string;
}

export interface TerminalSessionInfo {
  id: string;
  botId?: string;
  title: string;
  target: string;
  targetName?: string;
  cwd?: string;
  shell?: string;
  status: 'running' | 'exited' | string;
  exitCode?: number;
  cols: number;
  rows: number;
  createdAt?: string;
  lastActivityAt?: string;
}

export interface MeshInvite {
  id: string;
  uri: string;
  hostUrl: string;
  peerId: string;
  hostname: string;
  createdAt: string;
  expiresAt: string;
  ttlSeconds: number;
  maxUses: number;
  usedCount: number;
}

export interface MeshBootstrap {
  meshId: string;
  inviterPeerId: string;
  inviterName: string;
  hostUrl: string;
  sessionToken: string;
  role: string;
  peers: MeshPeer[];
}

export interface MeshLeaveResponse {
  ok: boolean;
  scope: 'network' | 'self';
  clearedPeers: number;
  clearedInvites: number;
  disconnectedStreams: number;
  leftAt: string;
}

export interface PendingJoinRequest {
  requestId: string;
  inviteId: string;
  deviceName: string;
  os?: string;
  arch?: string;
  peerId?: string;
  remoteAddr?: string;
  sasCode: string;
  status: 'pending' | 'approved' | 'rejected' | 'expired' | string;
  createdAt: string;
  expiresAt: string;
}

export interface PendingJoinRequestsResponse {
  requests: PendingJoinRequest[];
}

export interface VaultStatus {
  unlocked?: boolean;
  totalItems?: number;
}

export interface BootstrapResponse {
  info: HostInfo;
  capabilities: HostCapabilities;
  permissions: PermissionsSummary;
  peers: MeshPeer[];
  vaultStatus: VaultStatus;
  settings: HostSettings;
}

export interface DiagnosticsResponse {
  app: string;
  version: string;
  hostname: string;
  os: string;
  arch: string;
  uptimeSeconds: number;
  pebbleLinked: boolean;
  pebbleDaemonReachable: boolean;
  pairedPeerCount: number;
  activeInviteCount: number;
  vaultItemCount: number;
  auditEventCount: number;
}

export interface VaultItemDTO {
  id: string;
  kind: 'website_login' | 'ssh_key' | 'system_key' | 'passkey' | 'payment_card' | 'bank_account' | 'billing_address' | string;
  subtype?: string;
  subkind?: string;
  title: string;
  username: string;
  url: string;
  hosts: string[];
  targetNodeId: string;
  hasTotp: boolean;
  hasNote?: boolean;
  tags?: string[];
  sshHost?: string;
  sshPort?: number;
  envKeys?: string[];
  cardBrand?: string;
  cardLast4?: string;
  cardExpMonth?: number;
  cardExpYear?: number;
  cardNickname?: string;
  billingAddressId?: string;
  hasCvv?: boolean;
  bankName?: string;
  accountType?: string;
  accountLast4?: string;
  addrLabel?: string;
  addrCitySummary?: string;
  note?: string;
  hasRecoveryCodes?: boolean;
  otpType?: string;
  passkeyRpId?: string;
  passkeyCredentialId?: string;
  passkeyUserHandle?: string;
  externalSource?: string;
  updatedAt: string;
}

export interface VaultRevealedResponse {
  item?: VaultItemDTO;
  secret?: {
    password?: string;
    totpSecret?: string;
    privateKey?: string;
    passphrase?: string;
    note?: string;
    env?: Record<string, string>;
    recoveryCodes?: string[];
  };
  password?: string;
  note?: string;
}

export interface TOTPResponse {
  code: string;
  remainingSec: number;
  period: number;
  otpType?: string;
  counter?: number;
}

export interface AutofillFocus {
  targetNodeId?: string;
  app?: string;
  bundleId?: string;
  windowTitle?: string;
  url?: string;
  fieldRole?: string;
  isSecureField?: boolean;
  probedAt?: string;
}

export interface AutofillCandidateItem {
  id: string;
  title: string;
  username?: string;
  kind?: string;
  hasTotp?: boolean;
}

export interface AutofillCandidate {
  item: AutofillCandidateItem;
  score?: number;
  reason?: string;
  recommendedMode?: string;
  lowConfidence?: boolean;
}

export interface AutofillMatchResponse {
  focus: AutofillFocus;
  isSecureField: boolean;
  match: {
    candidates: AutofillCandidate[];
    ambiguous?: boolean;
    isOsAuthContext?: boolean;
    normalizedHost?: string;
  };
}

export interface AutofillChallenge {
  challengeId: string;
  nonce: string;
  itemId: string;
  mode: string;
  focusHash?: string;
  expiresAt?: string;
}

export interface AutofillExecuteResult {
  success?: boolean;
  errorCode?: string;
  errorMessage?: string;
  receipt?: {
    receiptId?: string;
    filledFields?: string[];
    clipboardTouched?: boolean;
    timestamp?: string;
  };
}

export interface AuditEvent {
  timestamp?: string;
  action?: string;
  itemId?: string;
  itemTitle?: string;
  targetNodeId?: string;
  mode?: string;
  outcome?: string;
  reason?: string;
}
