import 'dart:io';
import 'package:file_picker/file_picker.dart';
import 'package:material_ui/material_ui.dart';
import 'package:flutter/services.dart';
import 'package:image_picker/image_picker.dart';
import 'package:url_launcher/url_launcher.dart';
import '../../core/theme.dart';
import '../../core/utils.dart';
import '../../models/models.dart';
import '../../state/app_state.dart';
import '../widgets/avatar_widget.dart';
import '../widgets/common_widgets.dart';
import '../widgets/group_announcements_card.dart';
import '../widgets/group_bots_tab.dart';
import '../widgets/group_llm_bots_card.dart';
import '../widgets/group_modules_card.dart';
import '../widgets/user_profile_sheet.dart';

class GroupDetailScreen extends StatefulWidget {
  final int groupId;
  final int initialTab;
  final void Function(String cmd)? onQuickSendCommand;
  final void Function(int userId)? onOpenDM;

  const GroupDetailScreen({
    super.key,
    required this.groupId,
    this.initialTab = 0,
    this.onQuickSendCommand,
    this.onOpenDM,
  });

  @override
  State<GroupDetailScreen> createState() => _GroupDetailScreenState();
}

class _GroupDetailScreenState extends State<GroupDetailScreen> with SingleTickerProviderStateMixin {
  late final TabController _tabCtrl;
  GroupInfo? _group;
  List<GroupMemberInfo> _members = [];
  List<GroupJoinReqItem> _joinReqs = [];
  List<GroupAnnouncement> _announcements = [];
  List<FileRecord> _files = [];
  int _fileUsage = 0;
  int _fileQuota = 2147483648;
  String _fileQuery = '';
  bool _uploadingFile = false;
  int _uploadPct = 0;

  Map<String, dynamic>? _checkinData;
  Map<String, dynamic>? _pointsData;
  List<Map<String, dynamic>> _polls = [];
  List<Map<String, dynamic>> _raffles = [];
  List<Map<String, dynamic>> _modules = [];
  List<Map<String, dynamic>> _llmBots = [];
  List<Map<String, dynamic>> _bots = [];
  bool _loading = true;
  int _loadSeq = 0;
  String _seenVersionsKey = '';

  @override
  void initState() {
    super.initState();
    _tabCtrl = TabController(length: 5, vsync: this, initialIndex: widget.initialTab.clamp(0, 4));
    WidgetsBinding.instance.addPostFrameCallback((_) => _loadAll());
  }

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    final app = AppStateScope.of(context);
    final vKey =
        '${app.membersVersion}:${app.filesVersion}:${app.activitiesVersion}:${app.announcementsVersion}:${app.groupMetaVersion}';
    if (_seenVersionsKey.isNotEmpty && vKey != _seenVersionsKey) {
      _seenVersionsKey = vKey;
      _loadAll();
    } else if (_seenVersionsKey.isEmpty) {
      _seenVersionsKey = vKey;
    }
  }

  @override
  void dispose() {
    _tabCtrl.dispose();
    super.dispose();
  }

  Future<void> _loadAll() async {
    final app = AppStateScope.of(context);
    final seq = ++_loadSeq;
    if (_group == null && mounted) {
      setState(() => _loading = true);
    }
    try {
      final bundle = await app.groupRepo.loadGroupDetailBundle(widget.groupId);
      List<Map<String, dynamic>> bots = [];
      try {
        bots = await app.groupRepo.listBots(widget.groupId);
      } catch (_) {}
      if (!mounted || seq != _loadSeq) return;
      setState(() {
        _group = bundle.group;
        _members = bundle.members;
        _files = bundle.files;
        _fileUsage = bundle.fileUsage;
        _fileQuota = bundle.fileQuota;
        _joinReqs = bundle.joinRequests;
        _announcements = bundle.announcements;
        _checkinData = bundle.checkinData;
        _pointsData = bundle.pointsData;
        _polls = bundle.polls;
        _raffles = bundle.raffles;
        _modules = bundle.modules;
        _llmBots = bundle.llmBots;
        _bots = bots;
        _loading = false;
      });
    } catch (e) {
      if (mounted && seq == _loadSeq) {
        setState(() => _loading = false);
        app.showToast(e.toString());
      }
    }
  }

  Future<void> _editGroupTextField({
    required String title,
    required String fieldKey,
    required String initialValue,
    int maxLines = 4,
    int maxLength = 500,
  }) async {
    final app = AppStateScope.of(context);
    final ctrl = TextEditingController(text: initialValue);
    final saved = await showDialog<bool>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: Text(title),
        content: TextField(
          controller: ctrl,
          maxLines: maxLines,
          maxLength: maxLength,
          decoration: InputDecoration(hintText: '输入$title…'),
        ),
        actions: [
          TextButton(onPressed: () => Navigator.pop(ctx, false), child: const Text('取消')),
          FilledButton(onPressed: () => Navigator.pop(ctx, true), child: const Text('保存')),
        ],
      ),
    );
    if (saved == true) {
      try {
        await app.groupRepo.updateGroup(widget.groupId, {fieldKey: ctrl.text.trim()});
        app.showToast('已更新$title');
        await app.refreshAll();
        await app.loadGroupDetail(widget.groupId);
        await _loadAll();
      } catch (e) {
        app.showToast(e.toString());
      }
    }
    ctrl.dispose();
  }

  Future<void> _changeGroupAvatar() async {
    final app = AppStateScope.of(context);
    final picked = await ImagePicker().pickImage(source: ImageSource.gallery, imageQuality: 85, maxWidth: 512);
    if (picked == null) return;
    try {
      final rec = await app.groupRepo.uploadGroupAvatar(
        groupId: widget.groupId,
        file: File(picked.path),
        filename: picked.name,
      );
      await app.groupRepo.updateGroup(widget.groupId, {'avatar_url': rec.url});
      app.showToast('群头像已更新');
      await app.refreshAll();
      await app.loadGroupDetail(widget.groupId);
      await _loadAll();
    } catch (e) {
      app.showToast(e.toString());
    }
  }

  Future<void> _uploadGroupFile() async {
    final app = AppStateScope.of(context);
    final res = await FilePicker.platform.pickFiles();
    if (res == null || res.files.isEmpty || res.files.first.path == null) return;
    final pf = res.files.first;
    setState(() {
      _uploadingFile = true;
      _uploadPct = 0;
    });
    try {
      await app.groupRepo.uploadGroupFile(
        groupId: widget.groupId,
        file: File(pf.path!),
        filename: pf.name,
        folder: '/',
        onProgress: (pct) {
          if (mounted) setState(() => _uploadPct = pct);
        },
      );
      app.showToast('群文件已上传（默认 7 天自删）');
      await _loadAll();
    } catch (e) {
      app.showToast(e.toString());
    } finally {
      if (mounted) setState(() => _uploadingFile = false);
    }
  }

  Future<void> _showCreatePollDialog() async {
    final app = AppStateScope.of(context);
    final qCtrl = TextEditingController();
    final optsCtrl = TextEditingController(text: '选项一\n选项二');
    bool multi = false;
    bool anon = false;
    bool busy = false;
    String errMsg = '';

    await showDialog(
      context: context,
      builder: (ctx) => StatefulBuilder(
        builder: (ctx, setDlg) => AlertDialog(
          title: const Text('发起群投票'),
          content: SingleChildScrollView(
            child: Column(
              mainAxisSize: MainAxisSize.min,
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                InlineBanner(text: errMsg, isError: true),
                TextField(controller: qCtrl, decoration: const InputDecoration(labelText: '投票主题')),
                const SizedBox(height: 10),
                TextField(
                  controller: optsCtrl,
                  maxLines: 5,
                  decoration: const InputDecoration(labelText: '选项（每行一个，至少 2 项）'),
                ),
                CheckboxListTile(
                  contentPadding: EdgeInsets.zero,
                  value: multi,
                  onChanged: (v) => setDlg(() => multi = v == true),
                  title: const Text('允许多选', style: TextStyle(fontSize: 13)),
                ),
                CheckboxListTile(
                  contentPadding: EdgeInsets.zero,
                  value: anon,
                  onChanged: (v) => setDlg(() => anon = v == true),
                  title: const Text('匿名投票', style: TextStyle(fontSize: 13)),
                ),
              ],
            ),
          ),
          actions: [
            TextButton(onPressed: busy ? null : () => Navigator.pop(ctx), child: const Text('取消')),
            FilledButton(
              onPressed: busy
                  ? null
                  : () async {
                      final q = qCtrl.text.trim();
                      final opts = optsCtrl.text.split('\n').map((s) => s.trim()).where((s) => s.isNotEmpty).toList();
                      if (q.isEmpty || opts.length < 2) {
                        setDlg(() => errMsg = '请填写投票主题并至少提供 2 个选项');
                        return;
                      }
                      setDlg(() {
                        busy = true;
                        errMsg = '';
                      });
                      try {
                        await app.groupRepo.createPoll(widget.groupId, {
                          'question': q,
                          'options': opts,
                          'multi_select': multi,
                          'anonymous': anon,
                          'expires_hours': 24,
                        });
                        if (ctx.mounted) Navigator.pop(ctx);
                        app.showToast('投票已发送到群聊');
                        await _loadAll();
                      } catch (e) {
                        if (ctx.mounted) {
                          setDlg(() {
                            busy = false;
                            errMsg = e.toString();
                          });
                        }
                      }
                    },
              child: Text(busy ? '发布中…' : '发布投票'),
            ),
          ],
        ),
      ),
    );
    qCtrl.dispose();
    optsCtrl.dispose();
  }

  Future<void> _showCreateRaffleDialog() async {
    final app = AppStateScope.of(context);
    final titleCtrl = TextEditingController();
    final prizeCtrl = TextEditingController();
    final countCtrl = TextEditingController(text: '1');
    bool busy = false;
    String errMsg = '';

    await showDialog(
      context: context,
      builder: (ctx) => StatefulBuilder(
        builder: (ctx, setDlg) => AlertDialog(
          title: const Text('发起群抽奖'),
          content: SingleChildScrollView(
            child: Column(
              mainAxisSize: MainAxisSize.min,
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                InlineBanner(text: errMsg, isError: true),
                TextField(controller: titleCtrl, decoration: const InputDecoration(labelText: '活动名称')),
                const SizedBox(height: 10),
                TextField(controller: prizeCtrl, decoration: const InputDecoration(labelText: '奖品内容')),
                const SizedBox(height: 10),
                TextField(
                  controller: countCtrl,
                  keyboardType: TextInputType.number,
                  decoration: const InputDecoration(labelText: '中奖人数（1–20）'),
                ),
              ],
            ),
          ),
          actions: [
            TextButton(onPressed: busy ? null : () => Navigator.pop(ctx), child: const Text('取消')),
            FilledButton(
              onPressed: busy
                  ? null
                  : () async {
                      final title = titleCtrl.text.trim();
                      final prize = prizeCtrl.text.trim();
                      final cnt = (int.tryParse(countCtrl.text.trim()) ?? 1).clamp(1, 20);
                      if (title.isEmpty || prize.isEmpty) {
                        setDlg(() => errMsg = '请填写活动名称与奖品内容');
                        return;
                      }
                      setDlg(() {
                        busy = true;
                        errMsg = '';
                      });
                      try {
                        await app.groupRepo.createRaffle(widget.groupId, {
                          'title': title,
                          'prize': prize,
                          'winner_count': cnt,
                        });
                        if (ctx.mounted) Navigator.pop(ctx);
                        app.showToast('群抽奖已发布');
                        await _loadAll();
                      } catch (e) {
                        if (ctx.mounted) {
                          setDlg(() {
                            busy = false;
                            errMsg = e.toString();
                          });
                        }
                      }
                    },
              child: Text(busy ? '发布中…' : '发布抽奖'),
            ),
          ],
        ),
      ),
    );
    titleCtrl.dispose();
    prizeCtrl.dispose();
    countCtrl.dispose();
  }

  Future<void> _inviteFriendsDialog() async {
    final app = AppStateScope.of(context);
    final existingIds = _members.map((m) => m.userId).toSet();
    final candidates = app.friends.where((f) => !existingIds.contains(f.userId)).toList();
    if (candidates.isEmpty) {
      app.showToast('你的所有好友都已在本群中');
      return;
    }
    await showModalBottomSheet(
      context: context,
      builder: (ctx) => SafeArea(
        child: ListView(
          shrinkWrap: true,
          children: [
            const Padding(
              padding: EdgeInsets.all(14),
              child: Text('邀请好友进群', style: TextStyle(fontSize: 16, fontWeight: FontWeight.w700)),
            ),
            ...candidates.map(
              (f) => ListTile(
                leading: AvatarWidget(name: f.displayName, url: f.avatarUrl, size: 36, seed: f.userId.toString()),
                title: Text(f.displayName),
                subtitle: Text(statusLabel(f.status)),
                trailing: FilledButton.tonal(
                  onPressed: () async {
                    try {
                      await app.groupRepo.addMember(widget.groupId, f.userId);
                      app.showToast('已邀请 ${f.displayName} 入群');
                      if (ctx.mounted) Navigator.pop(ctx);
                      await _loadAll();
                    } catch (e) {
                      app.showToast(e.toString());
                    }
                  },
                  child: const Text('邀请'),
                ),
              ),
            ),
          ],
        ),
      ),
    );
  }

  void _manageMember(GroupMemberInfo m) {
    final app = AppStateScope.of(context);
    final g = _group;
    if (g == null || !g.isAdmin || m.userId == app.user?.id) return;
    if (m.role == 'owner' || (m.role == 'admin' && !g.isOwner)) return;
    final muted = m.muteUntil > DateTime.now().millisecondsSinceEpoch ~/ 1000;

    showModalBottomSheet(
      context: context,
      builder: (ctx) => SafeArea(
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            ListTile(
              title: Text(m.displayName, style: const TextStyle(fontWeight: FontWeight.w700)),
              subtitle: Text('${roleLabel(m.role)} · ${statusLabel(m.status)}'),
            ),
            const Divider(height: 1),
            if (g.isOwner)
              ListTile(
                leading: const Icon(Icons.admin_panel_settings_outlined),
                title: Text(m.role == 'admin' ? '撤销管理员' : '设为群管理员'),
                onTap: () async {
                  Navigator.pop(ctx);
                  try {
                    await app.groupRepo.updateMember(widget.groupId, m.userId, {
                      'role': m.role == 'admin' ? 'member' : 'admin',
                    });
                    app.showToast('角色已变更');
                    await _loadAll();
                  } catch (e) {
                    app.showToast(e.toString());
                  }
                },
              ),
            ListTile(
              leading: Icon(muted ? Icons.volume_up_rounded : Icons.volume_off_rounded, color: AppTheme.warn),
              title: Text(muted ? '解除禁言' : '禁言 10 分钟'),
              onTap: () async {
                Navigator.pop(ctx);
                try {
                  await app.groupRepo.updateMember(widget.groupId, m.userId, {
                    'mute_mins': muted ? 0 : 10,
                  });
                  app.showToast(muted ? '已解除禁言' : '已禁言 10 分钟');
                  await _loadAll();
                } catch (e) {
                  app.showToast(e.toString());
                }
              },
            ),
            ListTile(
              leading: const Icon(Icons.person_remove_rounded, color: AppTheme.danger),
              title: const Text('移出群聊', style: TextStyle(color: AppTheme.danger)),
              onTap: () async {
                Navigator.pop(ctx);
                final ok = await showConfirmDialog(
                  context,
                  title: '移出群聊',
                  message: '确定将「${m.displayName}」移出本群？',
                  confirmText: '移出',
                  danger: true,
                );
                if (!ok) return;
                try {
                  await app.groupRepo.kickMember(widget.groupId, m.userId);
                  app.showToast('已移出成员');
                  await _loadAll();
                } catch (e) {
                  app.showToast(e.toString());
                }
              },
            ),
          ],
        ),
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final app = AppStateScope.of(context);
    final g = _group;

    return Scaffold(
      appBar: AppBar(
        title: Text(g?.name ?? '群聊详情'),
        bottom: TabBar(
          controller: _tabCtrl,
          isScrollable: false,
          tabs: [
            const Tab(text: '概览'),
            const Tab(text: '互动'),
            const Tab(text: '文件'),
            Tab(
              child: Badge(
                isLabelVisible: _joinReqs.isNotEmpty,
                label: Text('${_joinReqs.length}'),
                child: const Text('成员'),
              ),
            ),
            const Tab(text: '机器人'),
          ],
        ),
      ),
      body: _loading || g == null
          ? const Center(child: CircularProgressIndicator())
          : TabBarView(
              controller: _tabCtrl,
              children: [
                _buildOverviewTab(app, g),
                _buildActivitiesTab(app, g),
                _buildFilesTab(app, g),
                _buildMembersTab(app, g),
                _buildBotsTab(app, g),
              ],
            ),
    );
  }

  Widget _buildOverviewTab(AppState app, GroupInfo g) {
    return ListView(
      padding: const EdgeInsets.all(14),
      children: [
        Card(
          child: Padding(
            padding: const EdgeInsets.all(14),
            child: Row(
              children: [
                GestureDetector(
                  onTap: g.isAdmin ? _changeGroupAvatar : null,
                  child: AvatarWidget(
                    name: g.name,
                    url: g.avatarUrl,
                    size: 56,
                    seed: 'group${g.id}',
                    isGroup: true,
                  ),
                ),
                const SizedBox(width: 14),
                Expanded(
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Text(g.name, style: const TextStyle(fontSize: 17, fontWeight: FontWeight.w700)),
                      const SizedBox(height: 3),
                      Text('群号 ${g.groupNo} · ${g.memberCount} 人 · 我的身份：${roleLabel(g.myRole)}',
                          style: const TextStyle(fontSize: 12, color: Colors.grey)),
                      const SizedBox(height: 2),
                      Text(joinModeLabel(g.joinMode), style: const TextStyle(fontSize: 11.5, color: AppTheme.brand)),
                    ],
                  ),
                ),
                IconButton(
                  tooltip: '复制群号',
                  onPressed: () {
                    Clipboard.setData(ClipboardData(text: g.groupNo));
                    app.showToast('已复制群号 ${g.groupNo}');
                  },
                  icon: const Icon(Icons.copy_rounded, size: 19),
                ),
                if (g.isAdmin)
                  IconButton(
                    tooltip: '修改群名',
                    onPressed: () => _editGroupTextField(
                      title: '群名称',
                      fieldKey: 'name',
                      initialValue: g.name,
                      maxLines: 1,
                      maxLength: 40,
                    ),
                    icon: const Icon(Icons.edit_outlined, size: 20),
                  ),
              ],
            ),
          ),
        ),
        const SizedBox(height: 10),
        GroupAnnouncementsCard(
          group: g,
          announcements: _announcements,
          onReload: _loadAll,
        ),
        const SizedBox(height: 10),
        Card(
          child: ListTile(
            title: const Text('群简介', style: TextStyle(fontWeight: FontWeight.w600)),
            subtitle: Padding(
              padding: const EdgeInsets.only(top: 6),
              child: Text(g.description.isEmpty ? '暂无群简介' : g.description, style: const TextStyle(height: 1.5)),
            ),
            trailing: g.isAdmin
                ? IconButton(
                    onPressed: () => _editGroupTextField(
                      title: '群简介',
                      fieldKey: 'description',
                      initialValue: g.description,
                      maxLines: 4,
                      maxLength: 500,
                    ),
                    icon: const Icon(Icons.edit_outlined),
                  )
                : null,
          ),
        ),
        if (g.isAdmin && g.inviteCode.isNotEmpty) ...[
          const SizedBox(height: 10),
          Card(
            child: ListTile(
              leading: const Icon(Icons.confirmation_number_outlined, color: AppTheme.brand),
              title: Text('入群邀请码：${g.inviteCode}', style: const TextStyle(fontFamily: 'monospace', fontWeight: FontWeight.w600)),
              trailing: TextButton(
                onPressed: () {
                  Clipboard.setData(ClipboardData(text: g.inviteCode));
                  app.showToast('已复制入群邀请码');
                },
                child: const Text('复制'),
              ),
            ),
          ),
        ],
        if (g.isAdmin) ...[
          const SizedBox(height: 10),
          Card(
            child: Padding(
              padding: const EdgeInsets.all(14),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  const Text('加群方式设置', style: TextStyle(fontWeight: FontWeight.w600)),
                  const SizedBox(height: 8),
                  SegmentedButton<String>(
                    segments: const [
                      ButtonSegment(value: 'open', label: Text('自由加入')),
                      ButtonSegment(value: 'approval', label: Text('需审批')),
                      ButtonSegment(value: 'invite', label: Text('仅邀请码')),
                    ],
                    selected: {g.joinMode},
                    onSelectionChanged: (s) async {
                      try {
                        await app.groupRepo.updateGroup(g.id, {'join_mode': s.first});
                        app.showToast('已切换加群方式：${joinModeLabel(s.first)}');
                        await app.loadGroupDetail(g.id);
                        await _loadAll();
                      } catch (e) {
                        app.showToast(e.toString());
                      }
                    },
                  ),
                ],
              ),
            ),
          ),
          const SizedBox(height: 10),
          Card(
            child: SwitchListTile(
              title: const Text('全员禁言'),
              subtitle: const Text('开启后仅群主和管理员可发言与上传文件'),
              value: g.muteAll,
              onChanged: (v) async {
                try {
                  await app.groupRepo.updateGroup(g.id, {'mute_all': v});
                  await app.loadGroupDetail(g.id);
                  await _loadAll();
                } catch (e) {
                  app.showToast(e.toString());
                }
              },
            ),
          ),
        ],
        if (g.isOwner || _llmBots.isNotEmpty) ...[
          const SizedBox(height: 10),
          GroupLLMBotsCard(group: g, llmBots: _llmBots, onReload: _loadAll),
        ],
        if (_modules.isNotEmpty) ...[
          const SizedBox(height: 10),
          GroupModulesCard(group: g, modules: _modules, onReload: _loadAll),
        ],
        const SizedBox(height: 16),
        if (g.isOwner)
          OutlinedButton.icon(
            style: OutlinedButton.styleFrom(foregroundColor: AppTheme.danger, padding: const EdgeInsets.symmetric(vertical: 12)),
            onPressed: () async {
              final ok = await showConfirmDialog(
                context,
                title: '解散群聊',
                message: '解散后所有云端群消息与群文件将立即清除，不可恢复！确定解散「${g.name}」？',
                confirmText: '确认解散',
                danger: true,
              );
              if (!ok) return;
              try {
                await app.groupRepo.dissolveGroup(g.id);
                await app.refreshAll();
                if (mounted) {
                  Navigator.of(context).popUntil((r) => r.isFirst);
                }
              } catch (e) {
                app.showToast(e.toString());
              }
            },
            icon: const Icon(Icons.delete_forever_rounded),
            label: const Text('解散该群聊'),
          )
        else
          OutlinedButton.icon(
            style: OutlinedButton.styleFrom(foregroundColor: AppTheme.danger, padding: const EdgeInsets.symmetric(vertical: 12)),
            onPressed: () async {
              final ok = await showConfirmDialog(
                context,
                title: '退出群聊',
                message: '确定退出群聊「${g.name}」？',
                confirmText: '退出',
                danger: true,
              );
              if (!ok) return;
              try {
                await app.groupRepo.leaveGroup(g.id);
                await app.refreshAll();
                if (mounted) {
                  Navigator.of(context).popUntil((r) => r.isFirst);
                }
              } catch (e) {
                app.showToast(e.toString());
              }
            },
            icon: const Icon(Icons.exit_to_app_rounded),
            label: const Text('退出该群聊'),
          ),
      ],
    );
  }

  Widget _buildActivitiesTab(AppState app, GroupInfo g) {
    final checkedIn = _checkinData?['checked_in'] == true;
    final board = ((_checkinData?['leaderboard'] as List?) ?? const []).whereType<Map<String, dynamic>>().toList();
    final pointLogs = ((_pointsData?['logs'] as List?) ?? const []).whereType<Map<String, dynamic>>().toList();
    final myPts = _pointsData?['my_points'] is Map<String, dynamic>
        ? (_pointsData!['my_points'] as Map<String, dynamic>)
        : null;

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
                  Row(
                    children: [
                      const Icon(Icons.event_available_rounded, color: AppTheme.brand),
                      const SizedBox(width: 8),
                      const Text('每日群签到', style: TextStyle(fontSize: 15, fontWeight: FontWeight.w700)),
                      const Spacer(),
                      FilledButton(
                        onPressed: checkedIn
                            ? null
                            : () async {
                                try {
                                  await app.groupRepo.doCheckin(g.id, note: '');
                                  app.showToast('签到成功！');
                                  await _loadAll();
                                } catch (e) {
                                  app.showToast(e.toString());
                                }
                              },
                        child: Text(checkedIn ? '今日已签 ✓' : '立即签到'),
                      ),
                    ],
                  ),
                  if (myPts != null) ...[
                    const SizedBox(height: 6),
                    Text(
                      '我的群积分：${myPts['points'] ?? 0} 分 · 第 ${myPts['rank'] ?? '-'} 名（与机器人积分统一账本）',
                      style: const TextStyle(fontSize: 12, color: AppTheme.brand, fontWeight: FontWeight.w600),
                    ),
                  ],
                  if (board.isNotEmpty) ...[
                    const SizedBox(height: 10),
                    const Text('群积分排行榜', style: TextStyle(fontSize: 12, fontWeight: FontWeight.w600, color: Colors.grey)),
                    const SizedBox(height: 6),
                    ...board.take(5).toList().asMap().entries.map(
                          (e) => Padding(
                            padding: const EdgeInsets.symmetric(vertical: 3),
                            child: Row(
                              children: [
                                SizedBox(width: 22, child: Text('#${e.key + 1}', style: const TextStyle(fontWeight: FontWeight.w700, color: AppTheme.brand))),
                                Expanded(child: Text((e.value['nickname'] ?? '').toString())),
                                Text(
                                  '${e.value['points']} 分${((e.value['total_days'] as num?) ?? 0) > 0 ? ' · 签${e.value['total_days']}天' : ''}',
                                  style: const TextStyle(fontSize: 12, color: Colors.grey),
                                ),
                              ],
                            ),
                          ),
                        ),
                  ],
                ],
              ),
            ),
          ),
          if (pointLogs.isNotEmpty) ...[
            const SizedBox(height: 10),
            Card(
              child: Padding(
                padding: const EdgeInsets.all(14),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    const Text('最近积分变动流水', style: TextStyle(fontSize: 13, fontWeight: FontWeight.w700)),
                    const SizedBox(height: 8),
                    ...pointLogs.take(12).map((log) {
                      final delta = (log['delta'] as num?)?.toInt() ?? 0;
                      final source = (log['source'] ?? 'bot').toString();
                      final srcLabel = source == 'checkin' ? '签到' : (source == 'admin' ? '管理员' : '机器人');
                      final reason = (log['reason'] ?? '').toString();
                      final opName = (log['operator_name'] ?? '').toString();
                      return Padding(
                        padding: const EdgeInsets.only(bottom: 8),
                        child: Row(
                          crossAxisAlignment: CrossAxisAlignment.start,
                          children: [
                            Expanded(
                              child: Column(
                                crossAxisAlignment: CrossAxisAlignment.start,
                                children: [
                                  Text(
                                    '${log['nickname'] ?? '成员'} · [$srcLabel]',
                                    style: const TextStyle(fontSize: 12.5, fontWeight: FontWeight.w600),
                                    overflow: TextOverflow.ellipsis,
                                  ),
                                  Text(
                                    '${reason.isNotEmpty ? reason : opName} · 余额 ${log['balance_after'] ?? 0}',
                                    style: const TextStyle(fontSize: 11.5, color: Colors.grey),
                                    overflow: TextOverflow.ellipsis,
                                  ),
                                ],
                              ),
                            ),
                            const SizedBox(width: 8),
                            Text(
                              delta >= 0 ? '+$delta' : '$delta',
                              style: TextStyle(
                                fontSize: 13,
                                fontWeight: FontWeight.w700,
                                color: delta >= 0 ? AppTheme.ok : AppTheme.danger,
                              ),
                            ),
                          ],
                        ),
                      );
                    }),
                  ],
                ),
              ),
            ),
          ],
          const SizedBox(height: 10),
          Row(
            children: [
              Expanded(
                child: FilledButton.tonalIcon(
                  onPressed: _showCreatePollDialog,
                  icon: const Icon(Icons.poll_rounded, size: 18),
                  label: const Text('发起群投票'),
                ),
              ),
              const SizedBox(width: 10),
              Expanded(
                child: FilledButton.tonalIcon(
                  onPressed: _showCreateRaffleDialog,
                  icon: const Icon(Icons.card_giftcard_rounded, size: 18),
                  label: const Text('发起群抽奖'),
                ),
              ),
            ],
          ),
          const SizedBox(height: 12),
          Text('群投票（${_polls.length}）', style: const TextStyle(fontSize: 13, fontWeight: FontWeight.w700)),
          const SizedBox(height: 6),
          if (_polls.isEmpty)
            const Card(child: Padding(padding: EdgeInsets.all(14), child: Text('暂无投票', style: TextStyle(color: Colors.grey))))
          else
            ..._polls.map(
              (p) => Card(
                margin: const EdgeInsets.only(bottom: 8),
                child: ListTile(
                  title: Text((p['question'] ?? '').toString(), style: const TextStyle(fontWeight: FontWeight.w600)),
                  subtitle: Text('${p['total_voters'] ?? 0} 人参与 · ${p['closed'] == true ? '已结束' : '进行中'}'),
                ),
              ),
            ),
          const SizedBox(height: 10),
          Text('群抽奖（${_raffles.length}）', style: const TextStyle(fontSize: 13, fontWeight: FontWeight.w700)),
          const SizedBox(height: 6),
          if (_raffles.isEmpty)
            const Card(child: Padding(padding: EdgeInsets.all(14), child: Text('暂无抽奖活动', style: TextStyle(color: Colors.grey))))
          else
            ..._raffles.map(
              (r) => Card(
                margin: const EdgeInsets.only(bottom: 8),
                child: ListTile(
                  title: Text((r['title'] ?? '').toString(), style: const TextStyle(fontWeight: FontWeight.w600)),
                  subtitle: Text('奖品：${r['prize']} · 已参与 ${r['entry_count'] ?? 0} 人 · ${raffleStatusLabel(r['status']?.toString())}'),
                ),
              ),
            ),
        ],
      ),
    );
  }

  Widget _buildFilesTab(AppState app, GroupInfo g) {
    final q = _fileQuery.trim().toLowerCase();
    final filtered = _files
        .where((f) => q.isEmpty || f.filename.toLowerCase().contains(q) || f.uploaderName.toLowerCase().contains(q))
        .toList();
    final ratio = _fileQuota > 0 ? (_fileUsage / _fileQuota).clamp(0.0, 1.0) : 0.0;

    return Column(
      children: [
        Padding(
          padding: const EdgeInsets.fromLTRB(14, 12, 14, 8),
          child: Column(
            children: [
              Row(
                children: [
                  Expanded(
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        Text('已用 ${formatBytes(_fileUsage)} / ${formatBytes(_fileQuota)}（默认 ${g.fileTtlDays} 天自删）',
                            style: const TextStyle(fontSize: 11.5, color: Colors.grey)),
                        const SizedBox(height: 4),
                        LinearProgressIndicator(value: ratio, minHeight: 5, borderRadius: BorderRadius.circular(4)),
                      ],
                    ),
                  ),
                  const SizedBox(width: 10),
                  FilledButton.icon(
                    onPressed: _uploadingFile ? null : _uploadGroupFile,
                    icon: const Icon(Icons.upload_file_rounded, size: 17),
                    label: Text(_uploadingFile ? '$_uploadPct%' : '上传'),
                  ),
                ],
              ),
              const SizedBox(height: 8),
              TextField(
                onChanged: (v) => setState(() => _fileQuery = v),
                decoration: const InputDecoration(
                  hintText: '搜索群文件名或上传者…',
                  prefixIcon: Icon(Icons.search_rounded, size: 18),
                  isDense: true,
                ),
              ),
            ],
          ),
        ),
        Expanded(
          child: RefreshIndicator(
            onRefresh: _loadAll,
            child: filtered.isEmpty
                ? ListView(
                    children: const [
                      SizedBox(height: 220, child: Center(child: Text('暂无群文件', style: TextStyle(color: Colors.grey)))),
                    ],
                  )
                : ListView.separated(
                    padding: const EdgeInsets.fromLTRB(14, 4, 14, 20),
                    itemCount: filtered.length,
                    separatorBuilder: (_, _) => const SizedBox(height: 6),
                    itemBuilder: (_, i) {
                      final f = filtered[i];
                      return Card(
                        child: ListTile(
                          leading: Icon(
                            f.pinned ? Icons.push_pin_rounded : Icons.insert_drive_file_outlined,
                            color: f.pinned ? AppTheme.brand : null,
                          ),
                          title: Text(f.filename, maxLines: 1, overflow: TextOverflow.ellipsis, style: const TextStyle(fontWeight: FontWeight.w600, fontSize: 14)),
                          subtitle: Text(
                            '${formatBytes(f.sizeBytes)} · ${f.uploaderName} · ${f.pinned ? '置顶永存' : formatCountdown(f.expiresAt)}',
                            style: const TextStyle(fontSize: 11.5),
                          ),
                          trailing: Row(
                            mainAxisSize: MainAxisSize.min,
                            children: [
                              IconButton(
                                tooltip: '下载',
                                onPressed: () {
                                  final url = app.chatRepo.authFileUrl(f.url, download: true);
                                  if (url.isNotEmpty) {
                                    launchUrl(Uri.parse(url), mode: LaunchMode.externalApplication);
                                  }
                                },
                                icon: const Icon(Icons.download_rounded, size: 20),
                              ),
                              if (g.isAdmin)
                                IconButton(
                                  tooltip: f.pinned ? '取消置顶' : '置顶（不自删）',
                                  onPressed: () async {
                                    try {
                                      await app.groupRepo.pinFile(f.id, pinned: !f.pinned);
                                      await _loadAll();
                                    } catch (e) {
                                      app.showToast(e.toString());
                                    }
                                  },
                                  icon: Icon(
                                    f.pinned ? Icons.push_pin_rounded : Icons.push_pin_outlined,
                                    color: f.pinned ? AppTheme.brand : null,
                                    size: 19,
                                  ),
                                ),
                              if (g.isAdmin || f.uploaderId == app.user?.id)
                                IconButton(
                                  tooltip: '删除',
                                  onPressed: () async {
                                    final ok = await showConfirmDialog(
                                      context,
                                      title: '删除群文件',
                                      message: '确定永久删除「${f.filename}」？',
                                      confirmText: '删除',
                                      danger: true,
                                    );
                                    if (!ok) return;
                                    try {
                                      await app.groupRepo.deleteFile(f.id);
                                      app.showToast('已删除群文件');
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

  Widget _buildMembersTab(AppState app, GroupInfo g) {
    return RefreshIndicator(
      onRefresh: _loadAll,
      child: ListView(
        padding: const EdgeInsets.all(14),
        children: [
          Row(
            children: [
              Text('群成员（${_members.length}）', style: const TextStyle(fontSize: 14, fontWeight: FontWeight.w700)),
              const Spacer(),
              FilledButton.tonalIcon(
                onPressed: _inviteFriendsDialog,
                icon: const Icon(Icons.person_add_alt_1_rounded, size: 17),
                label: const Text('邀请好友'),
              ),
            ],
          ),
          if (g.isAdmin && _joinReqs.isNotEmpty) ...[
            const SizedBox(height: 10),
            Text('待审批入群申请（${_joinReqs.length}）', style: const TextStyle(fontSize: 12.5, fontWeight: FontWeight.w700, color: AppTheme.brand)),
            const SizedBox(height: 6),
            ..._joinReqs.map(
              (r) => Card(
                margin: const EdgeInsets.only(bottom: 8),
                child: ListTile(
                  leading: AvatarWidget(name: r.user.nickname, url: r.user.avatarUrl, size: 36, seed: r.userId.toString()),
                  title: Text(r.user.nickname),
                  subtitle: Text(r.reason.isEmpty ? '申请加入群聊' : r.reason),
                  trailing: Row(
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      TextButton(
                        onPressed: () async {
                          try {
                            await app.groupRepo.handleJoinRequest(g.id, r.id, accept: true);
                            await app.refreshAll();
                            await app.loadGroupDetail(g.id);
                            app.showToast('已通过入群申请');
                            await _loadAll();
                          } catch (e) {
                            app.showToast(e.toString());
                          }
                        },
                        child: const Text('通过'),
                      ),
                      TextButton(
                        onPressed: () async {
                          try {
                            await app.groupRepo.handleJoinRequest(g.id, r.id, accept: false);
                            await app.refreshAll();
                            await app.loadGroupDetail(g.id);
                            app.showToast('已拒绝入群申请');
                            await _loadAll();
                          } catch (e) {
                            app.showToast(e.toString());
                          }
                        },
                        child: const Text('拒绝', style: TextStyle(color: AppTheme.danger)),
                      ),
                    ],
                  ),
                ),
              ),
            ),
          ],
          const SizedBox(height: 10),
          Card(
            child: Column(
              children: _members.map((m) {
                final muted = m.muteUntil > DateTime.now().millisecondsSinceEpoch ~/ 1000;
                final isSelf = m.userId == app.user?.id;
                final isFriend = !isSelf && app.friends.any((f) => f.userId == m.userId);
                final canAdminManage = g.isAdmin && !isSelf && m.role != 'owner' && (g.isOwner || m.role != 'admin');
                void openMemberProfile() {
                  if (isSelf) return;
                  showUserProfileSheet(
                    context,
                    userId: m.userId,
                    initialName: m.nickname,
                    initialAvatar: m.avatarUrl,
                    groupRole: m.role,
                    groupTitle: m.title,
                    groupCardName: m.cardName,
                    onOpenDM: widget.onOpenDM != null
                        ? () {
                            Navigator.of(context).pop();
                            widget.onOpenDM!(m.userId);
                          }
                        : null,
                    onAdminManage: canAdminManage ? () => _manageMember(m) : null,
                  );
                }

                return ListTile(
                  leading: AvatarWidget(
                    name: m.displayName,
                    url: m.avatarUrl,
                    size: 38,
                    seed: m.userId.toString(),
                    status: m.status,
                    showStatus: true,
                  ),
                  title: Row(
                    children: [
                      Flexible(child: Text(m.displayName, overflow: TextOverflow.ellipsis, style: const TextStyle(fontWeight: FontWeight.w600))),
                      if (m.role != 'member') ...[
                        const SizedBox(width: 6),
                        Container(
                          padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 1),
                          decoration: BoxDecoration(
                            color: (m.role == 'owner' ? AppTheme.warn : AppTheme.brand).withValues(alpha: 0.14),
                            borderRadius: BorderRadius.circular(6),
                          ),
                          child: Text(
                            roleLabel(m.role),
                            style: TextStyle(
                              fontSize: 10.5,
                              fontWeight: FontWeight.w600,
                              color: m.role == 'owner' ? AppTheme.warn : AppTheme.brand,
                            ),
                          ),
                        ),
                      ],
                      if (muted) ...[
                        const SizedBox(width: 6),
                        const Text('[禁言中]', style: TextStyle(fontSize: 10.5, color: AppTheme.danger)),
                      ],
                    ],
                  ),
                  subtitle: Text(
                    m.title.isNotEmpty ? '${m.title} · ${statusLabel(m.status)}' : statusLabel(m.status),
                    style: const TextStyle(fontSize: 12),
                  ),
                  trailing: isSelf
                      ? null
                      : isFriend
                          ? (widget.onOpenDM != null
                              ? IconButton(
                                  tooltip: '发私信',
                                  visualDensity: VisualDensity.compact,
                                  onPressed: () {
                                    Navigator.of(context).pop();
                                    widget.onOpenDM!(m.userId);
                                  },
                                  icon: const Icon(Icons.chat_bubble_outline_rounded, size: 19, color: AppTheme.brand),
                                )
                              : null)
                          : IconButton(
                              tooltip: '添加好友',
                              visualDensity: VisualDensity.compact,
                              onPressed: () async {
                                try {
                                  await app.chatRepo.sendFriendRequest(m.userId);
                                  app.showToast('已向 ${m.displayName} 发送好友申请');
                                } catch (e) {
                                  app.showToast(e.toString());
                                }
                              },
                              icon: const Icon(Icons.person_add_alt_1_rounded, size: 19, color: AppTheme.brand),
                            ),
                  onTap: isSelf ? null : openMemberProfile,
                );
              }).toList(),
            ),
          ),
        ],
      ),
    );
  }

  Widget _buildBotsTab(AppState app, GroupInfo g) {
    return GroupBotsTab(
      group: g,
      bots: _bots,
      onReload: _loadAll,
      onQuickSendCommand: widget.onQuickSendCommand == null
          ? null
          : (cmd) {
              widget.onQuickSendCommand!(cmd);
              Navigator.pop(context);
            },
    );
  }
}
