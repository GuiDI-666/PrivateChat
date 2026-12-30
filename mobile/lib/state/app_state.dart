import 'dart:async';
import 'dart:convert';
import 'package:flutter/services.dart';
import 'package:material_ui/material_ui.dart';
import 'package:permission_handler/permission_handler.dart';
import 'package:shared_preferences/shared_preferences.dart';
import '../core/constants.dart';
import '../core/native_bridge.dart';
import '../core/utils.dart';
import '../models/models.dart';
import '../repositories/repositories.dart';
import '../services/account_vault.dart';
import '../services/api_client.dart';
import '../services/app_updater.dart';
import '../services/local_db.dart';
import '../services/voice_engine.dart';
import '../services/ws_client.dart';

class AppState extends ChangeNotifier {
  static const _kToken = 'pc_mobile_token';
  static const _kServerUrl = 'pc_mobile_server_url';
  static const _kServerInstanceId = 'pc_mobile_server_instance_id';
  static const _kTheme = 'pc_mobile_theme';
  static const _kSkippedUpdate = 'pc_mobile_skipped_update';

  late final ApiClient api;
  late final WsClient ws;
  late final VoiceEngine voice;
  late final AppUpdater updater;
  late final AuthRepository authRepo;
  late final ChatRepository chatRepo;
  late final GroupRepository groupRepo;
  late final AdminRepository adminRepo;

  bool booting = true;
  bool wsConnected = false;
  bool showOfflineBanner = false;
  bool _wsHasWelcomed = false;
  bool _loggingOut = false;
  bool _appInBackground = false;
  bool _isDisposed = false;
  bool _refreshInFlight = false;
  bool _refreshQueued = false;

  ThemeMode themeMode = ThemeMode.system;
  String serverInstanceId = '';
  BootstrapInfo? bootstrapInfo;

  UserProfile? user;
  String authNotice = '';
  String prefillAccount = '';
  String regRecoveryKeyToShow = '';

  List<SavedAccount> savedAccounts = [];
  List<ConversationSummary> conversations = [];
  List<FriendEntry> friends = [];
  List<FriendRequestItem> friendRequests = [];
  List<GroupJoinReqItem> pendingGroupRequests = [];
  List<GroupInfo> groups = [];
  Map<String, List<VoicePeer>> voiceRooms = {};
  IncomingVoiceInvite? incomingVoiceInvite;
  Timer? _ringTimer;

  // Active open conversation
  String? activeType;
  int? activeId;
  int _convEpoch = 0;
  int openUnreadCount = 0;
  GroupInfo? activeGroup;
  List<GroupMemberInfo> activeGroupMembers = [];
  List<ChatMessage> messages = [];
  bool hasMoreMessages = false;
  final ValueNotifier<Map<String, String>> typingNotifier = ValueNotifier<Map<String, String>>(const {});
  Map<String, String> get typingMap => typingNotifier.value;
  final Map<String, String> drafts = {};
  final Map<String, Timer> _sendTimers = {};
  final Map<String, Timer> _typingTimers = {};

  int filesVersion = 0;
  int activitiesVersion = 0;
  int announcementsVersion = 0;
  int membersVersion = 0;
  int groupMetaVersion = 0;

  AppRelease? availableUpdate;
  bool shouldPresentUpdateDialog = false;

  String? _toastMessage;
  int _toastSeq = 0;
  String? get toastMessage => _toastMessage;
  int get toastSeq => _toastSeq;

  String _ensuredCheckinKey = '';
  bool _notifPermissionRequested = false;
  Timer? _offlineBannerTimer;
  StreamSubscription<WsPacket>? _pktSub;
  StreamSubscription<bool>? _statusSub;

  AppState() {
    api = ApiClient();
    ws = WsClient(api);
    voice = VoiceEngine(api, ws);
    updater = AppUpdater(api);
    authRepo = AuthRepository(api);
    chatRepo = ChatRepository(api);
    groupRepo = GroupRepository(api);
    adminRepo = AdminRepository(api);
    api.onUnauthorized = _handleUnauthorized;
    voice.addListener(notifyListeners);
  }

  @override
  void notifyListeners() {
    if (_isDisposed) return;
    super.notifyListeners();
  }

  void sendTypingIndicator(String targetType, int targetId) {
    ws.send('chat.typing', {'target_type': targetType, 'target_id': targetId});
  }

  void reconnectRealtime() {
    ws.reconnectNow();
  }

  void _startIncomingRingAlert() {
    _stopIncomingRingAlert();
    unawaited(HapticFeedback.heavyImpact());
    unawaited(SystemSound.play(SystemSoundType.alert));
    _ringTimer = Timer.periodic(const Duration(milliseconds: 2200), (_) {
      if (incomingVoiceInvite == null) {
        _stopIncomingRingAlert();
        return;
      }
      unawaited(HapticFeedback.heavyImpact());
      unawaited(SystemSound.play(SystemSoundType.alert));
    });
  }

  void _stopIncomingRingAlert() {
    _ringTimer?.cancel();
    _ringTimer = null;
  }

  Future<void> acceptIncomingVoice() async {
    final inv = incomingVoiceInvite;
    final cur = user;
    if (inv == null || cur == null) return;
    _stopIncomingRingAlert();
    incomingVoiceInvite = null;
    notifyListeners();
    await voice.join(
      roomId: inv.roomId,
      roomTitle: inv.fromNickname,
      currentUserId: cur.id,
    );
  }

  void rejectIncomingVoice() {
    final inv = incomingVoiceInvite;
    if (inv == null) return;
    _stopIncomingRingAlert();
    incomingVoiceInvite = null;
    ws.send('rtc.reject', {'room_id': inv.roomId, 'reason': 'declined'});
    notifyListeners();
  }

  String get localScope => user == null ? '' : makeLocalScope(serverInstanceId, user!.id);

  int get totalUnread =>
      conversations.fold<int>(0, (s, c) => s + (c.muted ? 0 : c.unreadCount));

  int get totalVoicePeers =>
      voiceRooms.values.fold<int>(0, (s, list) => s + list.length);

  String? get activeConvKey =>
      (activeType != null && activeId != null) ? '$activeType:$activeId' : null;

  ConversationSummary? get activeConversation {
    if (activeType == null || activeId == null) return null;
    for (final c in conversations) {
      if (c.targetType == activeType && c.targetId == activeId) return c;
    }
    if (activeType == 'group' && activeGroup != null) {
      return ConversationSummary(
        targetType: 'group',
        targetId: activeGroup!.id,
        title: activeGroup!.name,
        avatarUrl: activeGroup!.avatarUrl,
        subtitle: activeGroup!.description,
        memberCount: activeGroup!.memberCount,
        groupNo: activeGroup!.groupNo,
      );
    }
    return null;
  }

  String? get activeRoomId {
    if (activeType == null || activeId == null || user == null) return null;
    if (activeType == 'group') return 'group:$activeId';
    final a = user!.id < activeId! ? user!.id : activeId!;
    final b = user!.id > activeId! ? user!.id : activeId!;
    return 'dm:$a-$b';
  }

  void showToast(String msg) {
    _toastMessage = msg;
    _toastSeq++;
    notifyListeners();
  }

  void setAppLifecycle(AppLifecycleState state) {
    _appInBackground = state != AppLifecycleState.resumed;
    if (state == AppLifecycleState.resumed && user != null) {
      ws.checkAlive();
      if (activeType == 'group' && activeId != null) {
        ensureDailyCheckinCard(activeId!);
      }
    }
  }

  String get serverUrl => api.baseUrl;

  Future<String?> updateServerUrl(String rawUrl) async {
    if (!AppConstants.allowCustomServer) {
      return '当前正式版客户端已锁定服务器地址';
    }
    final trimmed = rawUrl.trim().replaceAll(RegExp(r'/+$'), '');
    final uri = Uri.tryParse(trimmed);
    if (uri == null || (uri.scheme != 'http' && uri.scheme != 'https') || uri.host.isEmpty) {
      return '请输入合法的服务器地址（如 https://chat.example.com 或 http://192.168.1.10:8090）';
    }
    final clean = uri.hasPort ? '${uri.scheme}://${uri.host}:${uri.port}' : '${uri.scheme}://${uri.host}';
    final prefs = await SharedPreferences.getInstance();
    await prefs.setString(_kServerUrl, clean);
    api.configure(baseUrl: clean);
    bootstrapInfo = null;
    notifyListeners();
    await probeBootstrap();
    savedAccounts = await AccountVault.loadAll(serverInstanceId);
    notifyListeners();
    return null;
  }

  Future<void> resetServerUrl() async {
    final prefs = await SharedPreferences.getInstance();
    await prefs.remove(_kServerUrl);
    api.configure(baseUrl: AppConstants.defaultServerUrl);
    bootstrapInfo = null;
    notifyListeners();
    await probeBootstrap();
    savedAccounts = await AccountVault.loadAll(serverInstanceId);
    notifyListeners();
  }

  Future<void> init() async {
    final prefs = await SharedPreferences.getInstance();
    final themeStr = prefs.getString(_kTheme) ?? 'system';
    themeMode = switch (themeStr) {
      'light' => ThemeMode.light,
      'dark' => ThemeMode.dark,
      _ => ThemeMode.system,
    };
    serverInstanceId = prefs.getString(_kServerInstanceId) ?? '';
    final savedServer = AppConstants.allowCustomServer
        ? (prefs.getString(_kServerUrl) ?? '').trim()
        : '';
    final initialServer = savedServer.isNotEmpty ? savedServer : AppConstants.defaultServerUrl;
    final devModel = await NativeBridge.getDeviceModel();
    api.configure(baseUrl: initialServer, deviceName: devModel);

    await probeBootstrap();
    savedAccounts = await AccountVault.loadAll(serverInstanceId);

    final savedTok = prefs.getString(_kToken) ?? '';
    if (savedTok.isNotEmpty) {
      api.setToken(savedTok);
      try {
        final me = await api.get('/api/auth/me');
        final sid = (me['server_instance_id'] ?? '').toString();
        if (sid.isNotEmpty) await _rememberServerInstance(sid);
        final u = UserProfile.fromJson(me['user'] as Map<String, dynamic>);
        user = u;
        savedAccounts = await AccountVault.upsert(u, token: savedTok, serverInstanceId: serverInstanceId);
        _startRealtimeSession();
      } catch (_) {
        api.clearToken();
        await prefs.remove(_kToken);
      }
    }

    booting = false;
    notifyListeners();
    unawaited(checkForUpdates(manual: false));
  }

  Future<void> probeBootstrap() async {
    try {
      final res = await api.get('/api/auth/bootstrap');
      bootstrapInfo = BootstrapInfo.fromJson(res);
      if (bootstrapInfo!.serverInstanceId.isNotEmpty) {
        await _rememberServerInstance(bootstrapInfo!.serverInstanceId);
      }
      savedAccounts = await AccountVault.loadAll(serverInstanceId);
      notifyListeners();
    } catch (_) {}
  }

  Future<void> _rememberServerInstance(String sid) async {
    final clean = sid.trim();
    if (clean.isEmpty) return;
    serverInstanceId = clean;
    final prefs = await SharedPreferences.getInstance();
    await prefs.setString(_kServerInstanceId, clean);
  }

  Future<void> setThemeMode(ThemeMode mode) async {
    themeMode = mode;
    final prefs = await SharedPreferences.getInstance();
    await prefs.setString(
      _kTheme,
      switch (mode) {
        ThemeMode.light => 'light',
        ThemeMode.dark => 'dark',
        ThemeMode.system => 'system',
      },
    );
    notifyListeners();
  }

  Future<void> checkForUpdates({bool manual = false}) async {
    try {
      final res = await updater.check();
      if (res.hasUpdate && res.release != null) {
        availableUpdate = res.release;
        final prefs = await SharedPreferences.getInstance();
        final skipped = prefs.getString(_kSkippedUpdate) ?? '';
        if (manual || res.release!.mandatory || skipped != res.release!.version) {
          shouldPresentUpdateDialog = true;
        }
        notifyListeners();
      } else {
        availableUpdate = null;
        if (manual) showToast('当前已是最新版本（V${AppConstants.appVersion}）');
        notifyListeners();
      }
    } catch (_) {
      if (manual) showToast('检查更新失败，请确认网络连接');
    }
  }

  Future<void> skipUpdateVersion(String version) async {
    final prefs = await SharedPreferences.getInstance();
    await prefs.setString(_kSkippedUpdate, version);
    shouldPresentUpdateDialog = false;
    notifyListeners();
  }

  void dismissUpdateDialog() {
    shouldPresentUpdateDialog = false;
    notifyListeners();
  }

  void openUpdateDialog() {
    if (availableUpdate != null) {
      shouldPresentUpdateDialog = true;
      notifyListeners();
    }
  }

  Future<void> onAuthSuccess({
    required UserProfile loggedUser,
    required String token,
    String? srvInstanceId,
    bool kickedPrevious = false,
    String? recoveryKey,
    bool userSetRecoveryKey = false,
  }) async {
    _loggingOut = false;
    if (srvInstanceId != null && srvInstanceId.isNotEmpty) {
      await _rememberServerInstance(srvInstanceId);
    }
    api.setToken(token);
    final prefs = await SharedPreferences.getInstance();
    await prefs.setString(_kToken, token);
    authNotice = '';
    prefillAccount = '';
    user = loggedUser;
    savedAccounts = await AccountVault.upsert(
      loggedUser,
      token: token,
      serverInstanceId: serverInstanceId,
    );
    if (recoveryKey != null && recoveryKey.isNotEmpty && !userSetRecoveryKey) {
      regRecoveryKeyToShow = recoveryKey;
    }
    _startRealtimeSession();
    notifyListeners();

    if (loggedUser.mustChangePassword) {
      showToast('管理员已重置密码，请前往设置修改密码');
    } else if (kickedPrevious) {
      showToast('登录成功，已下线该账号的其他手机会话');
    }
  }

  void clearRecoveryKeyDialog() {
    regRecoveryKeyToShow = '';
    notifyListeners();
  }

  void dismissAuthNotice() {
    authNotice = '';
    notifyListeners();
  }

  Future<void> quickSwitchToAccount(SavedAccount acc) async {
    if (user != null && acc.account == user!.account) return;
    if (user != null && api.token.isNotEmpty) {
      savedAccounts = await AccountVault.upsert(
        user!,
        token: api.token,
        serverInstanceId: serverInstanceId,
      );
    }
    if (acc.token == null || acc.token!.isEmpty) {
      await switchToAddAccount(prefill: acc.account);
      return;
    }
    _loggingOut = true;
    await voice.leave();
    _stopRealtimeSession();
    api.setToken(acc.token!);
    try {
      final res = await api.get('/api/auth/me');
      final sid = (res['server_instance_id'] ?? '').toString();
      if (sid.isNotEmpty) await _rememberServerInstance(sid);
      final u = UserProfile.fromJson(res['user'] as Map<String, dynamic>);
      final prefs = await SharedPreferences.getInstance();
      await prefs.setString(_kToken, acc.token!);
      _resetSessionData();
      user = u;
      authNotice = '';
      prefillAccount = '';
      savedAccounts = await AccountVault.upsert(
        u,
        token: acc.token!,
        serverInstanceId: serverInstanceId,
      );
      _loggingOut = false;
      _startRealtimeSession();
      showToast('已切换至 ${u.nickname}');
      notifyListeners();
    } catch (_) {
      savedAccounts = await AccountVault.clearToken(acc.account, serverInstanceId);
      api.clearToken(acc.token!);
      final prefs = await SharedPreferences.getInstance();
      await prefs.remove(_kToken);
      _resetSessionData();
      user = null;
      prefillAccount = acc.account;
      authNotice = '账号 @${acc.account} 的快捷凭证已失效，请重新输入密码';
      _loggingOut = false;
      notifyListeners();
    }
  }

  Future<void> switchToAddAccount({String prefill = ''}) async {
    _loggingOut = true;
    if (user != null && api.token.isNotEmpty) {
      savedAccounts = await AccountVault.upsert(
        user!,
        token: api.token,
        serverInstanceId: serverInstanceId,
      );
    }
    await voice.leave();
    _stopRealtimeSession();
    api.clearToken();
    final prefs = await SharedPreferences.getInstance();
    await prefs.remove(_kToken);
    _resetSessionData();
    user = null;
    authNotice = '';
    prefillAccount = prefill;
    _loggingOut = false;
    notifyListeners();
  }

  Future<void> removeSavedAccount(String account) async {
    savedAccounts = await AccountVault.remove(account, serverInstanceId);
    notifyListeners();
  }

  Future<void> logout() async {
    _loggingOut = true;
    final curTok = api.token;
    final curAcc = user?.account ?? '';
    await voice.leave();
    _stopRealtimeSession();
    try {
      await api.post('/api/auth/logout');
    } catch (_) {}
    if (curAcc.isNotEmpty) {
      savedAccounts = await AccountVault.clearToken(curAcc, serverInstanceId);
    }
    api.clearToken(curTok);
    final prefs = await SharedPreferences.getInstance();
    await prefs.remove(_kToken);
    _resetSessionData();
    user = null;
    authNotice = '';
    prefillAccount = '';
    _loggingOut = false;
    notifyListeners();
  }

  void _handleUnauthorized() async {
    if (_loggingOut || user == null) return;
    _loggingOut = true;
    final curTok = api.token;
    final curAcc = user?.account ?? '';
    if (curAcc.isNotEmpty) {
      savedAccounts = await AccountVault.clearToken(curAcc, serverInstanceId);
    }
    await voice.leave();
    _stopRealtimeSession();
    api.clearToken(curTok);
    final prefs = await SharedPreferences.getInstance();
    await prefs.remove(_kToken);
    _resetSessionData();
    user = null;
    authNotice = '登录已过期或该账号已在其他手机设备登录，请重新登录';
    _loggingOut = false;
    notifyListeners();
  }

  void _resetSessionData() {
    _convEpoch++;
    for (final t in _sendTimers.values) {
      t.cancel();
    }
    _sendTimers.clear();
    for (final t in _typingTimers.values) {
      t.cancel();
    }
    _typingTimers.clear();
    conversations = [];
    friends = [];
    friendRequests = [];
    pendingGroupRequests = [];
    groups = [];
    voiceRooms = {};
    _stopIncomingRingAlert();
    incomingVoiceInvite = null;
    activeType = null;
    activeId = null;
    openUnreadCount = 0;
    activeGroup = null;
    activeGroupMembers = [];
    messages = [];
    hasMoreMessages = false;
    typingNotifier.value = const {};
    drafts.clear();
    _ensuredCheckinKey = '';
  }

  void _startRealtimeSession() {
    _stopRealtimeSession();
    _wsHasWelcomed = false;
    unawaited(_ensureNotificationPermission());
    unawaited(refreshAll());
    _statusSub = ws.statusStream.listen((connected) {
      wsConnected = connected;
      _offlineBannerTimer?.cancel();
      if (connected || user == null) {
        showOfflineBanner = false;
      } else {
        _offlineBannerTimer = Timer(const Duration(milliseconds: 1800), () {
          if (!wsConnected && user != null) {
            showOfflineBanner = true;
            notifyListeners();
          }
        });
      }
      notifyListeners();
    });
    _pktSub = ws.packets.listen(_handleWsPacket);
    ws.connect();
  }

  void _stopRealtimeSession() {
    _offlineBannerTimer?.cancel();
    _offlineBannerTimer = null;
    _pktSub?.cancel();
    _pktSub = null;
    _statusSub?.cancel();
    _statusSub = null;
    ws.disconnect();
    wsConnected = false;
    showOfflineBanner = false;
  }

  Future<void> _ensureNotificationPermission() async {
    if (_notifPermissionRequested) return;
    _notifPermissionRequested = true;
    try {
      final st = await Permission.notification.status;
      if (st.isDenied) {
        await Permission.notification.request();
      }
    } catch (_) {}
  }

  Future<void> refreshMe() async {
    if (user == null) return;
    try {
      final res = await api.get('/api/auth/me');
      final u = UserProfile.fromJson(res['user'] as Map<String, dynamic>);
      user = u;
      savedAccounts = await AccountVault.upsert(u, token: api.token, serverInstanceId: serverInstanceId);
      notifyListeners();
    } catch (_) {}
  }

  Future<void> refreshAll() async {
    final startUid = user?.id;
    final startScope = localScope;
    if (startUid == null || startScope.isEmpty) return;
    if (_refreshInFlight) {
      _refreshQueued = true;
      return;
    }
    _refreshInFlight = true;
    try {
      final results = await Future.wait([
        api.get('/api/conversations'),
        api.get('/api/friends'),
        api.get('/api/friends/requests'),
        api.get('/api/groups'),
        api.get('/api/rtc/rooms'),
      ]);
      List<GroupJoinReqItem> nextPending = pendingGroupRequests;
      try {
        nextPending = await groupRepo.listMyPendingJoinRequests();
      } catch (_) {}
      if (_isDisposed || user?.id != startUid || localScope != startScope) return;
      conversations = ((results[0]['conversations'] as List?) ?? const [])
          .whereType<Map<String, dynamic>>()
          .map(ConversationSummary.fromJson)
          .toList();
      friends = ((results[1]['friends'] as List?) ?? const [])
          .whereType<Map<String, dynamic>>()
          .map(FriendEntry.fromJson)
          .toList();
      friendRequests = ((results[2]['requests'] as List?) ?? const [])
          .whereType<Map<String, dynamic>>()
          .map(FriendRequestItem.fromJson)
          .toList();
      groups = ((results[3]['groups'] as List?) ?? const [])
          .whereType<Map<String, dynamic>>()
          .map(GroupInfo.fromJson)
          .toList();
      pendingGroupRequests = nextPending;
      final rawRooms = results[4]['rooms'];
      final parsedRooms = <String, List<VoicePeer>>{};
      if (rawRooms is Map) {
        rawRooms.forEach((k, v) {
          if (v is List) {
            parsedRooms[k.toString()] = v
                .whereType<Map<String, dynamic>>()
                .map(VoicePeer.fromJson)
                .toList();
          }
        });
      }
      voiceRooms = parsedRooms;
      notifyListeners();
    } catch (_) {} finally {
      _refreshInFlight = false;
      if (_refreshQueued && !_isDisposed && user != null) {
        _refreshQueued = false;
        unawaited(refreshAll());
      }
    }
  }

  Future<void> loadGroupDetail(int groupId) async {
    final epoch = _convEpoch;
    try {
      final res = await Future.wait([
        api.get('/api/groups/$groupId'),
        api.get('/api/groups/$groupId/members'),
      ]);
      if (epoch == _convEpoch && activeType == 'group' && activeId == groupId) {
        activeGroup = GroupInfo.fromJson(res[0]['group'] as Map<String, dynamic>);
        activeGroupMembers = ((res[1]['members'] as List?) ?? const [])
            .whereType<Map<String, dynamic>>()
            .map(GroupMemberInfo.fromJson)
            .toList();
        notifyListeners();
      }
    } catch (_) {}
  }

  Future<void> ensureDailyCheckinCard(int groupId) async {
    final cur = user;
    if (cur == null) return;
    final key = '$groupId:${localDateStr()}';
    if (_ensuredCheckinKey == key) return;
    _ensuredCheckinKey = key;
    try {
      final res = await api.post('/api/groups/$groupId/checkin/ensure');
      if (res['created'] == true && res['message'] is Map<String, dynamic>) {
        final msg = ChatMessage.fromJson(res['message'] as Map<String, dynamic>);
        if (msg.id > 0) {
          await LocalMessageDB.saveMessages(localScope, cur.id, [msg]);
          if (activeType == 'group' && activeId == groupId) {
            _upsertActiveMessage(msg);
          }
        }
      }
    } catch (_) {
      _ensuredCheckinKey = '';
    }
  }

  Future<void> openConversation(String type, int id) async {
    _convEpoch++;
    final existing = conversations.where((c) => c.targetType == type && c.targetId == id).firstOrNull;
    activeType = type;
    activeId = id;
    openUnreadCount = existing?.unreadCount ?? 0;
    messages = [];
    hasMoreMessages = false;
    activeGroup = null;
    activeGroupMembers = [];
    notifyListeners();

    unawaited(loadMessages(type, id));
    if (type == 'group') {
      unawaited(loadGroupDetail(id));
      unawaited(ensureDailyCheckinCard(id));
    }
  }

  void closeConversation() {
    _convEpoch++;
    activeType = null;
    activeId = null;
    openUnreadCount = 0;
    activeGroup = null;
    activeGroupMembers = [];
    messages = [];
    notifyListeners();
  }

  List<ChatMessage> _mergePreservingUnsent(List<ChatMessage> prev, List<ChatMessage> incoming) {
    final map = <String, ChatMessage>{};
    for (final m in incoming) {
      map[m.stableKey] = m;
    }
    for (final m in prev) {
      if (m.id < 0 && !map.containsKey(m.stableKey)) {
        map[m.stableKey] = m;
      }
    }
    final sorted = map.values.toList()
      ..sort((a, b) {
        final c = a.createdAt.compareTo(b.createdAt);
        return c != 0 ? c : a.id.compareTo(b.id);
      });
    return sorted;
  }

  Future<void> loadMessages(String type, int id, {int beforeId = 0, int beforeCreatedAt = 0}) async {
    final cur = user;
    final scope = localScope;
    if (cur == null || scope.isEmpty) return;
    final epoch = _convEpoch;
    final ck = '$type:$id';
    final grp = type == 'group' ? groups.where((g) => g.id == id).firstOrNull : null;
    final minTs = (grp != null && grp.createdAt > 60) ? grp.createdAt - 60 : 0;

    if (beforeId == 0 && beforeCreatedAt == 0) {
      final cached = await LocalMessageDB.getConversationMessagesPage(
        scope,
        ck,
        minCreatedAt: minTs,
        limit: 250,
      );
      if (epoch == _convEpoch && activeType == type && activeId == id && cached.messages.isNotEmpty) {
        messages = _mergePreservingUnsent(messages, cached.messages);
        hasMoreMessages = cached.hasMoreLocal;
        notifyListeners();
      }
    }

    try {
      List<ChatMessage> serverList = const [];
      if (beforeId > 0 || beforeCreatedAt == 0) {
        final q = '/api/messages?target_type=$type&target_id=$id&limit=50${beforeId > 0 ? '&before_id=$beforeId' : ''}';
        final res = await api.get(q);
        if (epoch != _convEpoch || activeType != type || activeId != id) return;
        serverList = ((res['messages'] as List?) ?? const [])
            .whereType<Map<String, dynamic>>()
            .map(ChatMessage.fromJson)
            .toList();
      }
      if (serverList.isNotEmpty) {
        await LocalMessageDB.saveMessages(scope, cur.id, serverList);
      }
      if (epoch != _convEpoch || activeType != type || activeId != id) return;

      if (beforeId > 0 || beforeCreatedAt > 0) {
        final olderLocal = beforeCreatedAt > 0
            ? await LocalMessageDB.getConversationMessagesPage(
                scope,
                ck,
                minCreatedAt: minTs,
                limit: 100,
                beforeCreatedAt: beforeCreatedAt,
              )
            : (messages: <ChatMessage>[], hasMoreLocal: false);
        if (epoch != _convEpoch || activeType != type || activeId != id) return;
        hasMoreMessages = serverList.length >= 50 || olderLocal.hasMoreLocal;
        final merged = <String, ChatMessage>{};
        for (final m in [...olderLocal.messages, ...serverList, ...messages]) {
          merged[m.stableKey] = m;
        }
        final sorted = merged.values.toList()
          ..sort((a, b) {
            final c = a.createdAt.compareTo(b.createdAt);
            return c != 0 ? c : a.id.compareTo(b.id);
          });
        messages = sorted;
      } else {
        final merged = await LocalMessageDB.getConversationMessagesPage(
          scope,
          ck,
          minCreatedAt: minTs,
          limit: 250,
        );
        if (epoch != _convEpoch || activeType != type || activeId != id) return;
        hasMoreMessages = serverList.length >= 50 || merged.hasMoreLocal;
        messages = _mergePreservingUnsent(
          messages,
          merged.messages.isNotEmpty ? merged.messages : serverList,
        );
        if (serverList.isNotEmpty) {
          final lastId = serverList.last.id;
          unawaited(
            api.post('/api/messages/read', {
              'target_type': type,
              'target_id': id,
              'last_read_msg_id': lastId,
            }).catchError((_) => <String, dynamic>{}),
          );
          conversations = conversations
              .map((c) => (c.targetType == type && c.targetId == id) ? c.copyWith(unreadCount: 0) : c)
              .toList();
        }
      }
      notifyListeners();
    } catch (_) {
      if (beforeCreatedAt > 0) {
        final olderLocal = await LocalMessageDB.getConversationMessagesPage(
          scope,
          ck,
          minCreatedAt: minTs,
          limit: 100,
          beforeCreatedAt: beforeCreatedAt,
        );
        if (epoch != _convEpoch || activeType != type || activeId != id) return;
        hasMoreMessages = olderLocal.hasMoreLocal;
        if (olderLocal.messages.isNotEmpty) {
          final merged = <String, ChatMessage>{};
          for (final m in [...olderLocal.messages, ...messages]) {
            merged[m.stableKey] = m;
          }
          final sorted = merged.values.toList()
            ..sort((a, b) {
              final c = a.createdAt.compareTo(b.createdAt);
              return c != 0 ? c : a.id.compareTo(b.id);
            });
          messages = sorted;
        }
        notifyListeners();
      }
    }
  }

  void _upsertActiveMessage(ChatMessage msg) {
    messages = upsertOrderedMessages(messages, msg);
    notifyListeners();
  }

  void sendMessage({
    required String targetType,
    required int targetId,
    required String kind,
    required String body,
    String metaJson = '{}',
    int? replyToId,
    String? retryClientMsgId,
  }) {
    final cur = user;
    if (cur == null) return;
    final cid = retryClientMsgId ?? makeClientMsgId();
    final sent = ws.send(
      'msg.send',
      {
        'client_msg_id': cid,
        'target_type': targetType,
        'target_id': targetId,
        'kind': kind,
        'body': body,
        'meta_json': metaJson,
        'reply_to_id': ?replyToId,
      },
      cid,
    );

    if (retryClientMsgId != null) {
      messages = messages
          .map((m) => m.clientMsgId == cid ? m.copyWith(sendFailed: !sent, sendError: sent ? null : '连接断开，点击重发') : m)
          .toList();
    } else {
      final now = DateTime.now().millisecondsSinceEpoch ~/ 1000;
      final optimistic = ChatMessage(
        id: -DateTime.now().millisecondsSinceEpoch,
        clientMsgId: cid,
        targetType: targetType,
        targetId: targetId,
        senderId: cur.id,
        senderKind: 'user',
        kind: kind,
        body: body,
        metaJson: metaJson,
        replyToId: replyToId,
        createdAt: now,
        expiresAt: now + 86400,
        senderName: cur.nickname,
        senderAvatar: cur.avatarUrl,
        sendFailed: !sent,
        sendError: sent ? null : '当前连接断开，点击重发',
      );
      if (activeType == targetType && activeId == targetId) {
        messages = upsertOrderedMessages(messages, optimistic);
      }
    }
    if (sent) {
      _scheduleSendTimeout(cid);
    } else {
      showToast('当前连接断开，重连后可点击红色感叹号重发');
    }
    notifyListeners();
  }

  void _scheduleSendTimeout(String cid) {
    _sendTimers[cid]?.cancel();
    _sendTimers[cid] = Timer(const Duration(seconds: 8), () {
      _sendTimers.remove(cid);
      messages = messages
          .map((m) => (m.clientMsgId == cid && m.id < 0)
              ? m.copyWith(sendFailed: true, sendError: '发送超时，点击重发')
              : m)
          .toList();
      notifyListeners();
    });
  }

  void recallMessage(int messageId) {
    ws.send('msg.recall', {'message_id': messageId});
  }

  Future<void> deleteLocalMessage(String clientMsgId) async {
    await LocalMessageDB.deleteSingle(localScope, clientMsgId);
    messages = messages.where((m) => m.clientMsgId != clientMsgId).toList();
    notifyListeners();
  }

  void setDraft(String convKey, String text) {
    if (text.trim().isEmpty) {
      if (drafts.remove(convKey) != null) notifyListeners();
    } else {
      drafts[convKey] = text;
    }
  }

  Future<void> toggleConversationMeta(ConversationSummary c, {bool? pinned, bool? muted}) async {
    try {
      await api.post('/api/conversations/meta', {
        'target_type': c.targetType,
        'target_id': c.targetId,
        'pinned': ?pinned,
        'muted': ?muted,
      });
      conversations = conversations
          .map((x) => (x.targetType == c.targetType && x.targetId == c.targetId)
              ? x.copyWith(pinned: pinned ?? x.pinned, muted: muted ?? x.muted)
              : x)
          .toList();
      if (pinned != null) showToast(pinned ? '已置顶会话' : '已取消置顶');
      if (muted != null) showToast(muted ? '已开启免打扰' : '已恢复消息提醒');
      notifyListeners();
    } catch (e) {
      showToast(e.toString());
    }
  }

  Future<void> markAllConversationsRead() async {
    final unread = conversations.where((c) => c.unreadCount > 0 && (c.lastMessage?.id ?? 0) > 0).toList();
    conversations = conversations.map((c) => c.copyWith(unreadCount: 0)).toList();
    notifyListeners();
    await Future.wait(
      unread.map(
        (c) => api.post('/api/messages/read', {
          'target_type': c.targetType,
          'target_id': c.targetId,
          'last_read_msg_id': c.lastMessage!.id,
        }).catchError((_) => <String, dynamic>{}),
      ),
    );
    showToast('已将全部会话标为已读');
  }

  void _handleWsPacket(WsPacket pkt) {
    final cur = user;
    if (cur == null) return;

    switch (pkt.type) {
      case 'sys.welcome':
        if (pkt.payload is Map && pkt.payload['active_voice_rooms'] is Map) {
          final parsed = <String, List<VoicePeer>>{};
          (pkt.payload['active_voice_rooms'] as Map).forEach((k, v) {
            if (v is List) {
              parsed[k.toString()] = v.whereType<Map<String, dynamic>>().map(VoicePeer.fromJson).toList();
            }
          });
          voiceRooms = parsed;
        }
        if (_wsHasWelcomed) {
          unawaited(refreshAll());
          if (activeType != null && activeId != null) {
            unawaited(loadMessages(activeType!, activeId!));
            if (activeType == 'group') unawaited(loadGroupDetail(activeId!));
          }
        }
        _wsHasWelcomed = true;
        notifyListeners();
      case 'msg.ack':
        if (pkt.payload is Map && pkt.payload['message'] is Map<String, dynamic>) {
          final m = ChatMessage.fromJson(pkt.payload['message'] as Map<String, dynamic>);
          _sendTimers.remove(m.clientMsgId)?.cancel();
          unawaited(LocalMessageDB.saveMessages(localScope, cur.id, [m]));
          final tType = m.targetType;
          final tId = tType == 'group' ? m.targetId : (m.senderId == cur.id ? m.targetId : m.senderId);
          if (activeType == tType && activeId == tId) {
            _upsertActiveMessage(m.copyWith(sendFailed: false, sendError: null));
          }
        }
      case 'msg.deliver':
        if (pkt.payload is Map<String, dynamic>) {
          final m = ChatMessage.fromJson(pkt.payload as Map<String, dynamic>);
          unawaited(LocalMessageDB.saveMessages(localScope, cur.id, [m]));
          final tType = m.targetType;
          final tId = tType == 'group' ? m.targetId : (m.senderId == cur.id ? m.targetId : m.senderId);
          final isOpen = activeType == tType && activeId == tId;
          final isFromOther = !(m.senderKind == 'user' && m.senderId == cur.id);

          if (isOpen) {
            _upsertActiveMessage(m);
            if (m.id > 0) {
              unawaited(
                api.post('/api/messages/read', {
                  'target_type': tType,
                  'target_id': tId,
                  'last_read_msg_id': m.id,
                }).catchError((_) => <String, dynamic>{}),
              );
            }
          }

          final idx = conversations.indexWhere((c) => c.targetType == tType && c.targetId == tId);
          if (idx == -1) {
            unawaited(refreshAll());
          } else {
            final target = conversations[idx];
            final updated = [...conversations]..removeAt(idx);
            final nextItem = target.copyWith(
              lastMessage: m,
              unreadCount: (!isOpen && isFromOther) ? target.unreadCount + 1 : target.unreadCount,
            );
            final insertAt = nextItem.pinned
                ? 0
                : updated.indexWhere((c) => !c.pinned);
            if (insertAt < 0) {
              updated.add(nextItem);
            } else {
              updated.insert(insertAt, nextItem);
            }
            conversations = updated;
            if (isFromOther && !target.muted && (_appInBackground || !isOpen)) {
              unawaited(
                NativeBridge.showNotification(
                  m.senderName.isNotEmpty ? m.senderName : target.title,
                  messagePreviewText(m),
                ),
              );
            }
            notifyListeners();
          }
        }
      case 'chat.read':
        if (pkt.payload is Map) {
          final tt = pkt.payload['target_type']?.toString();
          final tid = (pkt.payload['target_id'] as num?)?.toInt() ?? 0;
          final lastId = (pkt.payload['last_read_msg_id'] as num?)?.toInt() ?? 0;
          if (tt == 'dm' && tid > 0) {
            conversations = conversations
                .map((c) => (c.targetType == 'dm' && c.targetId == tid)
                    ? c.copyWith(peerReadId: lastId > c.peerReadId ? lastId : c.peerReadId)
                    : c)
                .toList();
            notifyListeners();
          }
        }
      case 'self.read':
        if (pkt.payload is Map) {
          final tt = pkt.payload['target_type']?.toString();
          final tid = (pkt.payload['target_id'] as num?)?.toInt() ?? 0;
          if (tt != null && tid > 0) {
            conversations = conversations
                .map((c) => (c.targetType == tt && c.targetId == tid) ? c.copyWith(unreadCount: 0) : c)
                .toList();
            notifyListeners();
          }
        }
      case 'msg.recalled':
        if (pkt.payload is Map) {
          final mid = (pkt.payload['message_id'] as num?)?.toInt() ?? 0;
          if (mid > 0) {
            unawaited(LocalMessageDB.markRecalled(localScope, mid));
            messages = messages.map((m) => m.id == mid ? m.copyWith(recalled: true, body: '', metaJson: '{}') : m).toList();
            conversations = conversations.map((c) {
              final lm = c.lastMessage;
              if (lm == null || lm.id != mid) return c;
              final isOpen = activeType == c.targetType && activeId == c.targetId;
              final fromOther = !(lm.senderKind == 'user' && lm.senderId == cur.id);
              return c.copyWith(
                lastMessage: lm.copyWith(recalled: true, body: '', metaJson: '{}'),
                unreadCount: (!isOpen && fromOther && c.unreadCount > 0) ? c.unreadCount - 1 : c.unreadCount,
              );
            }).toList();
            notifyListeners();
          }
        }
      case 'poll.updated':
      case 'raffle.updated':
      case 'checkin.updated':
        activitiesVersion++;
        if (pkt.payload is Map) {
          final mid = (pkt.payload['message_id'] as num?)?.toInt() ?? 0;
          Map<String, dynamic>? wrapped;
          if (pkt.type == 'poll.updated' && pkt.payload['poll'] is Map) {
            final rawPoll = Map<String, dynamic>.from(pkt.payload['poll'] as Map);
            final existing = mid > 0 ? messages.where((m) => m.id == mid).firstOrNull : null;
            final mergedPoll = mergeAnonymousPollVotes(existing?.metaJson, rawPoll, cur.id);
            wrapped = {'poll': mergedPoll};
          } else if (pkt.type == 'raffle.updated' && pkt.payload['raffle'] != null) {
            wrapped = {'raffle': pkt.payload['raffle']};
          } else if (pkt.type == 'checkin.updated' && pkt.payload['card'] != null) {
            wrapped = {'checkin': pkt.payload['card']};
          }
          if (mid > 0 && wrapped != null) {
            final metaStr = _encodeJson(wrapped);
            unawaited(LocalMessageDB.updateMeta(localScope, mid, metaStr));
            messages = messages.map((m) => m.id == mid ? m.copyWith(metaJson: metaStr) : m).toList();
          }
        }
        notifyListeners();
      case 'card.updated':
        if (pkt.payload is Map) {
          final mid = (pkt.payload['message_id'] as num?)?.toInt() ?? 0;
          final rawCard = pkt.payload['card'];
          if (mid > 0 && rawCard is Map) {
            final metaStr = _encodeJson({'card': rawCard});
            final nextTitle = (rawCard['title'] ?? '').toString();
            unawaited(LocalMessageDB.updateMeta(localScope, mid, metaStr, body: nextTitle.isNotEmpty ? nextTitle : null));
            messages = messages
                .map((m) => m.id == mid
                    ? m.copyWith(body: nextTitle.isNotEmpty ? nextTitle : m.body, metaJson: metaStr)
                    : m)
                .toList();
            conversations = conversations.map((c) {
              final lm = c.lastMessage;
              if (lm == null || lm.id != mid) return c;
              return c.copyWith(
                lastMessage: lm.copyWith(body: nextTitle.isNotEmpty ? nextTitle : lm.body, metaJson: metaStr),
              );
            }).toList();
            notifyListeners();
          }
        }
      case 'chat.typing':
        if (pkt.payload is Map) {
          final k = '${pkt.payload['target_type']}:${pkt.payload['target_id']}';
          final nick = (pkt.payload['nickname'] ?? '对方').toString();
          typingNotifier.value = {...typingNotifier.value, k: '$nick 正在输入…'};
          _typingTimers[k]?.cancel();
          _typingTimers[k] = Timer(const Duration(seconds: 3), () {
            final next = Map<String, String>.from(typingNotifier.value)..remove(k);
            typingNotifier.value = next;
          });
        }
      case 'presence.update':
        if (pkt.payload is Map) {
          final uid = (pkt.payload['user_id'] as num?)?.toInt() ?? 0;
          final online = pkt.payload['online'] == true;
          final st = (pkt.payload['status'] ?? 'offline').toString();
          friends = friends.map((f) => f.userId == uid ? f.copyWith(online: online, status: st) : f).toList();
          conversations = conversations
              .map((c) => (c.targetType == 'dm' && c.targetId == uid) ? c.copyWith(online: online, status: st) : c)
              .toList();
          notifyListeners();
        }
      case 'friend.request':
        showToast('收到新的好友申请');
        unawaited(refreshAll());
      case 'friend.updated':
        if (pkt.payload is Map) {
          final remId = (pkt.payload['removed_id'] as num?)?.toInt() ?? 0;
          if (remId > 0) {
            final a = cur.id < remId ? cur.id : remId;
            final b = cur.id > remId ? cur.id : remId;
            if (voice.roomId == 'dm:$a-$b') {
              unawaited(voice.leave());
            }
          }
        }
        unawaited(refreshAll());
      case 'group.event':
        if (pkt.payload is Map) {
          final gid = (pkt.payload['group_id'] as num?)?.toInt() ?? 0;
          final kind = (pkt.payload['kind'] ?? '').toString();
          bool metaPatched = false;
          if (kind == 'updated' && gid > 0 && pkt.payload['group'] is Map<String, dynamic>) {
            final ug = GroupInfo.fromJson(pkt.payload['group'] as Map<String, dynamic>);
            groups = groups.map((g) => g.id == gid ? g.mergeBroadcast(ug) : g).toList();
            conversations = conversations
                .map((c) => (c.targetType == 'group' && c.targetId == gid)
                    ? c.copyWith(
                        title: ug.name.isNotEmpty ? ug.name : c.title,
                        avatarUrl: ug.avatarUrl,
                        subtitle: ug.description,
                        memberCount: ug.memberCount > 0 ? ug.memberCount : c.memberCount,
                      )
                    : c)
                .toList();
            if (activeGroup != null && activeGroup!.id == gid) {
              activeGroup = activeGroup!.mergeBroadcast(ug);
            }
            groupMetaVersion++;
            metaPatched = true;
          }
          unawaited(refreshAll());
          bool membersChanged = false;
          if (kind == 'join_request' ||
              kind == 'join_requests_updated' ||
              kind == 'members_updated' ||
              kind == 'member_joined' ||
              kind == 'member_left') {
            membersVersion++;
            membersChanged = true;
          }
          if (kind == 'join_request') {
            final applicant = (pkt.payload['applicant_name'] ?? '有新用户').toString();
            final gname = (pkt.payload['group_name'] ?? '群聊').toString();
            final msg = '$applicant 申请加入群聊「$gname」';
            showToast(msg);
            unawaited(NativeBridge.showNotification('新的入群审批', msg));
          } else if (kind == 'join_request_handled') {
            final gname = (pkt.payload['group_name'] ?? '群聊').toString();
            final accepted = pkt.payload['accepted'] == true;
            showToast(accepted ? '你已通过审批加入群聊「$gname」' : '加入群聊「$gname」的申请未被通过');
          }
          if (gid > 0 && (kind == 'dissolved' || kind == 'kicked' || kind == 'left')) {
            if (voice.roomId == 'group:$gid') {
              unawaited(voice.leave());
            }
          }
          if (gid > 0 && (kind == 'dissolved' || kind == 'kicked' || kind == 'left' || kind == 'messages_cleared')) {
            unawaited(LocalMessageDB.clearConversation(localScope, 'group:$gid'));
          }
          if (kind == 'modules_updated' || kind == 'bots_updated') {
            groupMetaVersion++;
            metaPatched = true;
          }
          if (kind == 'points_updated') {
            activitiesVersion++;
            metaPatched = true;
          }
          if (activeType == 'group' && activeId == gid) {
            if (kind == 'dissolved' || kind == 'kicked' || kind == 'left') {
              closeConversation();
              showToast(kind == 'dissolved'
                  ? '该群已被解散'
                  : kind == 'kicked'
                      ? '你已被移出群聊'
                      : '已退出该群聊');
            } else if (kind == 'files_updated') {
              filesVersion++;
              notifyListeners();
            } else if (kind == 'announcements_updated') {
              announcementsVersion++;
              unawaited(loadGroupDetail(gid));
              notifyListeners();
            } else if (kind == 'messages_cleared') {
              messages = [];
              showToast('群主已清空本群聊天记录');
              notifyListeners();
            } else if (kind == 'modules_updated' || kind == 'bots_updated' || kind == 'points_updated') {
              notifyListeners();
            } else {
              unawaited(loadGroupDetail(gid));
              if (membersChanged || metaPatched) notifyListeners();
            }
          } else if (kind == 'announcements_updated') {
            announcementsVersion++;
            notifyListeners();
          } else if (membersChanged || metaPatched) {
            notifyListeners();
          }
        }
      case 'rtc.room_state':
        if (pkt.payload is Map) {
          final rid = (pkt.payload['room_id'] ?? '').toString();
          if (rid.isNotEmpty) {
            final peers = ((pkt.payload['peers'] as List?) ?? const [])
                .whereType<Map<String, dynamic>>()
                .map(VoicePeer.fromJson)
                .toList();
            final next = Map<String, List<VoicePeer>>.from(voiceRooms);
            if (peers.isEmpty) {
              next.remove(rid);
              if (incomingVoiceInvite?.roomId == rid) {
                _stopIncomingRingAlert();
                incomingVoiceInvite = null;
              }
            } else {
              next[rid] = peers;
            }
            voiceRooms = next;
            notifyListeners();
          }
        }
      case 'rtc.invite':
        if (pkt.payload is Map<String, dynamic>) {
          final inv = IncomingVoiceInvite.fromJson(pkt.payload as Map<String, dynamic>);
          if (inv.roomId.isNotEmpty && voice.roomId != inv.roomId) {
            incomingVoiceInvite = inv;
            _startIncomingRingAlert();
            unawaited(
              NativeBridge.showNotification(
                '语音通话来电',
                '${inv.fromNickname} 邀请你进行私聊语音通话',
              ),
            );
            notifyListeners();
          }
        }
      case 'rtc.invite_dismiss':
        if (pkt.payload is Map) {
          final rid = (pkt.payload['room_id'] ?? '').toString();
          if (rid.isNotEmpty && incomingVoiceInvite?.roomId == rid) {
            _stopIncomingRingAlert();
            incomingVoiceInvite = null;
            notifyListeners();
          }
        }
      case 'rtc.reject':
        if (pkt.payload is Map) {
          final rid = (pkt.payload['room_id'] ?? '').toString();
          final fromName = (pkt.payload['from_name'] ?? '对方').toString();
          if (rid.isNotEmpty && voice.roomId == rid) {
            unawaited(voice.leave());
            showToast('$fromName 拒绝了语音通话');
          }
        }
      case 'sys.kick':
        if (!_loggingOut) {
          final msg = (pkt.payload is Map && pkt.payload['message'] != null)
              ? pkt.payload['message'].toString()
              : '账号已在其他手机设备登录，当前会话已下线';
          _handleKickMessage(msg);
        }
      case 'app.update':
        if (pkt.payload is Map && pkt.payload['release'] is Map<String, dynamic>) {
          final rel = AppRelease.fromJson(pkt.payload['release'] as Map<String, dynamic>);
          if (rel.platform == AppConstants.releasePlatform &&
              compareSemver(rel.version, AppConstants.appVersion) > 0) {
            availableUpdate = rel;
            shouldPresentUpdateDialog = true;
            showToast('发现新版本 V${rel.version}：${rel.title}');
            notifyListeners();
          }
        }
      case 'sys.error':
        final errText = (pkt.payload is Map && pkt.payload['message'] != null)
            ? pkt.payload['message'].toString()
            : '发送失败';
        if (pkt.id != null && pkt.id!.isNotEmpty) {
          _sendTimers.remove(pkt.id)?.cancel();
          messages = messages
              .map((m) => (m.clientMsgId == pkt.id && m.id < 0)
                  ? m.copyWith(sendFailed: true, sendError: errText)
                  : m)
              .toList();
        }
        showToast(errText);
        notifyListeners();
    }
  }

  Future<void> _handleKickMessage(String msg) async {
    _loggingOut = true;
    final curTok = api.token;
    final curAcc = user?.account ?? '';
    if (curAcc.isNotEmpty) {
      savedAccounts = await AccountVault.clearToken(curAcc, serverInstanceId);
    }
    await voice.leave();
    _stopRealtimeSession();
    api.clearToken(curTok);
    final prefs = await SharedPreferences.getInstance();
    await prefs.remove(_kToken);
    _resetSessionData();
    user = null;
    authNotice = msg;
    _loggingOut = false;
    notifyListeners();
  }

  String _encodeJson(Map<String, dynamic> map) {
    return jsonEncodeSafe(map);
  }

  @override
  void dispose() {
    _isDisposed = true;
    _stopIncomingRingAlert();
    _offlineBannerTimer?.cancel();
    for (final t in _sendTimers.values) {
      t.cancel();
    }
    _sendTimers.clear();
    for (final t in _typingTimers.values) {
      t.cancel();
    }
    _typingTimers.clear();
    _stopRealtimeSession();
    typingNotifier.dispose();
    voice.removeListener(notifyListeners);
    voice.dispose();
    ws.dispose();
    api.dispose();
    super.dispose();
  }
}

String jsonEncodeSafe(Object? v) {
  return const JsonEncoder().convert(v);
}

class AppStateScope extends InheritedNotifier<AppState> {
  const AppStateScope({
    super.key,
    required AppState notifier,
    required super.child,
  }) : super(notifier: notifier);

  static AppState of(BuildContext context) {
    final scope = context.dependOnInheritedWidgetOfExactType<AppStateScope>();
    assert(scope != null, 'AppStateScope not found in widget tree');
    return scope!.notifier!;
  }
}
