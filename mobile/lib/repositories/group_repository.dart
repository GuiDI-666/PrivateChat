import 'dart:io';
import '../models/models.dart';
import '../services/api_client.dart';

class GroupDetailBundle {
  final GroupInfo group;
  final List<GroupMemberInfo> members;
  final List<FileRecord> files;
  final int fileUsage;
  final int fileQuota;
  final List<GroupJoinReqItem> joinRequests;
  final List<GroupAnnouncement> announcements;
  final Map<String, dynamic> checkinData;
  final Map<String, dynamic> pointsData;
  final List<Map<String, dynamic>> polls;
  final List<Map<String, dynamic>> raffles;
  final List<Map<String, dynamic>> modules;
  final List<Map<String, dynamic>> llmBots;

  const GroupDetailBundle({
    required this.group,
    required this.members,
    required this.files,
    required this.fileUsage,
    required this.fileQuota,
    required this.joinRequests,
    required this.announcements,
    required this.checkinData,
    required this.pointsData,
    required this.polls,
    required this.raffles,
    required this.modules,
    required this.llmBots,
  });
}

class GroupRepository {
  final ApiClient _api;
  GroupRepository(this._api);

  Future<GroupInfo> createGroup({required String name, String description = ''}) async {
    final res = await _api.post('/api/groups', {
      'name': name,
      'description': description,
    });
    return GroupInfo.fromJson(res['group'] as Map<String, dynamic>);
  }

  Future<Map<String, dynamic>> joinGroup(Map<String, dynamic> payload) =>
      _api.post('/api/groups/join', payload);

  Future<GroupDetailBundle> loadGroupDetailBundle(int groupId) async {
    final res = await Future.wait([
      _api.get('/api/groups/$groupId'),
      _api.get('/api/groups/$groupId/members'),
      _api.get('/api/groups/$groupId/files'),
      _api.get('/api/groups/$groupId/checkin'),
      _api.get('/api/groups/$groupId/polls'),
      _api.get('/api/groups/$groupId/raffles'),
    ]);
    final g = GroupInfo.fromJson(res[0]['group'] as Map<String, dynamic>);
    final mems = ((res[1]['members'] as List?) ?? const [])
        .whereType<Map<String, dynamic>>()
        .map(GroupMemberInfo.fromJson)
        .toList();
    final files = ((res[2]['files'] as List?) ?? const [])
        .whereType<Map<String, dynamic>>()
        .map(FileRecord.fromJson)
        .toList();
    final usage = (res[2]['usage_bytes'] as num?)?.toInt() ?? 0;
    final quota = (res[2]['quota_bytes'] as num?)?.toInt() ?? g.fileQuotaBytes;

    List<GroupJoinReqItem> reqs = [];
    if (g.isAdmin) {
      try {
        final jr = await _api.get('/api/groups/$groupId/requests');
        reqs = ((jr['requests'] as List?) ?? const [])
            .whereType<Map<String, dynamic>>()
            .map(GroupJoinReqItem.fromJson)
            .toList();
      } catch (_) {}
    }

    List<Map<String, dynamic>> modules = [];
    try {
      final modRes = await _api.get('/api/groups/$groupId/modules');
      modules = ((modRes['modules'] as List?) ?? const [])
          .whereType<Map<String, dynamic>>()
          .toList();
    } catch (_) {}

    List<Map<String, dynamic>> llmBots = [];
    try {
      llmBots = await listLLMBots(groupId);
    } catch (_) {}

    List<GroupAnnouncement> announcements = [];
    try {
      announcements = await listAnnouncements(groupId);
    } catch (_) {}

    Map<String, dynamic> pointsData = {};
    try {
      pointsData = await getGroupPoints(groupId);
    } catch (_) {}

    return GroupDetailBundle(
      group: g,
      members: mems,
      files: files,
      fileUsage: usage,
      fileQuota: quota,
      joinRequests: reqs,
      announcements: announcements,
      checkinData: res[3],
      pointsData: pointsData,
      polls: ((res[4]['polls'] as List?) ?? const []).whereType<Map<String, dynamic>>().toList(),
      raffles: ((res[5]['raffles'] as List?) ?? const []).whereType<Map<String, dynamic>>().toList(),
      modules: modules,
      llmBots: llmBots,
    );
  }

  Future<void> updateGroup(int groupId, Map<String, dynamic> patch) async {
    await _api.patch('/api/groups/$groupId', patch);
  }

  // Group multi-announcements
  Future<List<GroupAnnouncement>> listAnnouncements(int groupId) async {
    final res = await _api.get('/api/groups/$groupId/announcements');
    return ((res['announcements'] as List?) ?? const [])
        .whereType<Map<String, dynamic>>()
        .map(GroupAnnouncement.fromJson)
        .toList();
  }

  Future<GroupAnnouncement> createAnnouncement(
    int groupId, {
    String title = '',
    required String content,
    bool pinned = false,
  }) async {
    final res = await _api.post('/api/groups/$groupId/announcements', {
      'title': title,
      'content': content,
      'pinned': pinned,
    });
    return GroupAnnouncement.fromJson(res['announcement'] as Map<String, dynamic>);
  }

  Future<GroupAnnouncement> updateAnnouncement(
    int groupId,
    int annId,
    Map<String, dynamic> patch,
  ) async {
    final res = await _api.patch('/api/groups/$groupId/announcements/$annId', patch);
    return GroupAnnouncement.fromJson(res['announcement'] as Map<String, dynamic>);
  }

  Future<void> deleteAnnouncement(int groupId, int annId) async {
    await _api.delete('/api/groups/$groupId/announcements/$annId');
  }

  Future<FileRecord> uploadGroupAvatar({
    required int groupId,
    required File file,
    required String filename,
  }) =>
      _api.uploadFile(
        file: file,
        filename: filename,
        scope: 'group_avatar',
        targetType: 'group',
        targetId: groupId,
      );

  Future<FileRecord> uploadGroupFile({
    required int groupId,
    required File file,
    required String filename,
    String folder = '/',
    void Function(int pct)? onProgress,
  }) =>
      _api.uploadFile(
        file: file,
        filename: filename,
        scope: 'group_file',
        targetType: 'group',
        targetId: groupId,
        folder: folder,
        onProgress: onProgress,
      );

  Future<void> leaveGroup(int groupId) async {
    await _api.post('/api/groups/$groupId/leave');
  }

  Future<void> dissolveGroup(int groupId) async {
    await _api.delete('/api/groups/$groupId');
  }

  // Members & Join Requests
  Future<void> addMember(int groupId, int userId) async {
    await _api.post('/api/groups/$groupId/members', {'user_id': userId});
  }

  Future<void> updateMember(int groupId, int userId, Map<String, dynamic> patch) async {
    await _api.patch('/api/groups/$groupId/members/$userId', patch);
  }

  Future<void> kickMember(int groupId, int userId) async {
    await _api.delete('/api/groups/$groupId/members/$userId');
  }

  Future<void> handleJoinRequest(int groupId, int reqId, {required bool accept}) async {
    await _api.post('/api/groups/$groupId/requests/$reqId/handle', {'accept': accept});
  }

  Future<List<GroupJoinReqItem>> listMyPendingJoinRequests() async {
    final res = await _api.get('/api/groups/requests/pending');
    return ((res['requests'] as List?) ?? const [])
        .whereType<Map<String, dynamic>>()
        .map(GroupJoinReqItem.fromJson)
        .toList();
  }

  Future<List<Map<String, dynamic>>> listBots(int groupId) async {
    final res = await _api.get('/api/groups/$groupId/bots');
    return ((res['bots'] as List?) ?? const []).whereType<Map<String, dynamic>>().toList();
  }

  Future<Map<String, dynamic>> createBot(int groupId, Map<String, dynamic> payload) =>
      _api.post('/api/groups/$groupId/bots', payload);

  Future<Map<String, dynamic>> updateBot(int groupId, int botId, Map<String, dynamic> patch) =>
      _api.patch('/api/groups/$groupId/bots/$botId', patch);

  Future<void> deleteBot(int groupId, int botId) async {
    await _api.delete('/api/groups/$groupId/bots/$botId');
  }

  // Group Owner LLM Chat Bots
  Future<List<Map<String, dynamic>>> listLLMBots(int groupId) async {
    final res = await _api.get('/api/groups/$groupId/llm-bots');
    return ((res['llm_bots'] as List?) ?? const [])
        .whereType<Map<String, dynamic>>()
        .toList();
  }

  Future<Map<String, dynamic>> createLLMBot(int groupId, Map<String, dynamic> payload) =>
      _api.post('/api/groups/$groupId/llm-bots', payload);

  Future<Map<String, dynamic>> updateLLMBot(
    int groupId,
    int botId,
    Map<String, dynamic> patch,
  ) =>
      _api.patch('/api/groups/$groupId/llm-bots/$botId', patch);

  Future<void> deleteLLMBot(int groupId, int botId, {bool unbindOnly = false}) async {
    final q = unbindOnly ? '?unbind_only=1' : '';
    await _api.delete('/api/groups/$groupId/llm-bots/$botId$q');
  }

  Future<Map<String, dynamic>> testLLMBot(int groupId, Map<String, dynamic> payload) =>
      _api.post('/api/groups/$groupId/llm-bots/test', payload);

  Future<String> rotateBotToken(int groupId, int botId) async {
    final res = await _api.post('/api/groups/$groupId/bots/$botId/rotate');
    return (res['token'] ?? '').toString();
  }

  Future<String> rotateBotSecret(int groupId, int botId) async {
    final res = await _api.post('/api/groups/$groupId/bots/$botId/rotate-secret');
    return (res['secret'] ?? '').toString();
  }

  Future<Map<String, dynamic>> testBotWebhook(int groupId, int botId) =>
      _api.post('/api/groups/$groupId/bots/$botId/test-webhook');

  Future<List<Map<String, dynamic>>> listBotDeliveries(int groupId, int botId) async {
    final res = await _api.get('/api/groups/$groupId/bots/$botId/deliveries');
    return ((res['deliveries'] as List?) ?? const []).whereType<Map<String, dynamic>>().toList();
  }

  Future<Map<String, dynamic>> sendBotTestCard(int groupId, int botId) =>
      _api.post('/api/groups/$groupId/bots/$botId/send-test-card');

  Future<Map<String, dynamic>> triggerCardAction(
    int groupId,
    int messageId,
    String actionId,
    Map<String, String> inputs,
  ) =>
      _api.post('/api/groups/$groupId/messages/$messageId/card-action', {
        'action_id': actionId,
        'inputs': inputs,
      });

  // Files
  Future<void> pinFile(String fileId, {required bool pinned}) async {
    await _api.patch('/api/files/$fileId/pin', {'pinned': pinned});
  }

  Future<void> deleteFile(String fileId) async {
    await _api.delete('/api/files/$fileId');
  }

  // Activities: Checkin / Polls / Raffles
  Future<void> doCheckin(int groupId, {String note = ''}) async {
    await _api.post('/api/groups/$groupId/checkin', {'note': note});
  }

  Future<void> createPoll(int groupId, Map<String, dynamic> payload) async {
    await _api.post('/api/groups/$groupId/polls', payload);
  }

  Future<void> votePoll(int groupId, String pollId, List<int> optionIndices) async {
    await _api.post('/api/groups/$groupId/polls/$pollId/vote', {
      'option_indices': optionIndices,
    });
  }

  Future<void> createRaffle(int groupId, Map<String, dynamic> payload) async {
    await _api.post('/api/groups/$groupId/raffles', payload);
  }

  Future<void> joinRaffle(int groupId, String raffleId) async {
    await _api.post('/api/groups/$groupId/raffles/$raffleId/join');
  }

  Future<void> drawRaffle(int groupId, String raffleId) async {
    await _api.post('/api/groups/$groupId/raffles/$raffleId/draw');
  }

  // Group extensible modules
  Future<void> addModule(int groupId, String moduleKey, Map<String, dynamic> config) async {
    await _api.post('/api/groups/$groupId/modules', {
      'module_key': moduleKey,
      'config': config,
    });
  }

  Future<void> updateModule(int groupId, String moduleKey, Map<String, dynamic> patch) async {
    await _api.patch('/api/groups/$groupId/modules/$moduleKey', patch);
  }

  Future<void> deleteModule(int groupId, String moduleKey) async {
    await _api.delete('/api/groups/$groupId/modules/$moduleKey');
  }

  Future<void> pushLatestModule(int groupId, String moduleKey) async {
    await _api.post('/api/groups/$groupId/modules/$moduleKey/push-latest', {});
  }

  String get botConsoleUrl => '${_api.baseUrl.replaceAll(RegExp(r'/+$'), '')}/bot-console';

  Future<Map<String, dynamic>> getGroupPoints(int groupId, {int limit = 50}) =>
      _api.get('/api/groups/$groupId/points?limit=$limit');

  Future<String> rotateMyBotConsoleKey() async {
    final res = await _api.post('/api/bot-console/key/rotate', {});
    return (res['key'] ?? '').toString();
  }
}
