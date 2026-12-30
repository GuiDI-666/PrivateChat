import 'package:material_ui/material_ui.dart';
import 'package:flutter/services.dart';
import '../../core/theme.dart';
import '../../core/utils.dart';
import '../../state/app_state.dart';
import '../widgets/common_widgets.dart';

class AdminCenterScreen extends StatefulWidget {
  const AdminCenterScreen({super.key});

  @override
  State<AdminCenterScreen> createState() => _AdminCenterScreenState();
}

class _AdminCenterScreenState extends State<AdminCenterScreen> with SingleTickerProviderStateMixin {
  late final TabController _tabCtrl;
  Map<String, dynamic>? _status;
  Map<String, dynamic>? _settings;
  List<Map<String, dynamic>> _invites = [];
  List<Map<String, dynamic>> _users = [];
  bool _loading = true;
  int _loadSeq = 0;

  @override
  void initState() {
    super.initState();
    _tabCtrl = TabController(length: 3, vsync: this);
    WidgetsBinding.instance.addPostFrameCallback((_) => _loadAll());
  }

  @override
  void dispose() {
    _tabCtrl.dispose();
    super.dispose();
  }

  Future<void> _loadAll() async {
    final app = AppStateScope.of(context);
    final seq = ++_loadSeq;
    if (_status == null && mounted) {
      setState(() => _loading = true);
    }
    try {
      final data = await app.adminRepo.loadDashboard();
      if (!mounted || seq != _loadSeq) return;
      setState(() {
        _status = data.status;
        _settings = data.settings;
        _invites = data.invites;
        _users = data.users;
        _loading = false;
      });
    } catch (e) {
      if (mounted && seq == _loadSeq) {
        setState(() => _loading = false);
        app.showToast(e.toString());
      }
    }
  }

  Future<void> _patchSettings(Map<String, dynamic> patch) async {
    final app = AppStateScope.of(context);
    try {
      await app.adminRepo.patchSettings(patch);
      app.showToast('服务器配置已生效');
      await _loadAll();
    } catch (e) {
      app.showToast(e.toString());
    }
  }

  Future<void> _createInvite() async {
    final app = AppStateScope.of(context);
    final noteCtrl = TextEditingController();
    final usesCtrl = TextEditingController(text: '1');
    final ok = await showDialog<bool>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: const Text('生成注册邀请码'),
        content: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            TextField(controller: usesCtrl, keyboardType: TextInputType.number, decoration: const InputDecoration(labelText: '可用次数')),
            const SizedBox(height: 10),
            TextField(controller: noteCtrl, decoration: const InputDecoration(labelText: '备注（选填）')),
          ],
        ),
        actions: [
          TextButton(onPressed: () => Navigator.pop(ctx, false), child: const Text('取消')),
          FilledButton(onPressed: () => Navigator.pop(ctx, true), child: const Text('生成')),
        ],
      ),
    );
    if (ok == true) {
      try {
        final res = await app.adminRepo.createInvite(
          maxUses: (int.tryParse(usesCtrl.text.trim()) ?? 1).clamp(1, 100),
          expiresHours: 168,
          note: noteCtrl.text.trim(),
        );
        final code = (res['invite']?['code'] ?? '').toString();
        if (code.isNotEmpty) {
          await Clipboard.setData(ClipboardData(text: code));
          app.showToast('已生成并复制邀请码：$code');
        }
        await _loadAll();
      } catch (e) {
        app.showToast(e.toString());
      }
    }
    noteCtrl.dispose();
    usesCtrl.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final app = AppStateScope.of(context);
    return Scaffold(
      appBar: AppBar(
        title: const Text('服主管理中心'),
        bottom: TabBar(
          controller: _tabCtrl,
          tabs: const [
            Tab(text: '总览设置'),
            Tab(text: '邀请码'),
            Tab(text: '账号管理'),
          ],
        ),
      ),
      body: _loading
          ? const Center(child: CircularProgressIndicator())
          : TabBarView(
              controller: _tabCtrl,
              children: [
                _buildOverview(app),
                _buildInvites(app),
                _buildUsers(app),
              ],
            ),
    );
  }

  Widget _buildOverview(AppState app) {
    final stats = (_status?['stats'] as Map<String, dynamic>?) ?? const {};
    final regMode = (_settings?['registration_mode'] ?? 'invite').toString();
    final singleSess = _settings?['single_session'] == true;
    final webEnabled = _settings?['enable_web_client'] == true;

    return RefreshIndicator(
      onRefresh: _loadAll,
      child: ListView(
        padding: const EdgeInsets.all(14),
        children: [
          Card(
            child: Padding(
              padding: const EdgeInsets.all(14),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text('服务端版本 V${_status?['version'] ?? '-'} · 在线 ${_status?['online_users'] ?? 0} 人',
                      style: const TextStyle(fontSize: 15, fontWeight: FontWeight.w700)),
                  const SizedBox(height: 8),
                  Text(
                    '注册用户 ${stats['user_count'] ?? 0} · 群聊 ${stats['group_count'] ?? 0} · 现存24h消息 ${stats['message_count'] ?? 0} 条\n数据库占用 ${formatBytes((_status?['db_size_bytes'] as num?)?.toInt() ?? 0)}',
                    style: const TextStyle(fontSize: 12.5, height: 1.6, color: Colors.grey),
                  ),
                ],
              ),
            ),
          ),
          const SizedBox(height: 10),
          Card(
            child: Padding(
              padding: const EdgeInsets.all(14),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  const Text('新用户注册模式', style: TextStyle(fontWeight: FontWeight.w600)),
                  const SizedBox(height: 10),
                  SegmentedButton<String>(
                    segments: const [
                      ButtonSegment(value: 'invite', label: Text('邀请码')),
                      ButtonSegment(value: 'open', label: Text('开放')),
                      ButtonSegment(value: 'closed', label: Text('关闭')),
                    ],
                    selected: {regMode},
                    onSelectionChanged: (s) => _patchSettings({'registration_mode': s.first}),
                  ),
                ],
              ),
            ),
          ),
          const SizedBox(height: 10),
          Card(
            child: Column(
              children: [
                SwitchListTile(
                  title: const Text('同端单设备登录互斥'),
                  subtitle: const Text('开启后 PC 与手机可同时在线，同端重登自动踢下旧设备'),
                  value: singleSess,
                  onChanged: (v) => _patchSettings({'single_session': v}),
                ),
                const Divider(height: 1),
                SwitchListTile(
                  title: const Text('允许网页端访问'),
                  subtitle: const Text('建议关闭，仅允许桌面客户端与手机 App 接入'),
                  value: webEnabled,
                  onChanged: (v) => _patchSettings({'enable_web_client': v}),
                ),
              ],
            ),
          ),
          const SizedBox(height: 14),
          FilledButton.tonalIcon(
            onPressed: () async {
              try {
                final res = await app.adminRepo.runCleanup();
                final r = (res['result'] as Map<String, dynamic>?) ?? const {};
                app.showToast('清理完成：删除 ${r['deleted_messages'] ?? 0} 条消息，释放 ${formatBytes((r['freed_bytes'] as num?)?.toInt() ?? 0)}');
                await _loadAll();
              } catch (e) {
                app.showToast(e.toString());
              }
            },
            icon: const Icon(Icons.cleaning_services_rounded),
            label: const Text('立即执行过期消息与残留清理'),
          ),
        ],
      ),
    );
  }

  Widget _buildInvites(AppState app) {
    return Column(
      children: [
        Padding(
          padding: const EdgeInsets.fromLTRB(14, 12, 14, 6),
          child: SizedBox(
            width: double.infinity,
            child: FilledButton.icon(
              onPressed: _createInvite,
              icon: const Icon(Icons.add_rounded),
              label: const Text('生成新邀请码'),
            ),
          ),
        ),
        Expanded(
          child: RefreshIndicator(
            onRefresh: _loadAll,
            child: _invites.isEmpty
                ? ListView(children: const [SizedBox(height: 240, child: Center(child: Text('暂无邀请码')))])
                : ListView.builder(
                    padding: const EdgeInsets.all(14),
                    itemCount: _invites.length,
                    itemBuilder: (_, i) {
                      final inv = _invites[i];
                      final code = (inv['code'] ?? '').toString();
                      return Card(
                        margin: const EdgeInsets.only(bottom: 8),
                        child: ListTile(
                          title: Text(code, style: const TextStyle(fontFamily: 'monospace', fontWeight: FontWeight.w700)),
                          subtitle: Text('已用 ${inv['used_count']}/${inv['max_uses']}${(inv['note'] ?? '').toString().isNotEmpty ? ' · ${inv['note']}' : ''}'),
                          trailing: Row(
                            mainAxisSize: MainAxisSize.min,
                            children: [
                              IconButton(
                                onPressed: () {
                                  Clipboard.setData(ClipboardData(text: code));
                                  app.showToast('已复制邀请码');
                                },
                                icon: const Icon(Icons.copy_rounded, size: 19),
                              ),
                              IconButton(
                                onPressed: () async {
                                  final ok = await showConfirmDialog(
                                    context,
                                    title: '作废邀请码',
                                    message: '确定删除邀请码「$code」？删除后无法再用于注册。',
                                    confirmText: '确认删除',
                                    danger: true,
                                  );
                                  if (!ok) return;
                                  try {
                                    await app.adminRepo.deleteInvite(code);
                                    app.showToast('已删除邀请码');
                                    await _loadAll();
                                  } catch (e) {
                                    app.showToast(e.toString());
                                  }
                                },
                                icon: const Icon(Icons.delete_outline_rounded, color: AppTheme.danger, size: 19),
                              ),
                            ],
                          ),
                        ),
                      );
                    },
                  ),
          ),
        ),
      ],
    );
  }

  Widget _buildUsers(AppState app) {
    return RefreshIndicator(
      onRefresh: _loadAll,
      child: ListView.builder(
        padding: const EdgeInsets.all(14),
        itemCount: _users.length,
        itemBuilder: (_, i) {
          final u = _users[i];
          final uid = (u['id'] as num).toInt();
          final banned = u['is_banned'] == true;
          final isOwner = u['is_server_owner'] == true;
          final isSelf = uid == app.user?.id;
          final online = u['online'] == true;
          return Card(
            margin: const EdgeInsets.only(bottom: 8),
            child: ListTile(
              title: Row(
                children: [
                  Text((u['nickname'] ?? u['account']).toString(), style: const TextStyle(fontWeight: FontWeight.w600)),
                  const SizedBox(width: 6),
                  if (isOwner)
                    const Text('[服主]', style: TextStyle(fontSize: 11, color: AppTheme.warn, fontWeight: FontWeight.w700))
                  else if (u['role'] == 'superadmin')
                    const Text('[管理员]', style: TextStyle(fontSize: 11, color: AppTheme.brand)),
                  if (banned)
                    const Text(' [已封禁]', style: TextStyle(fontSize: 11, color: AppTheme.danger)),
                ],
              ),
              subtitle: Text('@${u['account']} · ${online ? '在线' : '离线'} · ${u['session_count'] ?? 0} 会话'),
              trailing: (isOwner || isSelf)
                  ? null
                  : PopupMenuButton<String>(
                      onSelected: (act) async {
                        try {
                          if (act == 'ban') {
                            await app.adminRepo.setUserBanned(uid, !banned);
                            app.showToast(banned ? '已解封' : '已封禁');
                            await _loadAll();
                          } else if (act == 'kick') {
                            await app.adminRepo.kickUser(uid);
                            app.showToast('已强制踢下线');
                            await _loadAll();
                          } else if (act == 'reset_pwd') {
                            final ok = await showConfirmDialog(
                              context,
                              title: '重置用户密码',
                              message: '确定为 @${u['account']} 生成临时密码并强制其下次登录修改？',
                            );
                            if (!ok) return;
                            final res = await app.adminRepo.resetUserPassword(uid);
                            final tempPwd = (res['temp_password'] ?? '').toString();
                            if (tempPwd.isNotEmpty) {
                              await Clipboard.setData(ClipboardData(text: tempPwd));
                              app.showToast('临时密码已复制：$tempPwd');
                            }
                          }
                        } catch (e) {
                          app.showToast(e.toString());
                        }
                      },
                      itemBuilder: (_) => [
                        PopupMenuItem(value: 'ban', child: Text(banned ? '解除封禁' : '封禁账号')),
                        const PopupMenuItem(value: 'kick', child: Text('强制下线')),
                        const PopupMenuItem(value: 'reset_pwd', child: Text('重置临时密码')),
                      ],
                    ),
            ),
          );
        },
      ),
    );
  }
}
