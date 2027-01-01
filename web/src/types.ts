export interface User {
  id: number;
  account: string;
  nickname: string;
  avatar_url: string;
  signature: string;
  role: 'superadmin' | 'user';
  is_server_owner?: boolean;
  status_pref: 'online' | 'busy' | 'away' | 'invisible';
  settings_json: string;
  has_recovery_key?: boolean;
  must_change_password?: boolean;
  password_changed_at?: number;
  last_login_at?: number;
  last_login_ip?: string;
  created_at: number;
  updated_at: number;
}

export interface AdminUserView {
  id: number;
  account: string;
  nickname: string;
  avatar_url: string;
  role: 'superadmin' | 'user';
  is_server_owner?: boolean;
  is_banned: boolean;
  has_recovery_key: boolean;
  must_change_password: boolean;
  last_login_at: number;
  last_login_ip: string;
  created_at: number;
  session_count: number;
  online: boolean;
  status: string;
}

export interface PublicUser {
  id: number;
  account: string;
  nickname: string;
  avatar_url: string;
  signature: string;
  role: string;
  status_pref: string;
  online: boolean;
  status: 'online' | 'busy' | 'away' | 'offline';
}

export interface FriendEntry {
  user_id: number;
  account: string;
  nickname: string;
  avatar_url: string;
  signature: string;
  status_pref: string;
  group_name: string;
  remark: string;
  is_blocked: boolean;
  created_at: number;
  online: boolean;
  status: 'online' | 'busy' | 'away' | 'offline';
}

export interface FriendRequest {
  id: number;
  from_user_id: number;
  to_user_id: number;
  greeting: string;
  status: string;
  created_at: number;
  from_user: PublicUser;
}

export interface Group {
  id: number;
  group_no: string;
  name: string;
  avatar_url: string;
  description: string;
  announcement: string;
  announcement_updated_at?: number | null;
  announcement_count?: number;
  pending_requests_count?: number;
  owner_id: number;
  join_mode: 'open' | 'approval' | 'invite';
  invite_code: string;
  mute_all: boolean;
  file_quota_bytes: number;
  file_ttl_days: number;
  welcome_msg: string;
  settings_json?: string;
  created_at: number;
  updated_at: number;
  member_count: number;
  my_role?: 'owner' | 'admin' | 'member';
}

export interface GroupAnnouncement {
  id: number;
  group_id: number;
  title: string;
  content: string;
  pinned: boolean;
  created_by: number;
  creator_name: string;
  created_at: number;
  updated_at: number;
}

export interface GroupMember {
  group_id: number;
  user_id: number;
  account: string;
  nickname: string;
  avatar_url: string;
  signature: string;
  role: 'owner' | 'admin' | 'member';
  card_name: string;
  title: string;
  mute_until: number;
  notify_pref: 'all' | 'mention' | 'mute';
  joined_at: number;
  online: boolean;
  status: 'online' | 'busy' | 'away' | 'offline';
}

export interface GroupJoinRequest {
  id: number;
  group_id: number;
  group_name?: string;
  group_no?: string;
  user_id: number;
  reason: string;
  status: string;
  created_at: number;
  user: PublicUser;
}

export interface UserProfileDetail {
  user: PublicUser;
  is_self: boolean;
  is_friend: boolean;
  is_blocked: boolean;
  friend_remark: string;
}

export interface BotCommandDef {
  command: string;
  description: string;
  usage?: string;
}

export interface BotCardField {
  label: string;
  value: string;
  short?: boolean;
}

export interface BotCardBadge {
  text: string;
  tone?: 'brand' | 'info' | 'success' | 'warn' | 'danger' | 'neutral';
}

export interface BotCardProgress {
  label?: string;
  value: number;
  max: number;
  tone?: 'brand' | 'info' | 'success' | 'warn' | 'danger' | 'neutral';
  show_percent?: boolean;
}

export interface BotCardInputOption {
  label: string;
  value: string;
}

export interface BotCardInput {
  name: string;
  label: string;
  placeholder?: string;
  type: 'text' | 'textarea' | 'number' | 'password' | 'select' | 'member_select' | 'checkbox';
  default_value?: string;
  required?: boolean;
  max_length?: number;
  min?: number;
  max?: number;
  step?: number;
  options?: BotCardInputOption[];
}

export interface BotCardPrivateModal {
  title: string;
  content: string;
  copy_text?: string;
  tone?: 'brand' | 'info' | 'success' | 'warn' | 'danger' | 'neutral';
}

export interface BotCardAction {
  id: string;
  label: string;
  style?: 'primary' | 'default' | 'danger' | 'success';
  type: 'callback' | 'command' | 'link';
  value?: string;
  url?: string;
  confirm?: string;
  role_limit?: '' | 'admin';
  disabled?: boolean;
}

export interface BotCard {
  id: string;
  bot_id?: number;
  title: string;
  subtitle?: string;
  theme?: 'brand' | 'info' | 'success' | 'warn' | 'danger' | 'neutral';
  header_tag?: string;
  badges?: BotCardBadge[];
  image_url?: string;
  markdown?: string;
  progress?: BotCardProgress;
  fields?: BotCardField[];
  inputs?: BotCardInput[];
  actions?: BotCardAction[];
  footer?: string;
  status_text?: string;
  disabled?: boolean;
  version: number;
  updated_at: number;
}

export interface BotDeliveryLog {
  id: number;
  bot_id: number;
  delivery_id: string;
  event: string;
  target_url: string;
  status_code: number;
  latency_ms: number;
  attempts: number;
  success: boolean;
  error_msg: string;
  payload_json?: string;
  created_at: number;
}

export interface BotKVItem {
  key: string;
  value: unknown;
  updated_at: number;
}

export interface BotConsoleGroup {
  id: number;
  group_no: string;
  name: string;
  avatar_url: string;
  role: 'owner' | 'admin' | string;
  member_count: number;
  bots: GroupBot[];
}

export interface BotConsoleSessionInfo {
  scope: 'server' | 'admin' | 'bot';
  label: string;
  bot_id?: number;
  group_id?: number;
  expires_at: number;
}

export interface BotConsoleOverview {
  server_name: string;
  version?: string;
  allow_external_hook: boolean;
  webhook_allow_hosts?: string[];
  enable_bot_console: boolean;
  session: BotConsoleSessionInfo;
  managed_groups: BotConsoleGroup[];
  summary: {
    group_count: number;
    bot_count: number;
    external_bots: number;
    ws_online_bots: number;
    webhook_bots: number;
  };
}

export interface GroupBot {
  id: number;
  group_id: number;
  name: string;
  description?: string;
  avatar_url: string;
  secret?: string;
  webhook_url: string;
  trigger_mode: 'mention_or_slash' | 'slash_only' | 'all';
  permissions_json: string;
  commands_json?: string;
  events_json?: string;
  is_builtin: boolean;
  enabled: boolean;
  rate_limit_per_min?: number;
  ws_online?: number;
  created_at: number;
}

export type LLMProvider = 'openai_compat' | 'anthropic' | 'gemini';

export interface GroupLLMBot {
  bot_id: number;
  group_id: number;
  name: string;
  description: string;
  avatar_url: string;
  enabled: boolean;
  trigger_mode: 'mention_or_slash' | 'slash_only' | 'all';
  rate_limit_per_min: number;
  provider: LLMProvider;
  base_url?: string;
  api_key_masked?: string;
  has_api_key: boolean;
  model: string;
  system_prompt?: string;
  temperature: number;
  max_tokens: number;
  context_messages: number;
  trigger_prefix: string;
  daily_limit: number;
  used_today: number;
  total_calls: number;
  last_error?: string;
  last_used_at: number;
  updated_at: number;
}

export interface GroupLLMBotTestResult {
  ok: boolean;
  model?: string;
  latency_ms?: number;
  reply_preview?: string;
  error?: string;
}

export interface Message {
  id: number;
  client_msg_id: string;
  target_type: 'dm' | 'group';
  target_id: number;
  sender_id: number;
  sender_kind: 'user' | 'bot' | 'system';
  bot_id?: number | null;
  kind: 'text' | 'image' | 'voice' | 'file' | 'system' | 'poll' | 'raffle' | 'checkin' | 'dice' | 'rps' | 'card';
  body: string;
  meta_json: string;
  reply_to_id?: number | null;
  recalled: boolean;
  created_at: number;
  expires_at: number;
  sender_name?: string;
  sender_avatar?: string;
  sender_title?: string;
  // Client-only optimistic delivery state
  send_failed?: boolean;
  send_error?: string;
}

export interface ConversationSummary {
  target_type: 'dm' | 'group';
  target_id: number;
  title: string;
  avatar_url: string;
  subtitle: string;
  last_message?: Message;
  unread_count: number;
  online?: boolean;
  status?: 'online' | 'busy' | 'away' | 'offline';
  member_count?: number;
  group_no?: string;
  account?: string;
  pinned?: boolean;
  muted?: boolean;
  peer_read_id?: number;
}

export interface DeviceSession {
  id: string;
  device_name: string;
  client_type?: 'desktop' | 'mobile';
  created_at: number;
  expires_at: number;
  current: boolean;
}

export interface UserPrefs {
  send_shortcut: 'enter' | 'ctrl_enter';
  sound_enabled: boolean;
  desktop_notify: boolean;
  compress_images: boolean;
}

export interface FileRecord {
  id: string;
  scope: 'chat_media' | 'group_file' | 'avatar' | 'group_avatar' | 'bot_avatar';
  target_type: 'dm' | 'group' | 'user';
  target_id: number;
  uploader_id: number;
  uploader_name?: string;
  filename: string;
  mime_type: string;
  size_bytes: number;
  sha256: string;
  folder: string;
  pinned: boolean;
  downloads: number;
  expires_at?: number | null;
  created_at: number;
  url: string;
}

export interface PollOption {
  index: number;
  text: string;
  votes: number[];
  voter_names?: string[];
}

export interface Poll {
  id: string;
  group_id: number;
  creator_id?: number;
  creator_name?: string;
  question: string;
  options: PollOption[];
  multi_select?: boolean;
  anonymous?: boolean;
  closed?: boolean;
  expires_at?: number | null;
  message_id?: number;
  total_voters?: number;
  created_by?: number;
  created_at: number;
}

export interface CheckinEntry {
  group_id: number;
  user_id: number;
  nickname: string;
  avatar_url: string;
  checkin_date: string;
  streak: number;
  total_days: number;
  points: number;
  earned_points: number;
  note: string;
  created_at: number;
}

export interface CheckinRankItem {
  user_id: number;
  nickname: string;
  avatar_url: string;
  total_days: number;
  streak: number;
  points: number;
  last_date: string;
}

export interface CheckinOverview {
  today: string;
  checked_in: boolean;
  my_stats: CheckinRankItem | null;
  today_list: CheckinEntry[];
  leaderboard: CheckinRankItem[];
}

export interface MemberPointsItem {
  group_id: number;
  user_id: number;
  nickname: string;
  avatar_url: string;
  card_name?: string;
  role?: string;
  points: number;
  rank: number;
  total_checkin_days: number;
  checkin_streak: number;
  last_checkin_date?: string;
  updated_at: number;
}

export interface PointLogEntry {
  id: number;
  group_id: number;
  user_id: number;
  nickname: string;
  delta: number;
  balance_after: number;
  reason: string;
  source: 'checkin' | 'bot' | 'admin' | string;
  operator_type: string;
  operator_id: number;
  operator_name: string;
  created_at: number;
}

export interface GroupPointsOverview {
  can_adjust?: boolean;
  my_points: MemberPointsItem | null;
  leaderboard: MemberPointsItem[];
  total_members: number;
  active_members: number;
  total_points: number;
  logs: PointLogEntry[];
}

export interface CheckinCardData {
  group_id: number;
  date: string;
  message_id: number;
  total_members: number;
  checked_in_count: number;
  checked_in_user_ids: number[];
  recent_users: CheckinEntry[];
}

export interface RaffleParticipant {
  user_id: number;
  nickname: string;
  avatar_url: string;
}

export interface GroupRaffle {
  id: string;
  group_id: number;
  creator_id: number;
  creator_name: string;
  title: string;
  prize: string;
  winner_count: number;
  status: 'open' | 'drawn' | 'cancelled';
  winners: RaffleParticipant[];
  participants: RaffleParticipant[];
  entry_count: number;
  message_id: number;
  created_at: number;
  drawn_at?: number | null;
}

export interface VoicePeer {
  user_id: number;
  nickname: string;
  avatar_url: string;
  muted: boolean;
  speaking: boolean;
}

export interface IncomingVoiceInvite {
  room_id: string;
  voice_mode?: 'sfu' | 'mesh';
  from_user: {
    id: number;
    nickname: string;
    avatar_url: string;
  };
}

export interface SystemStatus {
  version: string;
  online_users: number;
  db_size_bytes: number;
  single_session?: boolean;
  stats: {
    message_count: number;
    oldest_msg_expires?: number | null;
    chat_media_count: number;
    chat_media_bytes: number;
    group_file_count: number;
    group_file_bytes: number;
    avatar_count: number;
    avatar_bytes: number;
    oldest_file_expires?: number | null;
    user_count: number;
    group_count: number;
  };
  retention: {
    msg_ttl_hours: number;
    media_ttl_hours: number;
    group_file_ttl_days: number;
    cleanup_interval_secs: number;
    max_group_file_mb: number;
    max_group_quota_mb: number;
  };
  voice_rooms: Record<string, VoicePeer[]>;
}

export interface BootstrapInfo {
  server_instance_id?: string;
  server_name?: string;
  user_count: number;
  is_first_user: boolean;
  allow_public_register: boolean;
  registration_mode?: 'open' | 'invite' | 'closed';
  single_session?: boolean;
  msg_ttl_hours: number;
  media_ttl_hours: number;
  group_file_ttl_days: number;
  max_group_file_mb: number;
  max_chat_media_mb: number;
}

export interface InviteCode {
  code: string;
  note?: string;
  created_by: number;
  max_uses: number;
  used_count: number;
  expires_at?: number | null;
  created_at: number;
}

export interface ServerSettings {
  server_name: string;
  registration_mode: 'open' | 'invite' | 'closed';
  single_session: boolean;
  enable_web_client: boolean;
  enable_bot_console?: boolean;
  msg_ttl_hours: number;
  media_ttl_hours: number;
  group_file_ttl_days: number;
  keep_releases: number;
  max_online_users: number;
  owner_user_id: number;
}

export interface AuditLog {
  id: number;
  actor_id: number;
  actor_name: string;
  action: string;
  target_id?: number | null;
  meta_json: string;
  created_at: number;
}

export interface AppRelease {
  id: number;
  version: string;
  title: string;
  notes: string;
  platform: string;
  filename: string;
  size_bytes: number;
  sha256: string;
  mandatory: boolean;
  is_latest: boolean;
  created_by: number;
  created_at: number;
  download_url: string;
}

export interface AppUpdateInfo {
  current: string;
  latest_version: string;
  has_update: boolean;
  release: AppRelease | null;
}

export interface GroupModuleConfig {
  push_prerelease: boolean;
  push_official: boolean;
}

export interface GroupModuleSummary {
  status?: string;
  updated_at?: string;
  official_baseline_version?: number;
  latest_detected_version?: number;
  prerelease_count?: number;
  total_patches?: number;
  latest_patch?: {
    id: string;
    fromVersion: number;
    toVersion: number;
    sizeText?: string;
    uploadedAt?: string;
    isPrerelease?: boolean;
    url?: string;
  } | null;
}

export interface GroupModuleItem {
  key: string;
  name: string;
  description: string;
  category: string;
  commands: string[];
  monitor_url?: string;
  installed: boolean;
  enabled: boolean;
  config: GroupModuleConfig;
  added_by?: number;
  updated_at?: number;
  summary?: GroupModuleSummary;
  last_error?: string;
}
