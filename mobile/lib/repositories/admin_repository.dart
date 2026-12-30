import '../services/api_client.dart';

class AdminDashboardData {
  final Map<String, dynamic> status;
  final Map<String, dynamic>? settings;
  final List<Map<String, dynamic>> invites;
  final List<Map<String, dynamic>> users;

  const AdminDashboardData({
    required this.status,
    required this.settings,
    required this.invites,
    required this.users,
  });
}

class AdminRepository {
  final ApiClient _api;
  AdminRepository(this._api);

  Future<AdminDashboardData> loadDashboard() async {
    final res = await Future.wait([
      _api.get('/api/system/status'),
      _api.get('/api/admin/settings'),
      _api.get('/api/admin/invites'),
      _api.get('/api/admin/users'),
    ]);
    return AdminDashboardData(
      status: res[0],
      settings: res[1]['settings'] as Map<String, dynamic>?,
      invites: ((res[2]['invites'] as List?) ?? const []).whereType<Map<String, dynamic>>().toList(),
      users: ((res[3]['users'] as List?) ?? const []).whereType<Map<String, dynamic>>().toList(),
    );
  }

  Future<void> patchSettings(Map<String, dynamic> patch) async {
    await _api.patch('/api/admin/settings', patch);
  }

  Future<Map<String, dynamic>> createInvite({
    required int maxUses,
    int expiresHours = 168,
    String note = '',
  }) =>
      _api.post('/api/admin/invites', {
        'max_uses': maxUses,
        'expires_hours': expiresHours,
        'note': note,
      });

  Future<void> deleteInvite(String code) async {
    await _api.delete('/api/admin/invites/$code');
  }

  Future<Map<String, dynamic>> runCleanup() => _api.post('/api/admin/cleanup');

  Future<void> setUserBanned(int userId, bool banned) async {
    await _api.patch('/api/admin/users/$userId', {'is_banned': banned});
  }

  Future<void> kickUser(int userId) async {
    await _api.post('/api/admin/users/$userId/kick');
  }

  Future<Map<String, dynamic>> resetUserPassword(int userId) =>
      _api.post('/api/admin/users/$userId/reset-password', {});
}
