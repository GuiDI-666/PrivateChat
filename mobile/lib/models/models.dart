int _asInt(dynamic v, [int fallback = 0]) {
  if (v is int) return v;
  if (v is num) return v.toInt();
  if (v is String) return int.tryParse(v) ?? fallback;
  return fallback;
}

bool _asBool(dynamic v, [bool fallback = false]) {
  if (v is bool) return v;
  if (v is num) return v != 0;
  if (v is String) return v == 'true' || v == '1';
  return fallback;
}

String _asStr(dynamic v, [String fallback = '']) => v == null ? fallback : v.toString();

class UserProfile {
  final int id;
  final String account;
  final String nickname;
  final String avatarUrl;
  final String signature;
  final String role;
  final bool isServerOwner;
  final String statusPref;
  final String settingsJson;
  final bool hasRecoveryKey;
  final bool mustChangePassword;
  final int createdAt;

  const UserProfile({
    required this.id,
    required this.account,
    required this.nickname,
    this.avatarUrl = '',
    this.signature = '',
    this.role = 'user',
    this.isServerOwner = false,
    this.statusPref = 'online',
    this.settingsJson = '{}',
    this.hasRecoveryKey = false,
    this.mustChangePassword = false,
    this.createdAt = 0,
  });

  bool get isSuperAdmin => role == 'superadmin';

  factory UserProfile.fromJson(Map<String, dynamic> j) => UserProfile(
        id: _asInt(j['id']),
        account: _asStr(j['account']),
        nickname: _asStr(j['nickname'], _asStr(j['account'])),
        avatarUrl: _asStr(j['avatar_url']),
        signature: _asStr(j['signature']),
        role: _asStr(j['role'], 'user'),
        isServerOwner: _asBool(j['is_server_owner']),
        statusPref: _asStr(j['status_pref'], 'online'),
        settingsJson: _asStr(j['settings_json'], '{}'),
        hasRecoveryKey: _asBool(j['has_recovery_key']),
        mustChangePassword: _asBool(j['must_change_password']),
        createdAt: _asInt(j['created_at']),
      );
}

class PublicUser {
  final int id;
  final String account;
  final String nickname;
  final String avatarUrl;
  final String signature;
  final String role;
  final bool online;
  final String status;

  const PublicUser({
    required this.id,
    required this.account,
    required this.nickname,
    this.avatarUrl = '',
    this.signature = '',
    this.role = 'user',
    this.online = false,
    this.status = 'offline',
  });

  factory PublicUser.fromJson(Map<String, dynamic> j) => PublicUser(
        id: _asInt(j['id']),
        account: '',
        nickname: _asStr(j['nickname'], '用户'),
        avatarUrl: _asStr(j['avatar_url']),
        signature: _asStr(j['signature']),
        role: _asStr(j['role'], 'user'),
        online: _asBool(j['online']),
        status: _asStr(j['status'], 'offline'),
      );
}

class UserProfileDetail {
  final PublicUser user;
  final bool isSelf;
  final bool isFriend;
  final bool isBlocked;
  final String friendRemark;

  const UserProfileDetail({
    required this.user,
    this.isSelf = false,
    this.isFriend = false,
    this.isBlocked = false,
    this.friendRemark = '',
  });

  factory UserProfileDetail.fromJson(Map<String, dynamic> j) => UserProfileDetail(
        user: PublicUser.fromJson((j['user'] as Map<String, dynamic>?) ?? const {}),
        isSelf: _asBool(j['is_self']),
        isFriend: _asBool(j['is_friend']),
        isBlocked: _asBool(j['is_blocked']),
        friendRemark: _asStr(j['friend_remark']),
      );
}

class FriendEntry {
  final int userId;
  final String account;
  final String nickname;
  final String avatarUrl;
  final String signature;
  final String groupName;
  final String remark;
  final bool isBlocked;
  final bool online;
  final String status;

  const FriendEntry({
    required this.userId,
    required this.account,
    required this.nickname,
    this.avatarUrl = '',
    this.signature = '',
    this.groupName = '默认好友',
    this.remark = '',
    this.isBlocked = false,
    this.online = false,
    this.status = 'offline',
  });

  String get displayName => remark.trim().isNotEmpty ? remark.trim() : nickname;

  FriendEntry copyWith({bool? online, String? status}) => FriendEntry(
        userId: userId,
        account: account,
        nickname: nickname,
        avatarUrl: avatarUrl,
        signature: signature,
        groupName: groupName,
        remark: remark,
        isBlocked: isBlocked,
        online: online ?? this.online,
        status: status ?? this.status,
      );

  factory FriendEntry.fromJson(Map<String, dynamic> j) => FriendEntry(
        userId: _asInt(j['user_id']),
        account: '',
        nickname: _asStr(j['nickname'], '好友'),
        avatarUrl: _asStr(j['avatar_url']),
        signature: _asStr(j['signature']),
        groupName: _asStr(j['group_name'], '默认好友'),
        remark: _asStr(j['remark']),
        isBlocked: _asBool(j['is_blocked']),
        online: _asBool(j['online']),
        status: _asStr(j['status'], 'offline'),
      );
}

class FriendRequestItem {
  final int id;
  final int fromUserId;
  final String greeting;
  final String status;
  final int createdAt;
  final PublicUser fromUser;

  const FriendRequestItem({
    required this.id,
    required this.fromUserId,
    required this.greeting,
    required this.status,
    required this.createdAt,
    required this.fromUser,
  });

  factory FriendRequestItem.fromJson(Map<String, dynamic> j) => FriendRequestItem(
        id: _asInt(j['id']),
        fromUserId: _asInt(j['from_user_id']),
        greeting: _asStr(j['greeting']),
        status: _asStr(j['status'], 'pending'),
        createdAt: _asInt(j['created_at']),
        fromUser: PublicUser.fromJson((j['from_user'] as Map<String, dynamic>?) ?? const {}),
      );
}

class GroupInfo {
  final int id;
  final String groupNo;
  final String name;
  final String avatarUrl;
  final String description;
  final String announcement;
  final int? announcementUpdatedAt;
  final int announcementCount;
  final int pendingRequestsCount;
  final int ownerId;
  final String joinMode;
  final String inviteCode;
  final bool muteAll;
  final int fileQuotaBytes;
  final int fileTtlDays;
  final String welcomeMsg;
  final String settingsJson;
  final int createdAt;
  final int memberCount;
  final String myRole;

  const GroupInfo({
    required this.id,
    required this.groupNo,
    required this.name,
    this.avatarUrl = '',
    this.description = '',
    this.announcement = '',
    this.announcementUpdatedAt,
    this.announcementCount = 0,
    this.pendingRequestsCount = 0,
    this.ownerId = 0,
    this.joinMode = 'invite',
    this.inviteCode = '',
    this.muteAll = false,
    this.fileQuotaBytes = 2147483648,
    this.fileTtlDays = 7,
    this.welcomeMsg = '',
    this.settingsJson = '{}',
    this.createdAt = 0,
    this.memberCount = 0,
    this.myRole = 'member',
  });

  bool get isAdmin => myRole == 'owner' || myRole == 'admin';
  bool get isOwner => myRole == 'owner';

  GroupInfo mergeBroadcast(GroupInfo incoming) => GroupInfo(
        id: id,
        groupNo: incoming.groupNo.isNotEmpty ? incoming.groupNo : groupNo,
        name: incoming.name.isNotEmpty ? incoming.name : name,
        avatarUrl: incoming.avatarUrl,
        description: incoming.description,
        announcement: incoming.announcement,
        announcementUpdatedAt: incoming.announcementUpdatedAt ?? announcementUpdatedAt,
        announcementCount: incoming.announcementCount > 0 ? incoming.announcementCount : announcementCount,
        pendingRequestsCount: pendingRequestsCount,
        ownerId: incoming.ownerId > 0 ? incoming.ownerId : ownerId,
        joinMode: incoming.joinMode.isNotEmpty ? incoming.joinMode : joinMode,
        inviteCode: inviteCode,
        muteAll: incoming.muteAll,
        fileQuotaBytes: incoming.fileQuotaBytes > 0 ? incoming.fileQuotaBytes : fileQuotaBytes,
        fileTtlDays: incoming.fileTtlDays > 0 ? incoming.fileTtlDays : fileTtlDays,
        welcomeMsg: incoming.welcomeMsg,
        settingsJson: incoming.settingsJson.isNotEmpty ? incoming.settingsJson : settingsJson,
        createdAt: incoming.createdAt > 0 ? incoming.createdAt : createdAt,
        memberCount: incoming.memberCount > 0 ? incoming.memberCount : memberCount,
        myRole: myRole,
      );

  factory GroupInfo.fromJson(Map<String, dynamic> j) => GroupInfo(
        id: _asInt(j['id']),
        groupNo: _asStr(j['group_no']),
        name: _asStr(j['name']),
        avatarUrl: _asStr(j['avatar_url']),
        description: _asStr(j['description']),
        announcement: _asStr(j['announcement']),
        announcementUpdatedAt: j['announcement_updated_at'] == null ? null : _asInt(j['announcement_updated_at']),
        announcementCount: _asInt(j['announcement_count']),
        pendingRequestsCount: _asInt(j['pending_requests_count']),
        ownerId: _asInt(j['owner_id']),
        joinMode: _asStr(j['join_mode'], 'invite'),
        inviteCode: _asStr(j['invite_code']),
        muteAll: _asBool(j['mute_all']),
        fileQuotaBytes: _asInt(j['file_quota_bytes'], 2147483648),
        fileTtlDays: _asInt(j['file_ttl_days'], 7),
        welcomeMsg: _asStr(j['welcome_msg']),
        settingsJson: _asStr(j['settings_json'], '{}'),
        createdAt: _asInt(j['created_at']),
        memberCount: _asInt(j['member_count']),
        myRole: _asStr(j['my_role'], 'member'),
      );
}

class GroupAnnouncement {
  final int id;
  final int groupId;
  final String title;
  final String content;
  final bool pinned;
  final int createdBy;
  final String creatorName;
  final int createdAt;
  final int updatedAt;

  const GroupAnnouncement({
    required this.id,
    required this.groupId,
    this.title = '',
    required this.content,
    this.pinned = false,
    this.createdBy = 0,
    this.creatorName = '',
    this.createdAt = 0,
    this.updatedAt = 0,
  });

  factory GroupAnnouncement.fromJson(Map<String, dynamic> j) => GroupAnnouncement(
        id: _asInt(j['id']),
        groupId: _asInt(j['group_id']),
        title: _asStr(j['title']),
        content: _asStr(j['content']),
        pinned: _asBool(j['pinned']),
        createdBy: _asInt(j['created_by']),
        creatorName: _asStr(j['creator_name'], '管理员'),
        createdAt: _asInt(j['created_at']),
        updatedAt: _asInt(j['updated_at']),
      );
}

class GroupMemberInfo {
  final int groupId;
  final int userId;
  final String account;
  final String nickname;
  final String avatarUrl;
  final String role;
  final String cardName;
  final String title;
  final int muteUntil;
  final bool online;
  final String status;

  const GroupMemberInfo({
    required this.groupId,
    required this.userId,
    required this.account,
    required this.nickname,
    this.avatarUrl = '',
    this.role = 'member',
    this.cardName = '',
    this.title = '',
    this.muteUntil = 0,
    this.online = false,
    this.status = 'offline',
  });

  String get displayName => cardName.trim().isNotEmpty ? cardName.trim() : nickname;

  factory GroupMemberInfo.fromJson(Map<String, dynamic> j) => GroupMemberInfo(
        groupId: _asInt(j['group_id']),
        userId: _asInt(j['user_id']),
        account: '',
        nickname: _asStr(j['nickname'], '成员'),
        avatarUrl: _asStr(j['avatar_url']),
        role: _asStr(j['role'], 'member'),
        cardName: _asStr(j['card_name']),
        title: _asStr(j['title']),
        muteUntil: _asInt(j['mute_until']),
        online: _asBool(j['online']),
        status: _asStr(j['status'], 'offline'),
      );
}

class GroupJoinReqItem {
  final int id;
  final int groupId;
  final String groupName;
  final String groupNo;
  final int userId;
  final String reason;
  final int createdAt;
  final PublicUser user;

  const GroupJoinReqItem({
    required this.id,
    required this.groupId,
    this.groupName = '',
    this.groupNo = '',
    required this.userId,
    required this.reason,
    required this.createdAt,
    required this.user,
  });

  factory GroupJoinReqItem.fromJson(Map<String, dynamic> j) => GroupJoinReqItem(
        id: _asInt(j['id']),
        groupId: _asInt(j['group_id']),
        groupName: _asStr(j['group_name']),
        groupNo: _asStr(j['group_no']),
        userId: _asInt(j['user_id']),
        reason: _asStr(j['reason']),
        createdAt: _asInt(j['created_at']),
        user: PublicUser.fromJson((j['user'] as Map<String, dynamic>?) ?? const {}),
      );
}

class ChatMessage {
  final int id;
  final String clientMsgId;
  final String targetType; // dm | group
  final int targetId;
  final int senderId;
  final String senderKind; // user | bot | system
  final String kind; // text | image | voice | file | system | poll | raffle | checkin
  final String body;
  final String metaJson;
  final int? replyToId;
  final bool recalled;
  final int createdAt;
  final int expiresAt;
  final String senderName;
  final String senderAvatar;
  final String senderTitle;
  final bool sendFailed;
  final String? sendError;

  const ChatMessage({
    required this.id,
    required this.clientMsgId,
    required this.targetType,
    required this.targetId,
    required this.senderId,
    this.senderKind = 'user',
    this.kind = 'text',
    this.body = '',
    this.metaJson = '{}',
    this.replyToId,
    this.recalled = false,
    required this.createdAt,
    this.expiresAt = 0,
    this.senderName = '',
    this.senderAvatar = '',
    this.senderTitle = '',
    this.sendFailed = false,
    this.sendError,
  });

  String get stableKey => clientMsgId.isNotEmpty ? clientMsgId : id.toString();

  ChatMessage copyWith({
    int? id,
    String? body,
    String? metaJson,
    bool? recalled,
    bool? sendFailed,
    String? sendError,
  }) =>
      ChatMessage(
        id: id ?? this.id,
        clientMsgId: clientMsgId,
        targetType: targetType,
        targetId: targetId,
        senderId: senderId,
        senderKind: senderKind,
        kind: kind,
        body: body ?? this.body,
        metaJson: metaJson ?? this.metaJson,
        replyToId: replyToId,
        recalled: recalled ?? this.recalled,
        createdAt: createdAt,
        expiresAt: expiresAt,
        senderName: senderName,
        senderAvatar: senderAvatar,
        senderTitle: senderTitle,
        sendFailed: sendFailed ?? this.sendFailed,
        sendError: sendError,
      );

  factory ChatMessage.fromJson(Map<String, dynamic> j) => ChatMessage(
        id: _asInt(j['id']),
        clientMsgId: _asStr(j['client_msg_id']),
        targetType: _asStr(j['target_type'], 'group'),
        targetId: _asInt(j['target_id']),
        senderId: _asInt(j['sender_id']),
        senderKind: _asStr(j['sender_kind'], 'user'),
        kind: _asStr(j['kind'], 'text'),
        body: _asStr(j['body']),
        metaJson: _asStr(j['meta_json'], '{}'),
        replyToId: j['reply_to_id'] == null ? null : _asInt(j['reply_to_id']),
        recalled: _asBool(j['recalled']),
        createdAt: _asInt(j['created_at']),
        expiresAt: _asInt(j['expires_at']),
        senderName: _asStr(j['sender_name']),
        senderAvatar: _asStr(j['sender_avatar']),
        senderTitle: _asStr(j['sender_title']),
      );
}

class ConversationSummary {
  final String targetType; // dm | group
  final int targetId;
  final String title;
  final String avatarUrl;
  final String subtitle;
  final ChatMessage? lastMessage;
  final int unreadCount;
  final bool online;
  final String status;
  final int memberCount;
  final String groupNo;
  final String account;
  final bool pinned;
  final bool muted;
  final int peerReadId;

  const ConversationSummary({
    required this.targetType,
    required this.targetId,
    required this.title,
    this.avatarUrl = '',
    this.subtitle = '',
    this.lastMessage,
    this.unreadCount = 0,
    this.online = false,
    this.status = 'offline',
    this.memberCount = 0,
    this.groupNo = '',
    this.account = '',
    this.pinned = false,
    this.muted = false,
    this.peerReadId = 0,
  });

  String get key => '$targetType:$targetId';

  ConversationSummary copyWith({
    String? title,
    String? avatarUrl,
    String? subtitle,
    int? memberCount,
    ChatMessage? lastMessage,
    int? unreadCount,
    bool? online,
    String? status,
    bool? pinned,
    bool? muted,
    int? peerReadId,
  }) =>
      ConversationSummary(
        targetType: targetType,
        targetId: targetId,
        title: title ?? this.title,
        avatarUrl: avatarUrl ?? this.avatarUrl,
        subtitle: subtitle ?? this.subtitle,
        lastMessage: lastMessage ?? this.lastMessage,
        unreadCount: unreadCount ?? this.unreadCount,
        online: online ?? this.online,
        status: status ?? this.status,
        memberCount: memberCount ?? this.memberCount,
        groupNo: groupNo,
        account: account,
        pinned: pinned ?? this.pinned,
        muted: muted ?? this.muted,
        peerReadId: peerReadId ?? this.peerReadId,
      );

  factory ConversationSummary.fromJson(Map<String, dynamic> j) => ConversationSummary(
        targetType: _asStr(j['target_type'], 'group'),
        targetId: _asInt(j['target_id']),
        title: _asStr(j['title']),
        avatarUrl: _asStr(j['avatar_url']),
        subtitle: _asStr(j['subtitle']),
        lastMessage: j['last_message'] is Map<String, dynamic>
            ? ChatMessage.fromJson(j['last_message'] as Map<String, dynamic>)
            : null,
        unreadCount: _asInt(j['unread_count']),
        online: _asBool(j['online']),
        status: _asStr(j['status'], 'offline'),
        memberCount: _asInt(j['member_count']),
        groupNo: _asStr(j['group_no']),
        account: _asStr(j['account']),
        pinned: _asBool(j['pinned']),
        muted: _asBool(j['muted']),
        peerReadId: _asInt(j['peer_read_id']),
      );
}

class FileRecord {
  final String id;
  final String scope;
  final String targetType;
  final int targetId;
  final int uploaderId;
  final String uploaderName;
  final String filename;
  final String mimeType;
  final int sizeBytes;
  final String folder;
  final bool pinned;
  final int downloads;
  final int? expiresAt;
  final int createdAt;
  final String url;

  const FileRecord({
    required this.id,
    required this.scope,
    required this.targetType,
    required this.targetId,
    required this.uploaderId,
    this.uploaderName = '',
    required this.filename,
    this.mimeType = '',
    this.sizeBytes = 0,
    this.folder = '/',
    this.pinned = false,
    this.downloads = 0,
    this.expiresAt,
    this.createdAt = 0,
    required this.url,
  });

  factory FileRecord.fromJson(Map<String, dynamic> j) => FileRecord(
        id: _asStr(j['id']),
        scope: _asStr(j['scope']),
        targetType: _asStr(j['target_type']),
        targetId: _asInt(j['target_id']),
        uploaderId: _asInt(j['uploader_id']),
        uploaderName: _asStr(j['uploader_name']),
        filename: _asStr(j['filename']),
        mimeType: _asStr(j['mime_type']),
        sizeBytes: _asInt(j['size_bytes']),
        folder: _asStr(j['folder'], '/'),
        pinned: _asBool(j['pinned']),
        downloads: _asInt(j['downloads']),
        expiresAt: j['expires_at'] == null ? null : _asInt(j['expires_at']),
        createdAt: _asInt(j['created_at']),
        url: _asStr(j['url']),
      );
}

class VoicePeer {
  final int userId;
  final String nickname;
  final String avatarUrl;
  final bool muted;
  final bool speaking;

  const VoicePeer({
    required this.userId,
    required this.nickname,
    this.avatarUrl = '',
    this.muted = false,
    this.speaking = false,
  });

  factory VoicePeer.fromJson(Map<String, dynamic> j) => VoicePeer(
        userId: _asInt(j['user_id']),
        nickname: _asStr(j['nickname']),
        avatarUrl: _asStr(j['avatar_url']),
        muted: _asBool(j['muted']),
        speaking: _asBool(j['speaking']),
      );
}

class IncomingVoiceInvite {
  final String roomId;
  final String voiceMode;
  final int fromUserId;
  final String fromNickname;
  final String fromAvatarUrl;

  const IncomingVoiceInvite({
    required this.roomId,
    this.voiceMode = 'sfu',
    required this.fromUserId,
    required this.fromNickname,
    this.fromAvatarUrl = '',
  });

  factory IncomingVoiceInvite.fromJson(Map<String, dynamic> j) {
    final from = (j['from_user'] as Map<String, dynamic>?) ?? const {};
    return IncomingVoiceInvite(
      roomId: _asStr(j['room_id']),
      voiceMode: _asStr(j['voice_mode'], 'sfu'),
      fromUserId: _asInt(from['id']),
      fromNickname: _asStr(from['nickname'], '好友'),
      fromAvatarUrl: _asStr(from['avatar_url']),
    );
  }
}

class BootstrapInfo {
  final String serverInstanceId;
  final String serverName;
  final int userCount;
  final bool isFirstUser;
  final String registrationMode;
  final bool singleSession;
  final int msgTtlHours;
  final int groupFileTtlDays;

  const BootstrapInfo({
    this.serverInstanceId = '',
    this.serverName = 'PrivateChat',
    this.userCount = 0,
    this.isFirstUser = false,
    this.registrationMode = 'invite',
    this.singleSession = true,
    this.msgTtlHours = 24,
    this.groupFileTtlDays = 7,
  });

  factory BootstrapInfo.fromJson(Map<String, dynamic> j) => BootstrapInfo(
        serverInstanceId: _asStr(j['server_instance_id']),
        serverName: _asStr(j['server_name'], 'PrivateChat'),
        userCount: _asInt(j['user_count']),
        isFirstUser: _asBool(j['is_first_user']),
        registrationMode: _asStr(
          j['registration_mode'],
          _asBool(j['allow_public_register']) ? 'open' : 'invite',
        ),
        singleSession: _asBool(j['single_session'], true),
        msgTtlHours: _asInt(j['msg_ttl_hours'], 24),
        groupFileTtlDays: _asInt(j['group_file_ttl_days'], 7),
      );
}

class DeviceSession {
  final String id;
  final String deviceName;
  final String clientType;
  final int createdAt;
  final int expiresAt;
  final bool current;

  const DeviceSession({
    required this.id,
    required this.deviceName,
    this.clientType = 'desktop',
    required this.createdAt,
    required this.expiresAt,
    this.current = false,
  });

  factory DeviceSession.fromJson(Map<String, dynamic> j) => DeviceSession(
        id: _asStr(j['id']),
        deviceName: _asStr(j['device_name'], '未知设备'),
        clientType: _asStr(j['client_type'], 'desktop'),
        createdAt: _asInt(j['created_at']),
        expiresAt: _asInt(j['expires_at']),
        current: _asBool(j['current']),
      );
}

class AppRelease {
  final int id;
  final String version;
  final String title;
  final String notes;
  final String platform;
  final String filename;
  final int sizeBytes;
  final String sha256;
  final bool mandatory;
  final String downloadUrl;

  const AppRelease({
    required this.id,
    required this.version,
    required this.title,
    this.notes = '',
    this.platform = 'android-arm64',
    required this.filename,
    this.sizeBytes = 0,
    this.sha256 = '',
    this.mandatory = false,
    required this.downloadUrl,
  });

  factory AppRelease.fromJson(Map<String, dynamic> j) => AppRelease(
        id: _asInt(j['id']),
        version: _asStr(j['version']),
        title: _asStr(j['title']),
        notes: _asStr(j['notes']),
        platform: _asStr(j['platform'], 'android-arm64'),
        filename: _asStr(j['filename']),
        sizeBytes: _asInt(j['size_bytes']),
        sha256: _asStr(j['sha256']),
        mandatory: _asBool(j['mandatory']),
        downloadUrl: _asStr(j['download_url']),
      );
}

class SavedAccount {
  final int userId;
  final String serverInstanceId;
  final String account;
  final String nickname;
  final String avatarUrl;
  final String role;
  final bool isServerOwner;
  final String? token;
  final int lastUsed;

  const SavedAccount({
    this.userId = 0,
    this.serverInstanceId = '',
    required this.account,
    required this.nickname,
    this.avatarUrl = '',
    this.role = 'user',
    this.isServerOwner = false,
    this.token,
    this.lastUsed = 0,
  });

  SavedAccount copyWith({String? token, bool clearToken = false}) => SavedAccount(
        userId: userId,
        serverInstanceId: serverInstanceId,
        account: account,
        nickname: nickname,
        avatarUrl: avatarUrl,
        role: role,
        isServerOwner: isServerOwner,
        token: clearToken ? null : (token ?? this.token),
        lastUsed: lastUsed,
      );

  Map<String, dynamic> toJson() => {
        'user_id': userId,
        'server_instance_id': serverInstanceId,
        'account': account,
        'nickname': nickname,
        'avatar_url': avatarUrl,
        'role': role,
        'is_server_owner': isServerOwner,
        if (token != null) 'token': token,
        'last_used': lastUsed,
      };

  factory SavedAccount.fromJson(Map<String, dynamic> j) => SavedAccount(
        userId: _asInt(j['user_id']),
        serverInstanceId: _asStr(j['server_instance_id']),
        account: _asStr(j['account']),
        nickname: _asStr(j['nickname'], _asStr(j['account'])),
        avatarUrl: _asStr(j['avatar_url']),
        role: _asStr(j['role'], 'user'),
        isServerOwner: _asBool(j['is_server_owner']),
        token: j['token'] == null ? null : _asStr(j['token']),
        lastUsed: _asInt(j['last_used']),
      );
}

class GlobalLocalSearchHit {
  final String convKey;
  final String targetType;
  final int peerId;
  final ChatMessage message;

  const GlobalLocalSearchHit({
    required this.convKey,
    required this.targetType,
    required this.peerId,
    required this.message,
  });
}
