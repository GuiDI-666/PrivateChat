import 'dart:io';
import '../models/models.dart';
import '../services/api_client.dart';
import '../services/local_db.dart';

class ChatRepository {
  final ApiClient _api;
  ChatRepository(this._api);

  String authFileUrl(String url, {bool download = false}) =>
      _api.authFileUrl(url, download: download);

  Future<FileRecord> uploadChatMedia({
    required File file,
    required String filename,
    required String targetType,
    required int targetId,
    void Function(int pct)? onProgress,
  }) =>
      _api.uploadFile(
        file: file,
        filename: filename,
        scope: 'chat_media',
        targetType: targetType,
        targetId: targetId,
        onProgress: onProgress,
      );

  Future<void> downloadToFile(
    String pathOrUrl,
    File dest, {
    void Function(int downloaded, int total)? onProgress,
  }) =>
      _api.downloadToFile(pathOrUrl, dest, onProgress: onProgress);

  Future<void> markRead({
    required String targetType,
    required int targetId,
    required int lastReadMsgId,
  }) async {
    await _api.post('/api/messages/read', {
      'target_type': targetType,
      'target_id': targetId,
      'last_read_msg_id': lastReadMsgId,
    });
  }

  Future<List<ChatMessage>> searchRemoteMessages({
    required String targetType,
    required int targetId,
    required String query,
  }) async {
    final res = await _api.get(
      '/api/messages/search?target_type=$targetType&target_id=$targetId&q=${Uri.encodeQueryComponent(query)}',
    );
    return ((res['messages'] as List?) ?? const [])
        .whereType<Map<String, dynamic>>()
        .map(ChatMessage.fromJson)
        .toList();
  }

  // Local SQLite history access (keeps LocalMessageDB strictly below ui/)
  Future<List<ChatMessage>> getLocalConversationMessages(
    String scopeKey,
    String convKey, {
    int minCreatedAt = 0,
  }) =>
      LocalMessageDB.getConversationMessages(scopeKey, convKey, minCreatedAt: minCreatedAt);

  Future<List<ChatMessage>> searchLocalConversationMessages(
    String scopeKey,
    String convKey,
    String query,
  ) =>
      LocalMessageDB.searchConversationMessages(scopeKey, convKey, query);

  Future<List<GlobalLocalSearchHit>> searchAllLocalMessages(
    String scopeKey,
    String query, {
    int limit = 15,
  }) =>
      LocalMessageDB.searchAllMessages(scopeKey, query, limit: limit);

  Future<int> countLocalScope(String scopeKey) => LocalMessageDB.countScope(scopeKey);

  Future<void> clearLocalScope(String scopeKey) => LocalMessageDB.clearScope(scopeKey);

  // Friends
  Future<void> sendFriendRequest(int toUserId, {String greeting = '你好，请求添加你为好友'}) async {
    await _api.post('/api/friends/requests', {
      'to_user_id': toUserId,
      'greeting': greeting,
    });
  }

  Future<void> respondFriendRequest(int requestId, {required bool accept}) async {
    await _api.post('/api/friends/requests/$requestId/handle', {'accept': accept});
  }

  Future<void> updateFriend(int friendUserId, Map<String, dynamic> patch) async {
    await _api.patch('/api/friends/$friendUserId', patch);
  }

  Future<void> deleteFriend(int friendUserId) async {
    await _api.delete('/api/friends/$friendUserId');
  }
}
