import 'dart:io';
import 'package:material_ui/material_ui.dart';
import 'package:flutter/services.dart';
import 'package:image_picker/image_picker.dart';
import '../../core/constants.dart';
import '../../core/theme.dart';
import '../../core/utils.dart';
import '../../models/models.dart';
import '../../state/app_state.dart';
import '../widgets/avatar_widget.dart';
import '../widgets/common_widgets.dart';
import 'admin_center_screen.dart';

class SettingsTab extends StatefulWidget {
  const SettingsTab({super.key});

  @override
  State<SettingsTab> createState() => _SettingsTabState();
}

class _SettingsTabState extends State<SettingsTab> {
  int _localMsgCount = 0;

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) => _refreshLocalCount());
  }

  Future<void> _refreshLocalCount() async {
    final app = AppStateScope.of(context);
    final cnt = await app.chatRepo.countLocalScope(app.localScope);
    if (mounted) setState(() => _localMsgCount = cnt);
  }

  Future<void> _changeAvatar() async {
    final app = AppStateScope.of(context);
    final picked = await ImagePicker().pickImage(source: ImageSource.gallery, imageQuality: 85, maxWidth: 512);
    if (picked == null) return;
    try {
      await app.authRepo.uploadAvatar(
        file: File(picked.path),
        filename: picked.name,
      );
      await app.refreshMe();
      app.showToast('头像已更新');
    } catch (e) {
      app.showToast(e.toString());
    }
  }

  Future<void> _editProfile() async {
    final app = AppStateScope.of(context);
    final u = app.user;
    if (u == null) return;
    final nickCtrl = TextEditingController(text: u.nickname);
    final sigCtrl = TextEditingController(text: u.signature);
    String st = u.statusPref;

    final saved = await showDialog<bool>(
      context: context,
      builder: (ctx) => StatefulBuilder(
        builder: (ctx, setDlg) => AlertDialog(
          title: const Text('编辑个人资料'),
          content: Column(
            mainAxisSize: MainAxisSize.min,
            children: [
              TextField(controller: nickCtrl, maxLength: 24, decoration: const InputDecoration(labelText: '昵称')),
              const SizedBox(height: 8),
              TextField(controller: sigCtrl, maxLength: 60, decoration: const InputDecoration(labelText: '个性签名')),
              const SizedBox(height: 8),
              DropdownButtonFormField<String>(
                initialValue: st,
                decoration: const InputDecoration(labelText: '在线状态'),
                items: const [
                  DropdownMenuItem(value: 'online', child: Text('在线')),
                  DropdownMenuItem(value: 'busy', child: Text('忙碌')),
                  DropdownMenuItem(value: 'away', child: Text('离开')),
                  DropdownMenuItem(value: 'invisible', child: Text('隐身')),
                ],
                onChanged: (v) => setDlg(() => st = v ?? 'online'),
              ),
            ],
          ),
          actions: [
            TextButton(onPressed: () => Navigator.pop(ctx, false), child: const Text('取消')),
            FilledButton(onPressed: () => Navigator.pop(ctx, true), child: const Text('保存')),
          ],
        ),
      ),
    );
    if (saved == true) {
      try {
        await app.authRepo.updateProfile(
          nickname: nickCtrl.text.trim(),
          signature: sigCtrl.text.trim(),
          statusPref: st,
        );
        await app.refreshMe();
        app.showToast('个人资料已保存');
      } catch (e) {
        app.showToast(e.toString());
      }
    }
    nickCtrl.dispose();
    sigCtrl.dispose();
  }

  Future<void> _showChangePasswordDialog() async {
    final app = AppStateScope.of(context);
    final oldCtrl = TextEditingController();
    final newCtrl = TextEditingController();
    final new2Ctrl = TextEditingController();
    bool busy = false;
    String errMsg = '';

    await showDialog(
      context: context,
      builder: (ctx) => StatefulBuilder(
        builder: (ctx, setDlg) => AlertDialog(
          title: const Text('修改登录密码'),
          content: SingleChildScrollView(
            child: Column(
              mainAxisSize: MainAxisSize.min,
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                InlineBanner(text: errMsg, isError: true),
                TextField(controller: oldCtrl, obscureText: true, decoration: const InputDecoration(labelText: '当前密码')),
                const SizedBox(height: 10),
                TextField(controller: newCtrl, obscureText: true, decoration: const InputDecoration(labelText: '新密码（至少 6 位）')),
                const SizedBox(height: 10),
                TextField(controller: new2Ctrl, obscureText: true, decoration: const InputDecoration(labelText: '确认新密码')),
              ],
            ),
          ),
          actions: [
            TextButton(onPressed: busy ? null : () => Navigator.pop(ctx), child: const Text('取消')),
            FilledButton(
              onPressed: busy
                  ? null
                  : () async {
                      if (oldCtrl.text.isEmpty) {
                        setDlg(() => errMsg = '请输入当前密码');
                        return;
                      }
                      if (newCtrl.text.length < 6 || newCtrl.text != new2Ctrl.text) {
                        setDlg(() => errMsg = '新密码至少 6 位且两次输入需一致');
                        return;
                      }
                      setDlg(() {
                        busy = true;
                        errMsg = '';
                      });
                      try {
                        await app.authRepo.changePassword(
                          oldPassword: oldCtrl.text,
                          newPassword: newCtrl.text,
                        );
                        if (ctx.mounted) Navigator.pop(ctx);
                        await app.refreshMe();
                        app.showToast('密码已更新，其他设备会话已自动下线');
                      } catch (e) {
                        if (ctx.mounted) {
                          setDlg(() {
                            busy = false;
                            errMsg = e.toString();
                          });
                        }
                      }
                    },
              child: Text(busy ? '提交中…' : '确认修改'),
            ),
          ],
        ),
      ),
    );
    oldCtrl.dispose();
    newCtrl.dispose();
    new2Ctrl.dispose();
  }

  Future<void> _showResetRecoveryKeyDialog() async {
    final app = AppStateScope.of(context);
    final pwdCtrl = TextEditingController();
    bool busy = false;
    String errMsg = '';
    await showDialog(
      context: context,
      builder: (ctx) => StatefulBuilder(
        builder: (ctx, setDlg) => AlertDialog(
          title: const Text('重新生成账户恢复密钥'),
          content: SingleChildScrollView(
            child: Column(
              mainAxisSize: MainAxisSize.min,
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                InlineBanner(text: errMsg, isError: true),
                const Text('生成新密钥后，旧恢复密钥将立即失效。请输入当前密码验证：', style: TextStyle(fontSize: 13)),
                const SizedBox(height: 10),
                TextField(controller: pwdCtrl, obscureText: true, decoration: const InputDecoration(labelText: '当前密码')),
              ],
            ),
          ),
          actions: [
            TextButton(onPressed: busy ? null : () => Navigator.pop(ctx), child: const Text('取消')),
            FilledButton(
              onPressed: busy
                  ? null
                  : () async {
                      if (pwdCtrl.text.isEmpty) {
                        setDlg(() => errMsg = '请输入当前密码');
                        return;
                      }
                      setDlg(() {
                        busy = true;
                        errMsg = '';
                      });
                      try {
                        final newKey = await app.authRepo.resetRecoveryKey(pwdCtrl.text);
                        if (ctx.mounted) Navigator.pop(ctx);
                        if (newKey.isNotEmpty && mounted) {
                          await Clipboard.setData(ClipboardData(text: newKey));
                          if (!mounted) return;
                          showDialog(
                            context: context,
                            builder: (c2) => AlertDialog(
                              title: const Text('新账户恢复密钥（已复制）'),
                              content: SelectableText(newKey, style: const TextStyle(fontFamily: 'monospace', fontSize: 16, fontWeight: FontWeight.w700, color: AppTheme.brand)),
                              actions: [FilledButton(onPressed: () => Navigator.pop(c2), child: const Text('我已保存'))],
                            ),
                          );
                        }
                      } catch (e) {
                        if (ctx.mounted) {
                          setDlg(() {
                            busy = false;
                            errMsg = e.toString();
                          });
                        }
                      }
                    },
              child: Text(busy ? '生成中…' : '生成新密钥'),
            ),
          ],
        ),
      ),
    );
    pwdCtrl.dispose();
  }

  Future<void> _showSessionsSheet() async {
    final app = AppStateScope.of(context);
    List<DeviceSession> list = [];
    bool loading = true;
    bool initialized = false;
    bool closed = false;
    String bannerMsg = '';
    bool bannerErr = false;

    Future<void> reload(StateSetter setModal) async {
      if (closed) return;
      setModal(() => loading = true);
      try {
        final fetched = await app.authRepo.listSessions();
        if (closed) return;
        list = fetched;
      } catch (e) {
        if (!closed) {
          bannerMsg = e.toString();
          bannerErr = true;
        }
      }
      if (!closed) setModal(() => loading = false);
    }

    await showModalBottomSheet(
      context: context,
      isScrollControlled: true,
      useSafeArea: true,
      builder: (ctx) => StatefulBuilder(
        builder: (ctx, setModal) {
          if (!initialized) {
            initialized = true;
            Future.microtask(() => reload(setModal));
          }
          return SizedBox(
            height: 430,
            child: Padding(
              padding: const EdgeInsets.all(16),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: [
                  Row(
                    children: [
                      const Text('多端登录设备管理', style: TextStyle(fontSize: 17, fontWeight: FontWeight.w700)),
                      const Spacer(),
                      TextButton(
                        onPressed: () async {
                          try {
                            await app.authRepo.revokeOtherSessions();
                            if (!closed) {
                              setModal(() {
                                bannerMsg = '已下线其他设备';
                                bannerErr = false;
                              });
                            }
                            await reload(setModal);
                          } catch (e) {
                            if (!closed) {
                              setModal(() {
                                bannerMsg = e.toString();
                                bannerErr = true;
                              });
                            }
                          }
                        },
                        child: const Text('踢出其他设备'),
                      ),
                    ],
                  ),
                  const Text('支持 PC 电脑端与手机端同时在线', style: TextStyle(fontSize: 12, color: Colors.grey)),
                  const SizedBox(height: 8),
                  InlineBanner(text: bannerMsg, isError: bannerErr),
                  Expanded(
                    child: loading
                        ? const Center(child: CircularProgressIndicator())
                        : ListView.separated(
                            itemCount: list.length,
                            separatorBuilder: (_, _) => const Divider(height: 1),
                            itemBuilder: (_, i) {
                              final s = list[i];
                              final isMob = s.clientType == 'mobile';
                              return ListTile(
                                contentPadding: EdgeInsets.zero,
                                leading: Icon(
                                  isMob ? Icons.smartphone_rounded : Icons.desktop_windows_rounded,
                                  color: s.current ? AppTheme.brand : null,
                                ),
                                title: Row(
                                  children: [
                                    Flexible(child: Text(s.deviceName, overflow: TextOverflow.ellipsis, style: const TextStyle(fontWeight: FontWeight.w600, fontSize: 14))),
                                    if (s.current)
                                      const Padding(
                                        padding: EdgeInsets.only(left: 6),
                                        child: Text('当前设备', style: TextStyle(fontSize: 11, color: AppTheme.brand, fontWeight: FontWeight.w700)),
                                      ),
                                  ],
                                ),
                                subtitle: Text('${isMob ? '手机端' : '电脑端'} · 登录于 ${formatTime(s.createdAt)}', style: const TextStyle(fontSize: 12)),
                                trailing: s.current
                                    ? null
                                    : TextButton(
                                        onPressed: () async {
                                          try {
                                            await app.authRepo.revokeSession(s.id);
                                            if (!closed) {
                                              setModal(() {
                                                bannerMsg = '已踢出该设备';
                                                bannerErr = false;
                                              });
                                            }
                                            await reload(setModal);
                                          } catch (e) {
                                            if (!closed) {
                                              setModal(() {
                                                bannerMsg = e.toString();
                                                bannerErr = true;
                                              });
                                            }
                                          }
                                        },
                                        child: const Text('下线', style: TextStyle(color: AppTheme.danger)),
                                      ),
                              );
                            },
                          ),
                  ),
                ],
              ),
            ),
          );
        },
      ),
    );
    closed = true;
  }

  Future<void> _showAccountSwitcherSheet() async {
    final app = AppStateScope.of(context);
    await showModalBottomSheet(
      context: context,
      useSafeArea: true,
      builder: (ctx) => Padding(
        padding: const EdgeInsets.all(16),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            const Text('快速切换账号', style: TextStyle(fontSize: 17, fontWeight: FontWeight.w700)),
            const SizedBox(height: 4),
            const Text('点击已保存账号即可免密一键切换，聊天记录按账号严格隔离。', style: TextStyle(fontSize: 12, color: Colors.grey)),
            const SizedBox(height: 12),
            ConstrainedBox(
              constraints: const BoxConstraints(maxHeight: 340),
              child: SingleChildScrollView(
                child: Column(
                  mainAxisSize: MainAxisSize.min,
                  children: app.savedAccounts.map((sa) {
                    final isCur = sa.account == app.user?.account;
                    return ListTile(
                      contentPadding: EdgeInsets.zero,
                      leading: AvatarWidget(name: sa.nickname, url: sa.avatarUrl, size: 38, seed: sa.userId > 0 ? sa.userId.toString() : sa.account),
                      title: Text(sa.nickname, style: const TextStyle(fontWeight: FontWeight.w600)),
                      subtitle: Text('@${sa.account}'),
                      trailing: isCur
                          ? const Chip(label: Text('当前使用', style: TextStyle(fontSize: 11)), visualDensity: VisualDensity.compact)
                          : FilledButton.tonal(
                              onPressed: () {
                                Navigator.pop(ctx);
                                app.quickSwitchToAccount(sa);
                              },
                              child: Text(sa.token != null && sa.token!.isNotEmpty ? '一键切换' : '输密码登录'),
                            ),
                    );
                  }).toList(),
                ),
              ),
            ),
            const SizedBox(height: 10),
            FilledButton.icon(
              onPressed: () {
                Navigator.pop(ctx);
                app.switchToAddAccount();
              },
              icon: const Icon(Icons.add_rounded),
              label: const Text('登录 / 添加其他账号'),
            ),
          ],
        ),
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final app = AppStateScope.of(context);
    final u = app.user;
    if (u == null) return const SizedBox.shrink();

    return Scaffold(
      appBar: AppBar(title: const Text('我的与设置')),
      body: RefreshIndicator(
        onRefresh: () async {
          await app.refreshMe();
          await _refreshLocalCount();
        },
        child: ListView(
          physics: const AlwaysScrollableScrollPhysics(),
          padding: const EdgeInsets.all(14),
        children: [
          Card(
            child: Padding(
              padding: const EdgeInsets.all(14),
              child: Row(
                children: [
                  GestureDetector(
                    onTap: _changeAvatar,
                    child: AvatarWidget(
                      name: u.nickname,
                      url: u.avatarUrl,
                      size: 56,
                      seed: u.id.toString(),
                      status: u.statusPref,
                      showStatus: true,
                    ),
                  ),
                  const SizedBox(width: 14),
                  Expanded(
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        Row(
                          children: [
                            Flexible(
                              child: Text(u.nickname, overflow: TextOverflow.ellipsis, style: const TextStyle(fontSize: 17, fontWeight: FontWeight.w700)),
                            ),
                            if (u.isServerOwner)
                              Container(
                                margin: const EdgeInsets.only(left: 6),
                                padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 2),
                                decoration: BoxDecoration(
                                  color: AppTheme.warn.withValues(alpha: 0.16),
                                  borderRadius: BorderRadius.circular(6),
                                ),
                                child: const Text('服主', style: TextStyle(fontSize: 10.5, fontWeight: FontWeight.w700, color: AppTheme.warn)),
                              ),
                          ],
                        ),
                        const SizedBox(height: 2),
                        Text('@${u.account} · ${statusLabel(u.statusPref)}', style: const TextStyle(fontSize: 12.5, color: Colors.grey)),
                        if (u.signature.isNotEmpty)
                          Text(u.signature, maxLines: 1, overflow: TextOverflow.ellipsis, style: const TextStyle(fontSize: 12, color: Colors.grey)),
                      ],
                    ),
                  ),
                  IconButton(onPressed: _editProfile, icon: const Icon(Icons.edit_outlined)),
                ],
              ),
            ),
          ),
          if (u.isSuperAdmin) ...[
            const SizedBox(height: 10),
            Card(
              child: ListTile(
                leading: const Icon(Icons.workspace_premium_rounded, color: AppTheme.warn),
                title: const Text('服主管理中心', style: TextStyle(fontWeight: FontWeight.w700)),
                subtitle: const Text('注册模式、邀请码、成员封禁与系统状态'),
                trailing: const Icon(Icons.chevron_right_rounded),
                onTap: () => Navigator.of(context).push(
                  MaterialPageRoute(builder: (_) => const AdminCenterScreen()),
                ),
              ),
            ),
          ],
          const SizedBox(height: 10),
          Card(
            child: Column(
              children: [
                ListTile(
                  leading: const Icon(Icons.swap_horiz_rounded, color: AppTheme.brand),
                  title: const Text('快速切换账号'),
                  subtitle: Text('本机已保存 ${app.savedAccounts.length} 个账号'),
                  trailing: const Icon(Icons.chevron_right_rounded),
                  onTap: _showAccountSwitcherSheet,
                ),
                const Divider(height: 1),
                ListTile(
                  leading: const Icon(Icons.devices_rounded),
                  title: const Text('多端登录设备管理'),
                  subtitle: const Text('查看当前在线的电脑端与手机端会话'),
                  trailing: const Icon(Icons.chevron_right_rounded),
                  onTap: _showSessionsSheet,
                ),
                const Divider(height: 1),
                ListTile(
                  leading: const Icon(Icons.lock_reset_rounded),
                  title: const Text('修改密码'),
                  trailing: const Icon(Icons.chevron_right_rounded),
                  onTap: _showChangePasswordDialog,
                ),
                const Divider(height: 1),
                ListTile(
                  leading: const Icon(Icons.vpn_key_outlined),
                  title: const Text('重置账户恢复密钥'),
                  trailing: const Icon(Icons.chevron_right_rounded),
                  onTap: _showResetRecoveryKeyDialog,
                ),
              ],
            ),
          ),
          const SizedBox(height: 10),
          Card(
            child: Padding(
              padding: const EdgeInsets.all(14),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  const Text('外观主题', style: TextStyle(fontWeight: FontWeight.w600)),
                  const SizedBox(height: 10),
                  SegmentedButton<ThemeMode>(
                    segments: const [
                      ButtonSegment(value: ThemeMode.system, label: Text('跟随系统')),
                      ButtonSegment(value: ThemeMode.light, label: Text('浅色')),
                      ButtonSegment(value: ThemeMode.dark, label: Text('深色')),
                    ],
                    selected: {app.themeMode},
                    onSelectionChanged: (s) => app.setThemeMode(s.first),
                  ),
                ],
              ),
            ),
          ),
          const SizedBox(height: 10),
          Card(
            child: Column(
              children: [
                ListTile(
                  leading: const Icon(Icons.storage_rounded),
                  title: const Text('本机 SQLite 聊天记录'),
                  subtitle: Text('当前账号已缓存 $_localMsgCount 条消息（云端 24h 自删，本机持久保存）'),
                  trailing: TextButton(
                    onPressed: () async {
                      final ok = await showConfirmDialog(
                        context,
                        title: '清空本机缓存消息',
                        message: '确定清空当前账号在手机本机缓存的所有历史聊天记录？云端近 24h 内消息不受影响。',
                        confirmText: '清空',
                        danger: true,
                      );
                      if (!ok) return;
                      await app.chatRepo.clearLocalScope(app.localScope);
                      await _refreshLocalCount();
                      app.showToast('已清空本机缓存消息');
                    },
                    child: const Text('清空', style: TextStyle(color: AppTheme.danger)),
                  ),
                ),
                const Divider(height: 1),
                ListTile(
                  leading: Icon(
                    Icons.system_update_rounded,
                    color: app.availableUpdate != null ? AppTheme.brand : null,
                  ),
                  title: Row(
                    children: [
                      const Text('软件更新'),
                      if (app.availableUpdate != null)
                        Container(
                          margin: const EdgeInsets.only(left: 8),
                          padding: const EdgeInsets.symmetric(horizontal: 7, vertical: 2),
                          decoration: BoxDecoration(
                            color: AppTheme.danger,
                            borderRadius: BorderRadius.circular(10),
                          ),
                          child: Text(
                            'V${app.availableUpdate!.version}',
                            style: const TextStyle(color: Colors.white, fontSize: 10.5, fontWeight: FontWeight.w700),
                          ),
                        ),
                    ],
                  ),
                  subtitle: Text('当前版本 V${AppConstants.appVersion}（Android 原生版）'),
                  trailing: const Icon(Icons.chevron_right_rounded),
                  onTap: () {
                    if (app.availableUpdate != null) {
                      app.openUpdateDialog();
                    } else {
                      app.checkForUpdates(manual: true);
                    }
                  },
                ),
              ],
            ),
          ),
          const SizedBox(height: 18),
          OutlinedButton.icon(
            style: OutlinedButton.styleFrom(
              foregroundColor: AppTheme.danger,
              padding: const EdgeInsets.symmetric(vertical: 13),
            ),
            onPressed: () async {
              final ok = await showConfirmDialog(
                context,
                title: '退出当前账号',
                message: '确定退出当前手机账号？（不影响已登录的电脑端）',
                confirmText: '退出登录',
                danger: true,
              );
              if (ok) await app.logout();
            },
            icon: const Icon(Icons.logout_rounded),
            label: const Text('退出当前账号'),
          ),
          const SizedBox(height: 24),
        ],
        ),
      ),
    );
  }
}
