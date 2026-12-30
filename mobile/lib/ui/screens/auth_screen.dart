import 'package:material_ui/material_ui.dart';
import 'package:flutter/services.dart';
import '../../core/constants.dart';
import '../../core/theme.dart';
import '../../core/utils.dart';
import '../../models/models.dart';
import '../../state/app_state.dart';
import '../widgets/avatar_widget.dart';

class AuthScreen extends StatefulWidget {
  const AuthScreen({super.key});

  @override
  State<AuthScreen> createState() => _AuthScreenState();
}

class _AuthScreenState extends State<AuthScreen> {
  int _tab = 0; // 0=login, 1=register, 2=reset
  final _accountCtrl = TextEditingController();
  final _passCtrl = TextEditingController();
  final _nickCtrl = TextEditingController();
  final _inviteCtrl = TextEditingController();
  final _recKeyCtrl = TextEditingController(text: generateClientRecoveryKey());
  final _resetRecCtrl = TextEditingController();
  final _resetPassCtrl = TextEditingController();
  final _resetPass2Ctrl = TextEditingController();

  bool _obscurePass = true;
  bool _busy = false;
  String _error = '';
  String _infoMsg = '';
  String _switchingAccount = '';

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!mounted) return;
      final app = AppStateScope.of(context);
      if (app.prefillAccount.isNotEmpty) {
        _accountCtrl.text = app.prefillAccount;
      }
      if (app.bootstrapInfo == null) {
        app.probeBootstrap();
      }
    });
  }

  @override
  void dispose() {
    _accountCtrl.dispose();
    _passCtrl.dispose();
    _nickCtrl.dispose();
    _inviteCtrl.dispose();
    _recKeyCtrl.dispose();
    _resetRecCtrl.dispose();
    _resetPassCtrl.dispose();
    _resetPass2Ctrl.dispose();
    super.dispose();
  }

  Future<void> _openServerDialog() async {
    final app = AppStateScope.of(context);
    final ctrl = TextEditingController(text: app.serverUrl);
    String? errMsg;
    try {
      await showDialog<void>(
        context: context,
        builder: (ctx) => StatefulBuilder(
          builder: (ctx, setS) => AlertDialog(
            title: const Text('自定义服务器地址'),
            content: Column(
              mainAxisSize: MainAxisSize.min,
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                const Text(
                  '填写你自建的 PrivateChat 服务端地址（局域网或公网域名均可）：',
                  style: TextStyle(fontSize: 12.5, color: Colors.grey),
                ),
                const SizedBox(height: 10),
                TextField(
                  controller: ctrl,
                  keyboardType: TextInputType.url,
                  autocorrect: false,
                  decoration: InputDecoration(
                    labelText: '服务器地址',
                    hintText: 'https://chat.example.com',
                    errorText: errMsg,
                  ),
                ),
              ],
            ),
            actions: [
              TextButton(
                onPressed: () async {
                  await app.resetServerUrl();
                  if (ctx.mounted) Navigator.of(ctx).pop();
                },
                child: const Text('恢复默认'),
              ),
              TextButton(
                onPressed: () => Navigator.of(ctx).pop(),
                child: const Text('取消'),
              ),
              FilledButton(
                onPressed: () async {
                  final err = await app.updateServerUrl(ctrl.text);
                  if (err != null) {
                    setS(() => errMsg = err);
                    return;
                  }
                  if (ctx.mounted) Navigator.of(ctx).pop();
                },
                child: const Text('连接'),
              ),
            ],
          ),
        ),
      );
    } finally {
      ctrl.dispose();
    }
  }

  Future<void> _submitLogin() async {
    final app = AppStateScope.of(context);
    final acc = _accountCtrl.text.trim();
    final pwd = _passCtrl.text;
    if (acc.isEmpty || pwd.isEmpty) {
      setState(() => _error = '请输入账号和密码');
      return;
    }
    setState(() {
      _busy = true;
      _error = '';
      _infoMsg = '';
    });
    try {
      final res = await app.authRepo.login(account: acc, password: pwd);
      await app.onAuthSuccess(
        loggedUser: UserProfile.fromJson(res['user'] as Map<String, dynamic>),
        token: (res['token'] ?? '').toString(),
        srvInstanceId: res['server_instance_id']?.toString(),
        kickedPrevious: res['kicked_previous'] == true,
      );
    } catch (e) {
      if (mounted) setState(() => _error = e.toString());
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _submitRegister() async {
    final app = AppStateScope.of(context);
    final acc = _accountCtrl.text.trim();
    final pwd = _passCtrl.text;
    final nick = _nickCtrl.text.trim();
    final invite = _inviteCtrl.text.trim();
    final recKey = _recKeyCtrl.text.trim();
    if (acc.length < 3 || pwd.length < 6) {
      setState(() => _error = '账号需 3–24 位，密码至少 6 位');
      return;
    }
    final info = app.bootstrapInfo;
    final inviteRequired = info != null && !info.isFirstUser && info.registrationMode == 'invite';
    if (inviteRequired && invite.isEmpty) {
      setState(() => _error = '请输入邀请码');
      return;
    }
    setState(() {
      _busy = true;
      _error = '';
      _infoMsg = '';
    });
    try {
      final res = await app.authRepo.register(
        account: acc,
        password: pwd,
        nickname: nick.isNotEmpty ? nick : acc,
        inviteCode: invite,
        recoveryKey: recKey,
      );
      await app.onAuthSuccess(
        loggedUser: UserProfile.fromJson(res['user'] as Map<String, dynamic>),
        token: (res['token'] ?? '').toString(),
        srvInstanceId: res['server_instance_id']?.toString(),
        recoveryKey: res['recovery_key']?.toString(),
        userSetRecoveryKey: recKey.isNotEmpty,
      );
    } catch (e) {
      if (mounted) setState(() => _error = e.toString());
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _submitReset() async {
    final app = AppStateScope.of(context);
    final acc = _accountCtrl.text.trim();
    final key = _resetRecCtrl.text.trim();
    final p1 = _resetPassCtrl.text;
    final p2 = _resetPass2Ctrl.text;
    if (acc.isEmpty || key.isEmpty || p1.length < 6) {
      setState(() => _error = '请完整填写账号、恢复密钥与新密码（至少 6 位）');
      return;
    }
    if (p1 != p2) {
      setState(() => _error = '两次输入的新密码不一致');
      return;
    }
    setState(() {
      _busy = true;
      _error = '';
      _infoMsg = '';
    });
    try {
      final res = await app.authRepo.resetPassword(
        account: acc,
        recoveryKey: key,
        newPassword: p1,
      );
      final newKey = (res['new_recovery_key'] ?? '').toString();
      if (!mounted) return;
      setState(() {
        _tab = 0;
        _passCtrl.text = '';
        _resetRecCtrl.text = '';
        _resetPassCtrl.text = '';
        _resetPass2Ctrl.text = '';
        _infoMsg = newKey.isNotEmpty
            ? '密码已重置！请保存新恢复密钥：$newKey'
            : '密码已重置，请使用新密码登录';
      });
      if (newKey.isNotEmpty) {
        await Clipboard.setData(ClipboardData(text: newKey));
        app.showToast('密码已重置，新恢复密钥已复制到剪贴板');
      }
    } catch (e) {
      if (mounted) setState(() => _error = e.toString());
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final app = AppStateScope.of(context);
    final info = app.bootstrapInfo;
    final regMode = info?.registrationMode ?? 'invite';
    final regClosed = info != null && !info.isFirstUser && regMode == 'closed';
    final inviteRequired = info != null && !info.isFirstUser && regMode == 'invite';
    final showInvite = info == null || (!info.isFirstUser && regMode != 'closed');

    return Scaffold(
      body: SafeArea(
        child: Center(
          child: SingleChildScrollView(
            padding: const EdgeInsets.symmetric(horizontal: 20, vertical: 24),
            child: ConstrainedBox(
              constraints: const BoxConstraints(maxWidth: 420),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: [
                  Row(
                    children: [
                      ClipRRect(
                        borderRadius: BorderRadius.circular(14),
                        child: Image.asset('assets/logo.png', width: 52, height: 52),
                      ),
                      const SizedBox(width: 14),
                      Expanded(
                        child: Column(
                          crossAxisAlignment: CrossAxisAlignment.start,
                          children: [
                            Text(
                              info?.serverName ?? 'PrivateChat',
                              style: const TextStyle(fontSize: 22, fontWeight: FontWeight.w700),
                            ),
                            Text(
                              AppConstants.allowCustomServer
                                  ? '本地测试 · V${AppConstants.appVersion} · ${app.serverUrl}'
                                  : '移动端 · V${AppConstants.appVersion} · 与电脑端同步在线',
                              maxLines: 1,
                              overflow: TextOverflow.ellipsis,
                              style: TextStyle(
                                fontSize: 12,
                                color: Theme.of(context).colorScheme.onSurfaceVariant,
                              ),
                            ),
                          ],
                        ),
                      ),
                      if (AppConstants.allowCustomServer)
                        IconButton(
                          tooltip: '切换测试服务器地址',
                          onPressed: _openServerDialog,
                          icon: const Icon(Icons.dns_outlined, size: 22),
                        ),
                    ],
                  ),
                  const SizedBox(height: 16),
                  // Policy pill
                  Container(
                    padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 9),
                    decoration: BoxDecoration(
                      color: Theme.of(context).colorScheme.surfaceContainerHighest.withValues(alpha: 0.55),
                      borderRadius: BorderRadius.circular(12),
                    ),
                    child: Row(
                      mainAxisAlignment: MainAxisAlignment.spaceEvenly,
                      children: [
                        Row(
                          mainAxisSize: MainAxisSize.min,
                          children: [
                            const Icon(Icons.schedule_rounded, size: 15, color: AppTheme.brand),
                            const SizedBox(width: 5),
                            Text('云端消息 ${info?.msgTtlHours ?? 24}h 自删', style: const TextStyle(fontSize: 12)),
                          ],
                        ),
                        Row(
                          mainAxisSize: MainAxisSize.min,
                          children: [
                            const Icon(Icons.folder_delete_outlined, size: 15, color: AppTheme.brand),
                            const SizedBox(width: 5),
                            Text('群文件 ${info?.groupFileTtlDays ?? 7} 天自删', style: const TextStyle(fontSize: 12)),
                          ],
                        ),
                      ],
                    ),
                  ),
                  if (app.authNotice.isNotEmpty) ...[
                    const SizedBox(height: 12),
                    Container(
                      padding: const EdgeInsets.all(12),
                      decoration: BoxDecoration(
                        color: AppTheme.warn.withValues(alpha: 0.14),
                        borderRadius: BorderRadius.circular(12),
                        border: Border.all(color: AppTheme.warn.withValues(alpha: 0.4)),
                      ),
                      child: Row(
                        children: [
                          const Icon(Icons.info_outline_rounded, size: 18, color: AppTheme.warn),
                          const SizedBox(width: 8),
                          Expanded(child: Text(app.authNotice, style: const TextStyle(fontSize: 12.5))),
                          IconButton(
                            visualDensity: VisualDensity.compact,
                            onPressed: app.dismissAuthNotice,
                            icon: const Icon(Icons.close, size: 16),
                          ),
                        ],
                      ),
                    ),
                  ],
                  if (app.savedAccounts.isNotEmpty && _tab == 0) ...[
                    const SizedBox(height: 14),
                    Text(
                      '本机快捷账号（点击免密切换）',
                      style: TextStyle(
                        fontSize: 12,
                        fontWeight: FontWeight.w600,
                        color: Theme.of(context).colorScheme.onSurfaceVariant,
                      ),
                    ),
                    const SizedBox(height: 8),
                    ...app.savedAccounts.map(
                      (sa) => Card(
                        margin: const EdgeInsets.only(bottom: 8),
                        child: ListTile(
                          dense: true,
                          leading: AvatarWidget(
                            name: sa.nickname,
                            url: sa.avatarUrl,
                            size: 38,
                            seed: sa.userId > 0 ? sa.userId.toString() : sa.account,
                          ),
                          title: Text(sa.nickname, style: const TextStyle(fontWeight: FontWeight.w600, fontSize: 14)),
                          subtitle: Text('@${sa.account}', style: const TextStyle(fontSize: 12)),
                          trailing: Row(
                            mainAxisSize: MainAxisSize.min,
                            children: [
                              if (_switchingAccount == sa.account)
                                const SizedBox(width: 18, height: 18, child: CircularProgressIndicator(strokeWidth: 2))
                              else if (sa.token != null && sa.token!.isNotEmpty)
                                Container(
                                  padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 3),
                                  decoration: BoxDecoration(
                                    color: AppTheme.brand.withValues(alpha: 0.14),
                                    borderRadius: BorderRadius.circular(20),
                                  ),
                                  child: const Text('一键登录', style: TextStyle(fontSize: 11, color: AppTheme.brand, fontWeight: FontWeight.w600)),
                                ),
                              IconButton(
                                visualDensity: VisualDensity.compact,
                                onPressed: _switchingAccount.isNotEmpty
                                    ? null
                                    : () => app.removeSavedAccount(sa.account),
                                icon: const Icon(Icons.close_rounded, size: 16),
                              ),
                            ],
                          ),
                          onTap: _switchingAccount.isNotEmpty
                              ? null
                              : () async {
                                  if (sa.token != null && sa.token!.isNotEmpty) {
                                    setState(() => _switchingAccount = sa.account);
                                    try {
                                      await app.quickSwitchToAccount(sa);
                                    } finally {
                                      if (mounted) setState(() => _switchingAccount = '');
                                    }
                                  } else {
                                    _accountCtrl.text = sa.account;
                                  }
                                },
                        ),
                      ),
                    ),
                  ],
                  const SizedBox(height: 16),
                  SegmentedButton<int>(
                    segments: const [
                      ButtonSegment(value: 0, label: Text('登录')),
                      ButtonSegment(value: 1, label: Text('注册新号')),
                      ButtonSegment(value: 2, label: Text('找回密码')),
                    ],
                    selected: {_tab},
                    onSelectionChanged: (s) => setState(() {
                      _tab = s.first;
                      _error = '';
                      _infoMsg = '';
                    }),
                  ),
                  const SizedBox(height: 16),
                  if (_error.isNotEmpty)
                    Container(
                      margin: const EdgeInsets.only(bottom: 12),
                      padding: const EdgeInsets.all(10),
                      decoration: BoxDecoration(
                        color: AppTheme.danger.withValues(alpha: 0.12),
                        borderRadius: BorderRadius.circular(10),
                      ),
                      child: Text(_error, style: const TextStyle(color: AppTheme.danger, fontSize: 12.5)),
                    ),
                  if (_infoMsg.isNotEmpty)
                    Container(
                      margin: const EdgeInsets.only(bottom: 12),
                      padding: const EdgeInsets.all(10),
                      decoration: BoxDecoration(
                        color: AppTheme.ok.withValues(alpha: 0.12),
                        borderRadius: BorderRadius.circular(10),
                      ),
                      child: SelectableText(_infoMsg, style: const TextStyle(color: AppTheme.ok, fontSize: 12.5)),
                    ),
                  Card(
                    child: Padding(
                      padding: const EdgeInsets.all(16),
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.stretch,
                        children: [
                          TextField(
                            controller: _accountCtrl,
                            decoration: const InputDecoration(
                              labelText: '账号（3–24 位字母/数字/下划线）',
                              prefixIcon: Icon(Icons.person_outline_rounded, size: 20),
                            ),
                            textInputAction: TextInputAction.next,
                          ),
                          const SizedBox(height: 12),
                          if (_tab == 0) ...[
                            TextField(
                              controller: _passCtrl,
                              obscureText: _obscurePass,
                              decoration: InputDecoration(
                                labelText: '密码',
                                prefixIcon: const Icon(Icons.lock_outline_rounded, size: 20),
                                suffixIcon: IconButton(
                                  onPressed: () => setState(() => _obscurePass = !_obscurePass),
                                  icon: Icon(_obscurePass ? Icons.visibility_off_outlined : Icons.visibility_outlined, size: 20),
                                ),
                              ),
                              onSubmitted: (_) => _submitLogin(),
                            ),
                            const SizedBox(height: 18),
                            FilledButton(
                              onPressed: _busy ? null : _submitLogin,
                              style: FilledButton.styleFrom(padding: const EdgeInsets.symmetric(vertical: 14)),
                              child: Text(_busy ? '正在进入…' : '进入聊天'),
                            ),
                          ] else if (_tab == 1) ...[
                            if (regClosed)
                              const Padding(
                                padding: EdgeInsets.symmetric(vertical: 12),
                                child: Text(
                                  '服主当前已暂停公开注册，请联系服主协助开号。',
                                  style: TextStyle(color: AppTheme.warn, fontSize: 13),
                                ),
                              )
                            else ...[
                              TextField(
                                controller: _nickCtrl,
                                decoration: const InputDecoration(
                                  labelText: '昵称（选填）',
                                  prefixIcon: Icon(Icons.badge_outlined, size: 20),
                                ),
                              ),
                              const SizedBox(height: 12),
                              TextField(
                                controller: _passCtrl,
                                obscureText: _obscurePass,
                                decoration: InputDecoration(
                                  labelText: '密码（至少 6 位）',
                                  prefixIcon: const Icon(Icons.lock_outline_rounded, size: 20),
                                  suffixIcon: IconButton(
                                    onPressed: () => setState(() => _obscurePass = !_obscurePass),
                                    icon: Icon(_obscurePass ? Icons.visibility_off_outlined : Icons.visibility_outlined, size: 20),
                                  ),
                                ),
                              ),
                              if (showInvite) ...[
                                const SizedBox(height: 12),
                                TextField(
                                  controller: _inviteCtrl,
                                  decoration: InputDecoration(
                                    labelText: inviteRequired ? '邀请码（必填）' : '邀请码（选填）',
                                    prefixIcon: const Icon(Icons.confirmation_number_outlined, size: 20),
                                  ),
                                ),
                              ],
                              const SizedBox(height: 12),
                              TextField(
                                controller: _recKeyCtrl,
                                decoration: InputDecoration(
                                  labelText: '账户恢复密钥（忘记密码唯一凭证，请保存）',
                                  prefixIcon: const Icon(Icons.vpn_key_outlined, size: 20),
                                  suffixIcon: Row(
                                    mainAxisSize: MainAxisSize.min,
                                    children: [
                                      IconButton(
                                        tooltip: '重新生成',
                                        onPressed: () => setState(() => _recKeyCtrl.text = generateClientRecoveryKey()),
                                        icon: const Icon(Icons.refresh_rounded, size: 18),
                                      ),
                                      IconButton(
                                        tooltip: '复制',
                                        onPressed: () {
                                          Clipboard.setData(ClipboardData(text: _recKeyCtrl.text));
                                          app.showToast('已复制恢复密钥');
                                        },
                                        icon: const Icon(Icons.copy_rounded, size: 18),
                                      ),
                                    ],
                                  ),
                                ),
                              ),
                              const SizedBox(height: 18),
                              FilledButton(
                                onPressed: _busy ? null : _submitRegister,
                                style: FilledButton.styleFrom(padding: const EdgeInsets.symmetric(vertical: 14)),
                                child: Text(_busy ? '正在注册…' : '创建账号并进入'),
                              ),
                            ],
                          ] else ...[
                            TextField(
                              controller: _resetRecCtrl,
                              decoration: const InputDecoration(
                                labelText: '账户恢复密钥',
                                prefixIcon: Icon(Icons.vpn_key_outlined, size: 20),
                              ),
                            ),
                            const SizedBox(height: 12),
                            TextField(
                              controller: _resetPassCtrl,
                              obscureText: true,
                              decoration: const InputDecoration(
                                labelText: '新密码（至少 6 位）',
                                prefixIcon: Icon(Icons.lock_reset_rounded, size: 20),
                              ),
                            ),
                            const SizedBox(height: 12),
                            TextField(
                              controller: _resetPass2Ctrl,
                              obscureText: true,
                              decoration: const InputDecoration(
                                labelText: '再次输入新密码',
                                prefixIcon: Icon(Icons.lock_outline_rounded, size: 20),
                              ),
                            ),
                            const SizedBox(height: 18),
                            FilledButton(
                              onPressed: _busy ? null : _submitReset,
                              style: FilledButton.styleFrom(padding: const EdgeInsets.symmetric(vertical: 14)),
                              child: Text(_busy ? '提交中…' : '验证密钥并重置密码'),
                            ),
                          ],
                        ],
                      ),
                    ),
                  ),
                  const SizedBox(height: 14),
                  Text(
                    '聊天记录原生缓存在手机 SQLite 数据库中，云端 24h 清理后本机仍可搜索回看与导出；手机端与电脑端支持同时在线。',
                    textAlign: TextAlign.center,
                    style: TextStyle(fontSize: 11.5, color: Theme.of(context).colorScheme.onSurfaceVariant, height: 1.5),
                  ),
                ],
              ),
            ),
          ),
        ),
      ),
    );
  }
}
