import 'dart:io';
import '../models/models.dart';
import '../services/api_client.dart';

class AuthRepository {
  final ApiClient _api;
  AuthRepository(this._api);

  String get deviceName => _api.deviceName;

  Future<Map<String, dynamic>> login({
    required String account,
    required String password,
  }) =>
      _api.post('/api/auth/login', {
        'account': account,
        'password': password,
        'client_type': 'mobile',
        'device_name': _api.deviceName,
      });

  Future<Map<String, dynamic>> register({
    required String account,
    required String password,
    required String nickname,
    String inviteCode = '',
    String recoveryKey = '',
  }) =>
      _api.post('/api/auth/register', {
        'account': account,
        'password': password,
        'nickname': nickname,
        if (inviteCode.isNotEmpty) 'invite_code': inviteCode,
        if (recoveryKey.isNotEmpty) 'recovery_key': recoveryKey,
        'client_type': 'mobile',
        'device_name': _api.deviceName,
      });

  Future<Map<String, dynamic>> resetPassword({
    required String account,
    required String recoveryKey,
    required String newPassword,
  }) =>
      _api.post('/api/auth/reset-password', {
        'account': account,
        'recovery_key': recoveryKey,
        'new_password': newPassword,
      });

  Future<void> updateProfile({
    required String nickname,
    required String signature,
    required String statusPref,
  }) async {
    await _api.patch('/api/users/me', {
      'nickname': nickname,
      'signature': signature,
      'status_pref': statusPref,
    });
  }

  Future<FileRecord> uploadAvatar({required File file, required String filename}) =>
      _api.uploadFile(file: file, filename: filename, scope: 'avatar');

  Future<void> changePassword({
    required String oldPassword,
    required String newPassword,
  }) async {
    await _api.post('/api/auth/change-password', {
      'old_password': oldPassword,
      'new_password': newPassword,
    });
  }

  Future<String> resetRecoveryKey(String password) async {
    final res = await _api.post('/api/auth/recovery-key/reset', {'password': password});
    return (res['recovery_key'] ?? '').toString();
  }

  Future<List<DeviceSession>> listSessions() async {
    final res = await _api.get('/api/auth/sessions');
    return ((res['sessions'] as List?) ?? const [])
        .whereType<Map<String, dynamic>>()
        .map(DeviceSession.fromJson)
        .toList();
  }

  Future<void> revokeSession(String sessionId) async {
    await _api.delete('/api/auth/sessions/$sessionId');
  }

  Future<void> revokeOtherSessions() async {
    await _api.post('/api/auth/sessions/revoke-others');
  }

  Future<List<PublicUser>> searchUsers(String query) async {
    final res = await _api.get('/api/users/search?q=${Uri.encodeQueryComponent(query.trim())}');
    return ((res['users'] as List?) ?? const [])
        .whereType<Map<String, dynamic>>()
        .map(PublicUser.fromJson)
        .toList();
  }

  Future<UserProfileDetail> getUserProfile(int userId) async {
    final res = await _api.get('/api/users/$userId');
    return UserProfileDetail.fromJson(res);
  }
}
