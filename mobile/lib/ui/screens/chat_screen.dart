import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'package:audioplayers/audioplayers.dart';
import 'package:cached_network_image/cached_network_image.dart';
import 'package:file_picker/file_picker.dart';
import 'package:material_ui/material_ui.dart';
import 'package:flutter/services.dart';
import 'package:image_picker/image_picker.dart';
import 'package:path/path.dart' as p;
import 'package:path_provider/path_provider.dart';
import 'package:permission_handler/permission_handler.dart';
import 'package:record/record.dart';
import 'package:share_plus/share_plus.dart';
import 'package:url_launcher/url_launcher.dart';
import '../../core/constants.dart';
import '../../core/theme.dart';
import '../../core/utils.dart';
import '../../models/models.dart';
import '../../state/app_state.dart';
import '../widgets/avatar_widget.dart';
import '../widgets/bot_card_widget.dart';
import '../widgets/chat_activity_cards.dart';
import '../widgets/chat_game_card.dart';
import '../widgets/chat_rich_text.dart';
import '../widgets/common_widgets.dart';
import '../widgets/group_announcements_card.dart';
import '../widgets/user_profile_sheet.dart';
import '../widgets/voice_banner.dart';
import 'group_detail_screen.dart';
import 'image_gallery_screen.dart';

class ChatScreen extends StatefulWidget {
  final String targetType;
  final int targetId;
  final int? initialJumpServerId;
  final String? initialJumpClientMsgId;

  const ChatScreen({
    super.key,
    required this.targetType,
    required this.targetId,
    this.initialJumpServerId,
    this.initialJumpClientMsgId,
  });

  @override
  State<ChatScreen> createState() => _ChatScreenState();
}

class _ChatScreenState extends State<ChatScreen> {
  final _inputCtrl = TextEditingController();
  final _scrollCtrl = ScrollController();
  final _inputFocus = FocusNode();
  final _recorder = AudioRecorder();
  final _imagePicker = ImagePicker();
  final ValueNotifier<bool> _hasText = ValueNotifier<bool>(false);

  bool _voiceInputMode = false;
  bool _startingRecord = false;
  bool _recording = false;
  bool _cancelRecord = false;
  int _recordSecs = 0;
  Timer? _recordTimer;
  String? _recordingPath;

  bool _showEmoji = false;
  bool _showAttach = false;
  bool _showSearch = false;
  final _searchCtrl = TextEditingController();
  List<ChatMessage> _searchResults = [];
  Timer? _searchDebounce;
  int _searchSeq = 0;

  ChatMessage? _replyTo;
  String _highlightedKey = '';
  Timer? _highlightTimer;
  bool _didInitialJump = false;
  int _prevMsgLen = 0;
  String _lastTailKey = '';
  bool _nearBottom = true;
  bool _loadingOlder = false;
  int _pendingNewMsgs = 0;
  int _lastTypingMs = 0;
  int _lastGameMs = 0;

  String? _uploadLabel;
  int _uploadPct = 0;
  bool _uploading = false;

  // Mention '@' popup
  String? _mentionQuery;

  // Single active audio player for voice message bubbles
  final AudioPlayer _audioPlayer = AudioPlayer();
  StreamSubscription<void>? _audioCompleteSub;
  String? _playingMsgKey;
  bool _audioPlaying = false;

  String get _convKey => '${widget.targetType}:${widget.targetId}';

  @override
  void initState() {
    super.initState();
    _scrollCtrl.addListener(_onScrollChanged);
    _audioCompleteSub = _audioPlayer.onPlayerComplete.listen((_) {
      if (mounted) {
        setState(() {
          _audioPlaying = false;
          _playingMsgKey = null;
        });
      }
    });
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!mounted) return;
      final app = AppStateScope.of(context);
      final savedDraft = app.drafts['${app.localScope}:$_convKey'] ?? '';
      if (savedDraft.isNotEmpty) {
        _inputCtrl.text = savedDraft;
        _hasText.value = savedDraft.trim().isNotEmpty;
      }
    });
  }

  void _onScrollChanged() {
    if (!_scrollCtrl.hasClients) return;
    // ListView uses reverse: true, so pixels == 0.0 is always the exact bottom (latest message).
    final near = _scrollCtrl.position.pixels < 140;
    if (near != _nearBottom) {
      setState(() {
        _nearBottom = near;
        if (near) _pendingNewMsgs = 0;
      });
    }
  }

  @override
  void dispose() {
    _scrollCtrl.removeListener(_onScrollChanged);
    _recordTimer?.cancel();
    _highlightTimer?.cancel();
    _searchDebounce?.cancel();
    _audioCompleteSub?.cancel();
    if (_recording && _recordingPath != null && _recordingPath!.isNotEmpty) {
      final orphanPath = _recordingPath!;
      unawaited(File(orphanPath).delete().catchError((_) => File(orphanPath)));
    }
    _recorder.dispose();
    _audioPlayer.dispose();
    _hasText.dispose();
    _inputCtrl.dispose();
    _searchCtrl.dispose();
    _scrollCtrl.dispose();
    _inputFocus.dispose();
    super.dispose();
  }

  void _scrollToBottom({bool animated = true}) {
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!mounted || !_scrollCtrl.hasClients) return;
      if (_scrollCtrl.position.pixels <= 0.5) return;
      if (animated) {
        _scrollCtrl.animateTo(
          0.0,
          duration: const Duration(milliseconds: 220),
          curve: Curves.easeOut,
        );
      } else {
        _scrollCtrl.jumpTo(0.0);
      }
    });
  }

  void _highlightMessage(String stableKey) {
    setState(() => _highlightedKey = stableKey);
    _highlightTimer?.cancel();
    _highlightTimer = Timer(const Duration(seconds: 2), () {
      if (mounted) setState(() => _highlightedKey = '');
    });
  }

  void _jumpToMessage(List<ChatMessage> msgs, {int? serverId, String? clientMsgId}) {
    final idx = msgs.indexWhere(
      (m) =>
          (serverId != null && serverId > 0 && m.id == serverId) ||
          (clientMsgId != null && clientMsgId.isNotEmpty && m.clientMsgId == clientMsgId),
    );
    if (idx < 0) {
      AppStateScope.of(context).showToast('该条消息暂未在当前列表加载，请点击顶部「加载更早的消息」');
      return;
    }
    _highlightMessage(msgs[idx].stableKey);
    if (_scrollCtrl.hasClients && msgs.isNotEmpty) {
      final revIdx = msgs.length - 1 - idx;
      final maxExt = _scrollCtrl.position.maxScrollExtent;
      final ratio = msgs.length <= 1 ? 0.0 : revIdx / (msgs.length - 1);
      final offset = (maxExt * ratio).clamp(0.0, maxExt);
      _nearBottom = offset < 140;
      _scrollCtrl.animateTo(offset, duration: const Duration(milliseconds: 280), curve: Curves.easeOut);
    }
  }

  bool _canRecall(AppState app, ChatMessage m) {
    if (m.recalled || m.id <= 0 || m.senderKind == 'system') return false;
    final myRole = widget.targetType == 'group' ? app.activeGroup?.myRole : null;
    final isAdmin = myRole == 'owner' || myRole == 'admin';
    if (m.senderKind == 'user' && m.senderId == app.user?.id) {
      final now = DateTime.now().millisecondsSinceEpoch ~/ 1000;
      return isAdmin || (now - m.createdAt <= 120);
    }
    if (widget.targetType != 'group' || !isAdmin) return false;
    if (myRole == 'owner' || m.senderKind != 'user') return true;
    final senderMem = app.activeGroupMembers.where((gm) => gm.userId == m.senderId).firstOrNull;
    return senderMem == null || senderMem.role == 'member';
  }

  String _buildReplyMeta([Map<String, dynamic>? extra]) {
    final map = <String, dynamic>{...?extra};
    if (_replyTo != null) {
      final r = _replyTo!;
      map['reply_snippet'] = {
        'id': r.id,
        'sender_name': r.senderName.isNotEmpty ? r.senderName : '成员',
        'body': r.kind == 'text'
            ? (r.body.length > 60 ? r.body.substring(0, 60) : r.body)
            : messagePreviewText(r),
      };
    }
    return jsonEncode(map);
  }

  void _sendGame(String kind) {
    final now = DateTime.now().millisecondsSinceEpoch;
    if (now - _lastGameMs < 450) return;
    _lastGameMs = now;
    final app = AppStateScope.of(context);
    final meta = _buildReplyMeta();
    final replyId = _replyTo?.id;
    app.sendMessage(
      targetType: widget.targetType,
      targetId: widget.targetId,
      kind: kind,
      body: kind == 'dice' ? '🎲 掷骰子…' : '✊ 剪刀石头布…',
      metaJson: meta,
      replyToId: replyId,
    );
    setState(() {
      _showAttach = false;
      _showEmoji = false;
      _replyTo = null;
      _pendingNewMsgs = 0;
    });
    _scrollToBottom();
  }

  void _sendText([String? overrideText]) {
    final app = AppStateScope.of(context);
    final text = (overrideText ?? _inputCtrl.text).trim();
    if (text.isEmpty) return;
    final lower = text.toLowerCase();
    String kind = 'text';
    String body = text;
    if (lower == '/dice' || text == '/骰子' || text == '/掷骰子') {
      kind = 'dice';
      body = '🎲 掷骰子…';
    } else if (lower == '/rps' || text == '/猜拳' || text == '/剪刀石头布') {
      kind = 'rps';
      body = '✊ 剪刀石头布…';
    }
    final meta = _buildReplyMeta();
    final replyId = _replyTo?.id;
    app.sendMessage(
      targetType: widget.targetType,
      targetId: widget.targetId,
      kind: kind,
      body: body,
      metaJson: meta,
      replyToId: replyId,
    );
    if (overrideText == null) {
      _inputCtrl.clear();
      _hasText.value = false;
      app.setDraft('${app.localScope}:$_convKey', '');
    }
    setState(() {
      _replyTo = null;
      _mentionQuery = null;
      _pendingNewMsgs = 0;
    });
    _scrollToBottom();
  }

  void _onInputChanged(String v) {
    final app = AppStateScope.of(context);
    final nonEmpty = v.trim().isNotEmpty;
    if (_hasText.value != nonEmpty) {
      _hasText.value = nonEmpty;
    }
    app.setDraft('${app.localScope}:$_convKey', v);
    final now = DateTime.now().millisecondsSinceEpoch;
    if (nonEmpty && now - _lastTypingMs > 2500) {
      _lastTypingMs = now;
      app.sendTypingIndicator(widget.targetType, widget.targetId);
    }
    if (widget.targetType == 'group') {
      final m = RegExp(r'@([^\s@]{0,20})$').firstMatch(v);
      final nextQ = m?.group(1);
      if (nextQ != _mentionQuery) {
        setState(() => _mentionQuery = nextQ);
      }
    }
  }

  Future<void> _pickAndSendImages({bool fromCamera = false}) async {
    final app = AppStateScope.of(context);
    setState(() => _showAttach = false);
    List<XFile> picked = [];
    try {
      if (fromCamera) {
        final one = await _imagePicker.pickImage(source: ImageSource.camera, imageQuality: 84, maxWidth: 1920);
        if (one != null) picked = [one];
      } else {
        picked = await _imagePicker.pickMultiImage(imageQuality: 84, maxWidth: 1920);
      }
    } catch (e) {
      app.showToast('打开相册/相机失败：$e');
      return;
    }
    if (picked.isEmpty) return;
    if (picked.length > AppConstants.maxBatchImages) {
      app.showToast('单次最多发送 ${AppConstants.maxBatchImages} 张图片，已截取前 ${AppConstants.maxBatchImages} 张');
      picked = picked.take(AppConstants.maxBatchImages).toList();
    }
    await _uploadBatch(picked.map((x) => (File(x.path), x.name)).toList(), isImage: true);
  }

  Future<void> _pickAndSendFiles() async {
    final app = AppStateScope.of(context);
    setState(() => _showAttach = false);
    FilePickerResult? res;
    try {
      res = await FilePicker.platform.pickFiles(allowMultiple: true);
    } catch (e) {
      app.showToast('选择文件失败：$e');
      return;
    }
    if (res == null || res.files.isEmpty) return;
    final items = res.files
        .where((f) => f.path != null && f.path!.isNotEmpty)
        .take(AppConstants.maxBatchFiles)
        .map((f) => (File(f.path!), f.name))
        .toList();
    if (items.isEmpty) return;
    await _uploadBatch(items, isImage: false);
  }

  Future<void> _uploadBatch(List<(File, String)> items, {required bool isImage}) async {
    final app = AppStateScope.of(context);
    setState(() {
      _uploading = true;
      _uploadPct = 0;
    });
    int ok = 0;
    try {
      for (int i = 0; i < items.length; i++) {
        final (file, name) = items[i];
        final prefix = items.length > 1 ? '[${i + 1}/${items.length}] ' : '';
        if (mounted) {
          setState(() {
            _uploadLabel = '$prefix正在上传 $name';
            _uploadPct = 0;
          });
        }
        try {
          final isGroupFile = !isImage && widget.targetType == 'group';
          final rec = isGroupFile
              ? await app.groupRepo.uploadGroupFile(
                  groupId: widget.targetId,
                  file: file,
                  filename: name,
                  folder: '/',
                  onProgress: (pct) {
                    if (mounted) setState(() => _uploadPct = pct);
                  },
                )
              : await app.chatRepo.uploadChatMedia(
                  file: file,
                  filename: name,
                  targetType: widget.targetType,
                  targetId: widget.targetId,
                  onProgress: (pct) {
                    if (mounted) setState(() => _uploadPct = pct);
                  },
                );
          final meta = _buildReplyMeta({
            'file_id': rec.id,
            if (!isImage) 'url': rec.url,
            'filename': rec.filename,
            'size_bytes': rec.sizeBytes,
            'mime_type': rec.mimeType,
            'expires_at': rec.expiresAt,
          });
          app.sendMessage(
            targetType: widget.targetType,
            targetId: widget.targetId,
            kind: isImage ? 'image' : 'file',
            body: isImage ? rec.url : rec.filename,
            metaJson: meta,
            replyToId: _replyTo?.id,
          );
          if (mounted && _replyTo != null) setState(() => _replyTo = null);
          ok++;
        } catch (e) {
          app.showToast('上传 $name 失败：$e');
        }
      }
      if (ok > 0) _scrollToBottom();
    } finally {
      if (mounted) {
        setState(() {
          _uploading = false;
          _uploadLabel = null;
          _uploadPct = 0;
        });
      }
    }
  }

  Future<void> _startVoiceRecord() async {
    if (_startingRecord || _recording) return;
    _startingRecord = true;
    final app = AppStateScope.of(context);
    try {
      final status = await Permission.microphone.request();
      if (!mounted) return;
      if (!status.isGranted) {
        app.showToast('请先授予麦克风权限以录制语音消息');
        return;
      }
      final tmpDir = await getTemporaryDirectory();
      if (!mounted) return;
      final outPath = p.join(tmpDir.path, 'voice_${DateTime.now().millisecondsSinceEpoch}.m4a');
      await _recorder.start(
        const RecordConfig(encoder: AudioEncoder.aacLc, bitRate: 64000, sampleRate: 24000),
        path: outPath,
      );
      if (!mounted) {
        try {
          await _recorder.stop();
        } catch (_) {}
        try {
          await File(outPath).delete();
        } catch (_) {}
        return;
      }
      _recordingPath = outPath;
      _recordTimer?.cancel();
      setState(() {
        _recording = true;
        _cancelRecord = false;
        _recordSecs = 0;
      });
      _recordTimer = Timer.periodic(const Duration(seconds: 1), (_) {
        if (!mounted || !_recording) return;
        setState(() => _recordSecs++);
        if (_recordSecs >= 60) {
          _finishVoiceRecord();
        }
      });
    } catch (e) {
      app.showToast('启动录音失败：$e');
    } finally {
      _startingRecord = false;
    }
  }

  Future<void> _finishVoiceRecord({bool cancelled = false}) async {
    if (!_recording) return;
    final app = AppStateScope.of(context);
    _recordTimer?.cancel();
    final dur = _recordSecs;
    final shouldCancel = cancelled || _cancelRecord || dur < 1;
    final fallbackPath = _recordingPath;
    _recordingPath = null;
    if (mounted) {
      setState(() {
        _recording = false;
        _cancelRecord = false;
        _recordSecs = 0;
      });
    } else {
      _recording = false;
      _cancelRecord = false;
      _recordSecs = 0;
    }
    String? path;
    try {
      path = await _recorder.stop();
    } catch (_) {
      path = fallbackPath;
    }
    if (path == null || path.isEmpty) return;
    final file = File(path);
    if (shouldCancel) {
      if (await file.exists()) await file.delete();
      if (!cancelled && dur < 1) app.showToast('说话时间太短，已取消');
      return;
    }
    if (mounted) {
      setState(() {
        _uploading = true;
        _uploadLabel = '正在发送语音 (${dur}s)…';
        _uploadPct = 0;
      });
    }
    try {
      final rec = await app.chatRepo.uploadChatMedia(
        file: file,
        filename: 'voice_${DateTime.now().millisecondsSinceEpoch}.m4a',
        targetType: widget.targetType,
        targetId: widget.targetId,
        onProgress: (pct) {
          if (mounted) setState(() => _uploadPct = pct);
        },
      );
      app.sendMessage(
        targetType: widget.targetType,
        targetId: widget.targetId,
        kind: 'voice',
        body: rec.url,
        metaJson: _buildReplyMeta({
          'file_id': rec.id,
          'duration': dur,
          'size_bytes': rec.sizeBytes,
          'expires_at': rec.expiresAt,
        }),
        replyToId: _replyTo?.id,
      );
      if (mounted && _replyTo != null) setState(() => _replyTo = null);
      _scrollToBottom();
    } catch (e) {
      app.showToast('发送语音失败：$e');
    } finally {
      if (await file.exists()) {
        try {
          await file.delete();
        } catch (_) {}
      }
      if (mounted) {
        setState(() {
          _uploading = false;
          _uploadLabel = null;
        });
      }
    }
  }

  Future<void> _togglePlayVoice(ChatMessage m) async {
    final app = AppStateScope.of(context);
    if (_playingMsgKey == m.stableKey && _audioPlaying) {
      await _audioPlayer.stop();
      if (mounted) {
        setState(() {
          _audioPlaying = false;
          _playingMsgKey = null;
        });
      }
      return;
    }
    try {
      await _audioPlayer.stop();
      if (!mounted) return;
      final url = app.chatRepo.authFileUrl(m.body);
      if (url.isEmpty) {
        app.showToast('语音地址无效或已过期');
        return;
      }
      setState(() {
        _playingMsgKey = m.stableKey;
        _audioPlaying = true;
      });
      await _audioPlayer.play(UrlSource(url));
    } catch (_) {
      if (mounted) {
        setState(() {
          _audioPlaying = false;
          _playingMsgKey = null;
        });
      }
      app.showToast('语音可能已超过服务端 24h 留存期或无法播放');
    }
  }

  Future<void> _exportMarkdown() async {
    final app = AppStateScope.of(context);
    final title = app.activeConversation?.title ?? '聊天记录';
    final all = await app.chatRepo.getLocalConversationMessages(app.localScope, _convKey);
    final list = all.isNotEmpty ? all : app.messages;
    if (list.isEmpty) {
      app.showToast('暂无可导出的消息');
      return;
    }
    final md = formatConversationMarkdown(title, list);
    final tmpDir = await getTemporaryDirectory();
    final safe = title.replaceAll(RegExp(r'[\\/:*?"<>|]'), '_');
    final file = File(p.join(tmpDir.path, 'PrivateChat_${safe}_${localDateStr()}.md'));
    await file.writeAsString(md, flush: true);
    await Share.shareXFiles([XFile(file.path)], text: 'PrivateChat 聊天记录导出：$title');
  }

  void _runSearch(String q) {
    _searchDebounce?.cancel();
    final seq = ++_searchSeq;
    final clean = q.trim();
    if (clean.isEmpty) {
      setState(() => _searchResults = []);
      return;
    }
    final app = AppStateScope.of(context);
    _searchDebounce = Timer(const Duration(milliseconds: 180), () async {
      final local = await app.chatRepo.searchLocalConversationMessages(app.localScope, _convKey, clean);
      if (!mounted || _searchSeq != seq) return;
      final map = <String, ChatMessage>{};
      for (final m in local) {
        map[m.stableKey] = m;
      }
      final localMerged = map.values.toList()..sort((a, b) => b.createdAt.compareTo(a.createdAt));
      setState(() => _searchResults = localMerged);
      try {
        final remote = await app.chatRepo.searchRemoteMessages(
          targetType: widget.targetType,
          targetId: widget.targetId,
          query: clean,
        );
        if (!mounted || _searchSeq != seq) return;
        for (final m in remote) {
          map[m.stableKey] = m;
        }
        final merged = map.values.toList()..sort((a, b) => b.createdAt.compareTo(a.createdAt));
        setState(() => _searchResults = merged);
      } catch (_) {}
    });
  }

  void _openGallery(List<ChatMessage> msgs, String tappedUrl) {
    final app = AppStateScope.of(context);
    final gallery = msgs
        .where((m) => m.kind == 'image' && !m.recalled && m.body.isNotEmpty)
        .map((m) {
          final meta = safeParseJsonMap(m.metaJson);
          return GalleryImageItem(
            rawUrl: m.body,
            fullUrl: app.chatRepo.authFileUrl(m.body),
            filename: (meta['filename'] ?? 'image.png').toString(),
            senderName: m.senderName,
            createdAt: m.createdAt,
          );
        })
        .toList();
    if (gallery.isEmpty) return;
    final idx = gallery.indexWhere((g) => g.rawUrl == tappedUrl || g.fullUrl == tappedUrl);
    Navigator.of(context).push(
      MaterialPageRoute(
        builder: (_) => ImageGalleryScreen(items: gallery, initialIndex: idx >= 0 ? idx : 0),
      ),
    );
  }

  void _showMessageActions(ChatMessage m) {
    final app = AppStateScope.of(context);
    showModalBottomSheet(
      context: context,
      builder: (ctx) => SafeArea(
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            if (m.kind == 'text')
              ListTile(
                leading: const Icon(Icons.copy_rounded),
                title: const Text('复制文本'),
                onTap: () {
                  Navigator.pop(ctx);
                  Clipboard.setData(ClipboardData(text: m.body));
                  app.showToast('已复制文本');
                },
              ),
            if (m.id > 0)
              ListTile(
                leading: const Icon(Icons.reply_rounded),
                title: const Text('引用回复'),
                onTap: () {
                  Navigator.pop(ctx);
                  setState(() => _replyTo = m);
                  _inputFocus.requestFocus();
                },
              ),
            if (widget.targetType == 'group' &&
                m.senderKind == 'user' &&
                m.senderId != app.user?.id &&
                m.senderName.isNotEmpty)
              ListTile(
                leading: const Icon(Icons.alternate_email_rounded, color: AppTheme.brand),
                title: Text('@${m.senderName}'),
                onTap: () {
                  Navigator.pop(ctx);
                  final next = '${_inputCtrl.text}@${m.senderName} ';
                  _inputCtrl.text = next;
                  _inputCtrl.selection = TextSelection.collapsed(offset: next.length);
                  _onInputChanged(next);
                  _inputFocus.requestFocus();
                },
              ),
            if (_canRecall(app, m))
              ListTile(
                leading: const Icon(Icons.undo_rounded, color: AppTheme.warn),
                title: const Text('撤回消息'),
                onTap: () {
                  Navigator.pop(ctx);
                  app.recallMessage(m.id);
                },
              ),
            ListTile(
              leading: const Icon(Icons.delete_outline_rounded, color: AppTheme.danger),
              title: const Text('仅从本机删除', style: TextStyle(color: AppTheme.danger)),
              onTap: () {
                Navigator.pop(ctx);
                app.deleteLocalMessage(m.clientMsgId);
                app.showToast('已从本机删除');
              },
            ),
          ],
        ),
      ),
    );
  }

  Future<void> _showAnnouncementDialog(GroupInfo g) async {
    await showGroupAnnouncementsDialog(
      context,
      group: g,
      onManage: () {
        Navigator.of(context).push(
          MaterialPageRoute(
            builder: (_) => GroupDetailScreen(
              groupId: widget.targetId,
              onQuickSendCommand: (cmd) => _sendText(cmd),
              onOpenDM: _openDMFromHere,
            ),
          ),
        );
      },
    );
  }

  void _openDMFromHere(int userId) {
    if (!mounted) return;
    final app = AppStateScope.of(context);
    app.openConversation('dm', userId);
    Navigator.of(context).pushReplacement(
      MaterialPageRoute(
        builder: (_) => ChatScreen(targetType: 'dm', targetId: userId),
      ),
    );
  }

  Widget _buildRichText(String text, bool isMe, String myNick) {
    final app = AppStateScope.of(context);
    return MessageRichText(
      text: text,
      isMe: isMe,
      myNick: myNick,
      onCopyCode: () => app.showToast('已复制代码块'),
      onLinkError: () => app.showToast('无法打开该链接'),
    );
  }

  Widget _buildMessageBubble(AppState app, ChatMessage m, List<ChatMessage> allMsgs) {
    final isMe = m.senderKind == 'user' && m.senderId == app.user?.id;
    final meta = safeParseJsonMap(m.metaJson);
    final isPeerRead = widget.targetType == 'dm' &&
        isMe &&
        m.id > 0 &&
        (app.activeConversation?.peerReadId ?? 0) >= m.id;
    final highlighted = _highlightedKey.isNotEmpty && _highlightedKey == m.stableKey;

    Widget content;
    if (m.kind == 'checkin' && meta['checkin'] is Map<String, dynamic>) {
      content = ChatCheckinCard(
        key: ValueKey('checkin_${m.id}'),
        groupId: widget.targetId,
        card: meta['checkin'] as Map<String, dynamic>,
      );
    } else if (m.kind == 'poll' && meta['poll'] is Map<String, dynamic>) {
      content = ChatPollCard(
        groupId: widget.targetId,
        poll: meta['poll'] as Map<String, dynamic>,
      );
    } else if (m.kind == 'raffle' && meta['raffle'] is Map<String, dynamic>) {
      content = ChatRaffleCard(
        key: ValueKey('raffle_${(meta['raffle'] as Map<String, dynamic>)['id'] ?? m.id}'),
        groupId: widget.targetId,
        raffle: meta['raffle'] as Map<String, dynamic>,
      );
    } else if (m.kind == 'card' && meta['card'] is Map<String, dynamic>) {
      content = BotCardWidget(
        key: ValueKey('botcard_${m.id}'),
        groupId: widget.targetId,
        messageId: m.id,
        card: meta['card'] as Map<String, dynamic>,
        isGroupAdmin: app.activeGroup?.isAdmin ?? false,
        groupMembers: app.activeGroupMembers,
        onRunCommand: (cmd) => _sendText(cmd),
      );
    } else if (m.kind == 'dice' || m.kind == 'rps') {
      content = ChatGameCard(
        key: ValueKey('game_${m.stableKey}'),
        kind: m.kind,
        body: m.body,
        meta: meta,
        pending: m.id < 0 && !m.sendFailed,
        createdAt: m.createdAt,
      );
    } else if (m.kind == 'image') {
      final fullUrl = app.chatRepo.authFileUrl(m.body);
      final imgMemWidth = (220 * MediaQuery.devicePixelRatioOf(context)).round().clamp(320, 960);
      final metaExp = (meta['expires_at'] as num?)?.toInt() ?? m.expiresAt;
      final isExpired = metaExp > 0 && metaExp <= DateTime.now().millisecondsSinceEpoch ~/ 1000;
      content = GestureDetector(
        onTap: () => _openGallery(allMsgs, m.body),
        child: ClipRRect(
          borderRadius: BorderRadius.circular(12),
          child: ConstrainedBox(
            constraints: const BoxConstraints(maxWidth: 220, maxHeight: 240),
            child: CachedNetworkImage(
              imageUrl: fullUrl,
              memCacheWidth: imgMemWidth,
              fit: BoxFit.cover,
              placeholder: (_, _) => Container(
                width: 140,
                height: 120,
                color: Colors.black12,
                alignment: Alignment.center,
                child: const CircularProgressIndicator(strokeWidth: 2),
              ),
              errorWidget: (_, _, _) => Container(
                width: 210,
                padding: const EdgeInsets.all(12),
                decoration: BoxDecoration(
                  color: Theme.of(context).cardColor,
                  borderRadius: BorderRadius.circular(12),
                  border: Border.all(color: Theme.of(context).dividerColor),
                ),
                child: Row(
                  children: [
                    const Icon(Icons.image_not_supported_outlined, size: 22, color: Colors.grey),
                    const SizedBox(width: 8),
                    Expanded(
                      child: Text(
                        isExpired ? '图片已超过 24h 留存期并自动清理' : '图片加载失败，请检查网络后重试',
                        style: const TextStyle(fontSize: 11.5, color: Colors.grey),
                      ),
                    ),
                  ],
                ),
              ),
            ),
          ),
        ),
      );
    } else if (m.kind == 'voice') {
      final dur = (meta['duration'] as num?)?.toInt() ?? 0;
      final playing = _playingMsgKey == m.stableKey && _audioPlaying;
      content = InkWell(
        onTap: () => _togglePlayVoice(m),
        child: Row(
          mainAxisSize: MainAxisSize.min,
          children: [
            Icon(
              playing ? Icons.stop_circle_rounded : Icons.play_circle_fill_rounded,
              color: isMe ? Colors.white : AppTheme.brand,
              size: 26,
            ),
            const SizedBox(width: 8),
            Text(
              playing ? '正在播放… ${dur > 0 ? '$dur"' : ''}' : '语音消息 ${dur > 0 ? '$dur"' : ''}',
              style: TextStyle(color: isMe ? Colors.white : Theme.of(context).colorScheme.onSurface, fontSize: 13.5),
            ),
          ],
        ),
      );
    } else if (m.kind == 'file') {
      final fileId = (meta['file_id'] ?? '').toString().trim();
      final validFileId = RegExp(r'^[a-zA-Z0-9_-]{1,64}$').hasMatch(fileId);
      final sizeBytes = (meta['size_bytes'] as num?)?.toInt() ?? 0;
      final exp = (meta['expires_at'] as num?)?.toInt();
      final expired = exp != null && exp > 0 && exp <= DateTime.now().millisecondsSinceEpoch ~/ 1000;
      content = InkWell(
        onTap: expired || !validFileId
            ? null
            : () {
                final dl = app.chatRepo.authFileUrl('/api/files/$fileId', download: true);
                if (dl.isNotEmpty) {
                  launchUrl(Uri.parse(dl), mode: LaunchMode.externalApplication);
                }
              },
        child: SizedBox(
          width: 210,
          child: Row(
            children: [
              Icon(
                Icons.insert_drive_file_rounded,
                color: isMe ? Colors.white : AppTheme.brand,
                size: 28,
              ),
              const SizedBox(width: 8),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(
                      m.body,
                      maxLines: 2,
                      overflow: TextOverflow.ellipsis,
                      style: TextStyle(
                        fontSize: 13,
                        fontWeight: FontWeight.w600,
                        color: isMe ? Colors.white : Theme.of(context).colorScheme.onSurface,
                      ),
                    ),
                    Text(
                      expired ? '文件已超过 24h 自动清理' : (sizeBytes > 0 ? '${formatBytes(sizeBytes)} · 点击下载' : '点击下载'),
                      style: TextStyle(
                        fontSize: 11,
                        color: isMe ? Colors.white70 : Colors.grey,
                      ),
                    ),
                  ],
                ),
              ),
            ],
          ),
        ),
      );
    } else {
      content = _buildRichText(m.body, isMe, app.user?.nickname ?? '');
    }

    final isCardKind = m.kind == 'image' ||
        m.kind == 'checkin' ||
        m.kind == 'poll' ||
        m.kind == 'raffle' ||
        m.kind == 'card' ||
        m.kind == 'dice' ||
        m.kind == 'rps';
    final replySnippet = meta['reply_snippet'] as Map<String, dynamic>?;

    return AnimatedContainer(
      duration: const Duration(milliseconds: 280),
      margin: const EdgeInsets.symmetric(vertical: 4),
      padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 3),
      decoration: BoxDecoration(
        color: highlighted ? AppTheme.brand.withValues(alpha: 0.16) : Colors.transparent,
        borderRadius: BorderRadius.circular(12),
      ),
      child: Row(
        mainAxisAlignment: isMe ? MainAxisAlignment.end : MainAxisAlignment.start,
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          if (!isMe) ...[
            GestureDetector(
              onTap: (m.senderKind != 'bot' && m.senderId > 0)
                  ? () {
                      final gm = widget.targetType == 'group'
                          ? app.activeGroupMembers.where((x) => x.userId == m.senderId).firstOrNull
                          : null;
                      showUserProfileSheet(
                        context,
                        userId: m.senderId,
                        initialName: m.senderName.isNotEmpty ? m.senderName : (app.activeConversation?.title ?? '用户'),
                        initialAvatar: m.senderAvatar.isNotEmpty
                            ? m.senderAvatar
                            : (widget.targetType == 'dm' ? (app.activeConversation?.avatarUrl ?? '') : ''),
                        groupRole: gm?.role,
                        groupTitle: gm?.title.isNotEmpty == true ? gm!.title : m.senderTitle,
                        groupCardName: gm?.cardName,
                        onOpenDM: widget.targetType == 'dm' ? null : () => _openDMFromHere(m.senderId),
                        onMention: widget.targetType == 'group'
                            ? (displayName) {
                                final next = '${_inputCtrl.text}${_inputCtrl.text.isNotEmpty && !_inputCtrl.text.endsWith(' ') ? ' ' : ''}@$displayName ';
                                _inputCtrl.text = next;
                                _inputCtrl.selection = TextSelection.collapsed(offset: next.length);
                                _onInputChanged(next);
                                _inputFocus.requestFocus();
                              }
                            : null,
                      );
                    }
                  : null,
              child: AvatarWidget(
                name: m.senderName.isNotEmpty ? m.senderName : '成员',
                url: m.senderAvatar,
                size: 36,
                seed: m.senderKind == 'bot' ? 'bot' : m.senderId.toString(),
                isBot: m.senderKind == 'bot',
              ),
            ),
            const SizedBox(width: 8),
          ],
          Flexible(
            child: Column(
              crossAxisAlignment: isMe ? CrossAxisAlignment.end : CrossAxisAlignment.start,
              children: [
                if (!isMe || isPeerRead)
                  Padding(
                    padding: const EdgeInsets.only(bottom: 3),
                    child: Row(
                      mainAxisSize: MainAxisSize.min,
                      children: [
                        if (!isMe)
                          Text(
                            m.senderName,
                            style: TextStyle(
                              fontSize: 11.5,
                              fontWeight: FontWeight.w600,
                              color: Theme.of(context).colorScheme.onSurfaceVariant,
                            ),
                          ),
                        if (!isMe && m.senderTitle.isNotEmpty) ...[
                          const SizedBox(width: 5),
                          Container(
                            padding: const EdgeInsets.symmetric(horizontal: 5, vertical: 1),
                            decoration: BoxDecoration(
                              color: (m.senderKind == 'bot' ? AppTheme.brand : AppTheme.warn).withValues(alpha: 0.14),
                              borderRadius: BorderRadius.circular(4),
                            ),
                            child: Text(
                              m.senderTitle,
                              style: TextStyle(
                                fontSize: 10,
                                color: m.senderKind == 'bot' ? AppTheme.brand : AppTheme.warn,
                                fontWeight: FontWeight.w600,
                              ),
                            ),
                          ),
                        ],
                        if (isPeerRead)
                          const Row(
                            mainAxisSize: MainAxisSize.min,
                            children: [
                              Icon(Icons.done_all_rounded, size: 13, color: AppTheme.brand),
                              SizedBox(width: 2),
                              Text('已读', style: TextStyle(fontSize: 10.5, color: AppTheme.brand)),
                            ],
                          ),
                      ],
                    ),
                  ),
                Row(
                  mainAxisSize: MainAxisSize.min,
                  crossAxisAlignment: CrossAxisAlignment.end,
                  children: [
                    if (isMe && m.sendFailed)
                      IconButton(
                        visualDensity: VisualDensity.compact,
                        tooltip: m.sendError ?? '点击重发',
                        onPressed: () {
                          app.sendMessage(
                            targetType: m.targetType,
                            targetId: m.targetId,
                            kind: m.kind,
                            body: m.body,
                            metaJson: m.metaJson,
                            replyToId: m.replyToId,
                            retryClientMsgId: m.clientMsgId,
                          );
                        },
                        icon: const Icon(Icons.error_rounded, color: AppTheme.danger, size: 20),
                      )
                    else if (isMe && m.id < 0)
                      const Padding(
                        padding: EdgeInsets.only(right: 6, bottom: 8),
                        child: SizedBox(
                          width: 14,
                          height: 14,
                          child: CircularProgressIndicator(strokeWidth: 1.8),
                        ),
                      ),
                    Flexible(
                      child: GestureDetector(
                        onLongPress: () => _showMessageActions(m),
                        child: Container(
                          padding: isCardKind
                              ? EdgeInsets.zero
                              : const EdgeInsets.symmetric(horizontal: 13, vertical: 9),
                          decoration: isCardKind
                              ? null
                              : BoxDecoration(
                                  color: isMe ? AppTheme.brand : Theme.of(context).cardColor,
                                  borderRadius: BorderRadius.only(
                                    topLeft: Radius.circular(isMe ? 16 : 4),
                                    topRight: Radius.circular(isMe ? 4 : 16),
                                    bottomLeft: const Radius.circular(16),
                                    bottomRight: const Radius.circular(16),
                                  ),
                                  border: isMe ? null : Border.all(color: Theme.of(context).dividerColor),
                                ),
                          child: Column(
                            crossAxisAlignment: CrossAxisAlignment.start,
                            children: [
                              if (replySnippet != null && !isCardKind)
                                GestureDetector(
                                  onTap: () => _jumpToMessage(
                                    allMsgs,
                                    serverId: (replySnippet['id'] as num?)?.toInt(),
                                  ),
                                  child: Container(
                                    margin: const EdgeInsets.only(bottom: 6),
                                    padding: const EdgeInsets.only(left: 8),
                                    decoration: BoxDecoration(
                                      border: Border(
                                        left: BorderSide(
                                          color: isMe ? Colors.white60 : AppTheme.brand,
                                          width: 2,
                                        ),
                                      ),
                                    ),
                                    child: Text(
                                      '${replySnippet['sender_name']}: ${replySnippet['body']}',
                                      maxLines: 2,
                                      overflow: TextOverflow.ellipsis,
                                      style: TextStyle(
                                        fontSize: 11.5,
                                        color: isMe ? Colors.white70 : Colors.grey,
                                      ),
                                    ),
                                  ),
                                ),
                              content,
                            ],
                          ),
                        ),
                      ),
                    ),
                  ],
                ),
              ],
            ),
          ),
          if (isMe) ...[
            const SizedBox(width: 8),
            AvatarWidget(
              name: app.user?.nickname ?? '我',
              url: app.user?.avatarUrl ?? '',
              size: 36,
              seed: (app.user?.id ?? 0).toString(),
            ),
          ],
        ],
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final app = AppStateScope.of(context);
    final conv = app.activeConversation;
    final grp = app.activeGroup;
    final msgs = app.messages;
    final roomId = app.activeRoomId ?? '';
    final inThisVoice = app.voice.roomId == roomId && roomId.isNotEmpty;
    final peers = app.voiceRooms[roomId] ?? const [];

    final curTailKey = msgs.isNotEmpty ? msgs.last.stableKey : '';
    if (msgs.length != _prevMsgLen || curTailKey != _lastTailKey) {
      final wasEmpty = _prevMsgLen == 0;
      final addedCount = msgs.length - _prevMsgLen;
      final isNewTail = curTailKey != _lastTailKey && curTailKey.isNotEmpty;
      final tailIsMe = msgs.isNotEmpty && msgs.last.senderKind == 'user' && msgs.last.senderId == app.user?.id;
      _prevMsgLen = msgs.length;
      _lastTailKey = curTailKey;

      if (!_didInitialJump &&
          msgs.isNotEmpty &&
          (widget.initialJumpServerId != null || widget.initialJumpClientMsgId != null)) {
        final hasTarget = msgs.any(
          (m) =>
              (widget.initialJumpServerId != null && widget.initialJumpServerId! > 0 && m.id == widget.initialJumpServerId) ||
              (widget.initialJumpClientMsgId != null &&
                  widget.initialJumpClientMsgId!.isNotEmpty &&
                  m.clientMsgId == widget.initialJumpClientMsgId),
        );
        if (hasTarget) {
          _didInitialJump = true;
          WidgetsBinding.instance.addPostFrameCallback((_) {
            if (mounted) {
              _jumpToMessage(
                msgs,
                serverId: widget.initialJumpServerId,
                clientMsgId: widget.initialJumpClientMsgId,
              );
            }
          });
        }
      } else if (_loadingOlder) {
        // 加载历史消息时：reverse: true 天然锚定在当前阅读位置，无需干预滚动
      } else if (wasEmpty || tailIsMe || _nearBottom) {
        _scrollToBottom(animated: !wasEmpty);
      } else if (isNewTail && addedCount > 0) {
        WidgetsBinding.instance.addPostFrameCallback((_) {
          if (mounted && !_nearBottom) {
            setState(() => _pendingNewMsgs += addedCount);
          }
        });
      }
    }

    // Compute first unread message key when entering with unread messages
    String firstUnreadKey = '';
    if (app.openUnreadCount > 0 && msgs.isNotEmpty) {
      final incoming = msgs
          .where((m) => !m.recalled && m.kind != 'system' && !(m.senderKind == 'user' && m.senderId == app.user?.id))
          .toList();
      if (incoming.isNotEmpty) {
        final idx = (incoming.length - app.openUnreadCount).clamp(0, incoming.length - 1);
        firstUnreadKey = incoming[idx].stableKey;
      }
    }

    final mentionCandidates = _mentionQuery != null && widget.targetType == 'group'
        ? app.activeGroupMembers
            .where((gm) =>
                gm.userId != app.user?.id &&
                gm.displayName.toLowerCase().contains(_mentionQuery!.toLowerCase()))
            .take(8)
            .toList()
        : <GroupMemberInfo>[];

    return PopScope(
      canPop: !(_showEmoji || _showAttach),
      onPopInvokedWithResult: (didPop, _) {
        if (didPop) {
          app.closeConversation();
        } else if (_showEmoji || _showAttach) {
          setState(() {
            _showEmoji = false;
            _showAttach = false;
          });
        }
      },
      child: Scaffold(
        appBar: AppBar(
          titleSpacing: 0,
          title: GestureDetector(
            onTap: widget.targetType == 'dm'
                ? () => showUserProfileSheet(
                      context,
                      userId: widget.targetId,
                      initialName: conv?.title ?? '好友',
                      initialAvatar: conv?.avatarUrl ?? '',
                    )
                : null,
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(
                  conv?.title ?? (widget.targetType == 'group' ? '群聊' : '私聊'),
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: const TextStyle(fontSize: 16, fontWeight: FontWeight.w700),
                ),
                ValueListenableBuilder<Map<String, String>>(
                  valueListenable: app.typingNotifier,
                  builder: (_, typingMap, _) {
                    final typing = typingMap[_convKey] ?? '';
                    return Text(
                      typing.isNotEmpty
                          ? typing
                          : widget.targetType == 'group'
                              ? '${grp?.memberCount ?? conv?.memberCount ?? 0} 人 · 群号 ${grp?.groupNo ?? conv?.groupNo ?? ''}'
                              : statusLabel(conv?.status),
                      style: TextStyle(
                        fontSize: 11,
                        color: typing.isNotEmpty ? AppTheme.brand : Theme.of(context).colorScheme.onSurfaceVariant,
                      ),
                    );
                  },
                ),
              ],
            ),
          ),
          actions: [
            IconButton(
              tooltip: '搜索聊天记录',
              onPressed: () => setState(() {
                _showSearch = !_showSearch;
                if (!_showSearch) {
                  _searchCtrl.clear();
                  _searchResults = [];
                }
              }),
              icon: const Icon(Icons.search_rounded),
            ),
            IconButton(
              tooltip: inThisVoice ? '挂断语音' : (peers.isNotEmpty ? '接听/加入语音频道' : '发起语音'),
              onPressed: () {
                if (inThisVoice) {
                  app.voice.leave();
                } else if (roomId.isNotEmpty && app.user != null) {
                  app.voice.join(
                    roomId: roomId,
                    roomTitle: conv?.title ?? '语音频道',
                    currentUserId: app.user!.id,
                  );
                }
              },
              icon: Badge(
                isLabelVisible: peers.isNotEmpty,
                label: Text('${peers.length}'),
                child: Icon(
                  inThisVoice ? Icons.call_end_rounded : Icons.call_rounded,
                  color: inThisVoice ? AppTheme.danger : (peers.isNotEmpty ? AppTheme.ok : null),
                ),
              ),
            ),
            if (widget.targetType == 'group')
              IconButton(
                tooltip: (grp?.pendingRequestsCount ?? 0) > 0
                    ? '群详情（有 ${grp!.pendingRequestsCount} 条待审批入群申请）'
                    : '群详情与互动管理',
                onPressed: () {
                  Navigator.of(context).push(
                    MaterialPageRoute(
                      builder: (_) => GroupDetailScreen(
                        groupId: widget.targetId,
                        initialTab: (grp?.pendingRequestsCount ?? 0) > 0 ? 3 : 0,
                        onQuickSendCommand: (cmd) => _sendText(cmd),
                        onOpenDM: _openDMFromHere,
                      ),
                    ),
                  );
                },
                icon: Badge(
                  isLabelVisible: (grp?.pendingRequestsCount ?? 0) > 0,
                  label: Text('${grp?.pendingRequestsCount ?? 0}'),
                  child: const Icon(Icons.more_vert_rounded),
                ),
              )
            else
              IconButton(
                tooltip: '导出聊天记录 Markdown',
                onPressed: _exportMarkdown,
                icon: const Icon(Icons.ios_share_rounded),
              ),
          ],
        ),
        body: Column(
          children: [
            const VoiceBanner(),
            if (_showSearch)
              Container(
                padding: const EdgeInsets.fromLTRB(12, 8, 12, 8),
                decoration: BoxDecoration(
                  color: Theme.of(context).cardColor,
                  border: Border(bottom: BorderSide(color: Theme.of(context).dividerColor)),
                ),
                child: Column(
                  children: [
                    TextField(
                      controller: _searchCtrl,
                      autofocus: true,
                      onChanged: _runSearch,
                      decoration: const InputDecoration(
                        hintText: '搜索本机历史 + 服务端近 24h 消息…',
                        prefixIcon: Icon(Icons.search_rounded, size: 18),
                        isDense: true,
                      ),
                    ),
                    if (_searchCtrl.text.trim().isNotEmpty)
                      ConstrainedBox(
                        constraints: const BoxConstraints(maxHeight: 160),
                        child: _searchResults.isEmpty
                            ? const Padding(
                                padding: EdgeInsets.all(10),
                                child: Text('未找到匹配消息', style: TextStyle(fontSize: 12, color: Colors.grey)),
                              )
                            : ListView.builder(
                                shrinkWrap: true,
                                itemCount: _searchResults.length,
                                itemBuilder: (_, i) {
                                  final r = _searchResults[i];
                                  return ListTile(
                                    dense: true,
                                    contentPadding: const EdgeInsets.symmetric(horizontal: 4),
                                    title: Text('${r.senderName} · ${formatTime(r.createdAt)}', style: const TextStyle(fontSize: 11.5)),
                                    subtitle: HighlightText(text: r.body, query: _searchCtrl.text, maxLines: 1, style: const TextStyle(fontSize: 13)),
                                    onTap: () {
                                      setState(() => _showSearch = false);
                                      _jumpToMessage(msgs, serverId: r.id, clientMsgId: r.clientMsgId);
                                    },
                                  );
                                },
                              ),
                      ),
                  ],
                ),
              ),
            if (widget.targetType == 'group' &&
                grp != null &&
                (grp.announcement.trim().isNotEmpty || grp.announcementCount > 0))
              InkWell(
                onTap: () => _showAnnouncementDialog(grp),
                child: Container(
                  width: double.infinity,
                  padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 8),
                  decoration: BoxDecoration(
                    color: AppTheme.brand.withValues(alpha: 0.1),
                    border: Border(bottom: BorderSide(color: Theme.of(context).dividerColor)),
                  ),
                  child: Row(
                    children: [
                      const Icon(Icons.campaign_rounded, size: 17, color: AppTheme.brand),
                      const SizedBox(width: 6),
                      Text(
                        grp.announcementCount > 1 ? '群公告(${grp.announcementCount})' : '群公告',
                        style: const TextStyle(fontSize: 12, fontWeight: FontWeight.w700, color: AppTheme.brand),
                      ),
                      const SizedBox(width: 8),
                      Expanded(
                        child: Text(
                          grp.announcement.isNotEmpty ? grp.announcement : '查看全部群公告',
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          style: const TextStyle(fontSize: 12.5),
                        ),
                      ),
                      const Icon(Icons.chevron_right_rounded, size: 16, color: AppTheme.brand),
                    ],
                  ),
                ),
              ),
            if (_uploading && _uploadLabel != null)
              Container(
                padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 6),
                color: AppTheme.brand.withValues(alpha: 0.1),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text('$_uploadLabel ($_uploadPct%)', style: const TextStyle(fontSize: 11.5, color: AppTheme.brand)),
                    const SizedBox(height: 4),
                    LinearProgressIndicator(value: _uploadPct / 100.0, minHeight: 4),
                  ],
                ),
              ),
            Expanded(
              child: Stack(
                children: [
                  SizedBox.expand(
                    child: GestureDetector(
                      behavior: HitTestBehavior.translucent,
                      onTap: () {
                        FocusScope.of(context).unfocus();
                        if (_showEmoji || _showAttach) {
                          setState(() {
                            _showEmoji = false;
                            _showAttach = false;
                          });
                        }
                      },
                      child: msgs.isEmpty
                          ? Center(
                              child: Padding(
                                padding: const EdgeInsets.all(24),
                                child: Text(
                                  widget.targetType == 'group'
                                      ? '暂无消息 · 发条消息打个招呼吧'
                                      : '暂无消息 · 打个招呼吧（云端消息 24h 自删，本机自动留存）',
                                  textAlign: TextAlign.center,
                                  style: const TextStyle(fontSize: 12.5, color: Colors.grey),
                                ),
                              ),
                            )
                          : Align(
                              alignment: Alignment.topCenter,
                              child: ListView.builder(
                                controller: _scrollCtrl,
                                reverse: true,
                                // Fewer than ~1 screen of messages stays neatly top-aligned while preserving
                                // reverse:true bottom-anchoring on longer histories with zero O(N) overhead.
                                shrinkWrap: msgs.length <= 24 && !app.hasMoreMessages,
                                keyboardDismissBehavior: ScrollViewKeyboardDismissBehavior.onDrag,
                                scrollCacheExtent: const ScrollCacheExtent.pixels(500),
                                padding: const EdgeInsets.fromLTRB(10, 10, 10, 14),
                                itemCount: msgs.length + (app.hasMoreMessages ? 1 : 0),
                                itemBuilder: (_, rawIdx) {
                              if (app.hasMoreMessages && rawIdx == msgs.length) {
                                return Center(
                                  child: TextButton(
                                    onPressed: _loadingOlder
                                        ? null
                                        : () async {
                                            if (msgs.isEmpty) return;
                                            setState(() => _loadingOlder = true);
                                            try {
                                              await app.loadMessages(
                                                widget.targetType,
                                                widget.targetId,
                                                beforeId: msgs.first.id > 0 ? msgs.first.id : 0,
                                                beforeCreatedAt: msgs.first.createdAt,
                                              );
                                            } finally {
                                              if (mounted) {
                                                setState(() => _loadingOlder = false);
                                              }
                                            }
                                          },
                                    child: Text(_loadingOlder ? '正在加载…' : '加载更早的消息'),
                                  ),
                                );
                              }
                              final idx = msgs.length - 1 - rawIdx;
                              final m = msgs[idx];
                              final prev = idx > 0 ? msgs[idx - 1] : null;
                              final showTime = prev == null || (m.createdAt - prev.createdAt) > 300;
                              final showUnread = firstUnreadKey.isNotEmpty && firstUnreadKey == m.stableKey;

                        return RepaintBoundary(
                          key: ValueKey('msg_${m.stableKey}'),
                          child: Column(
                            children: [
                              if (showTime)
                                Padding(
                                  padding: const EdgeInsets.symmetric(vertical: 8),
                                  child: Text(
                                    formatTime(m.createdAt),
                                    style: const TextStyle(fontSize: 11, color: Colors.grey),
                                  ),
                                ),
                              if (showUnread)
                                Padding(
                                  padding: const EdgeInsets.symmetric(vertical: 8, horizontal: 12),
                                  child: Row(
                                    children: [
                                      Expanded(child: Divider(color: AppTheme.brand.withValues(alpha: 0.4))),
                                      Padding(
                                        padding: const EdgeInsets.symmetric(horizontal: 10),
                                        child: Text(
                                          '以下为新消息（${app.openUnreadCount} 条未读）',
                                          style: const TextStyle(fontSize: 11, fontWeight: FontWeight.w600, color: AppTheme.brand),
                                        ),
                                      ),
                                      Expanded(child: Divider(color: AppTheme.brand.withValues(alpha: 0.4))),
                                    ],
                                  ),
                                ),
                              if (m.kind == 'system')
                                Padding(
                                  padding: const EdgeInsets.symmetric(vertical: 5),
                                  child: Container(
                                    padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 5),
                                    decoration: BoxDecoration(
                                      color: Theme.of(context).colorScheme.surfaceContainerHighest.withValues(alpha: 0.7),
                                      borderRadius: BorderRadius.circular(14),
                                    ),
                                    child: Text(
                                      m.body,
                                      textAlign: TextAlign.center,
                                      style: const TextStyle(fontSize: 11.5, color: Colors.grey),
                                    ),
                                  ),
                                )
                              else if (m.recalled)
                                Padding(
                                  padding: const EdgeInsets.symmetric(vertical: 5),
                                  child: Text(
                                    '${m.senderName.isNotEmpty ? m.senderName : '成员'} 撤回了一条消息',
                                    style: const TextStyle(fontSize: 11.5, color: Colors.grey),
                                  ),
                                )
                              else
                                _buildMessageBubble(app, m, msgs),
                            ],
                          ),
                        );
                      },
                    ),
                            ),
                    ),
                  ),
                  if (!_nearBottom)
                    Positioned(
                      right: 12,
                      bottom: 10,
                      child: Material(
                        elevation: 2,
                        borderRadius: BorderRadius.circular(20),
                        color: _pendingNewMsgs > 0 ? AppTheme.brand : Theme.of(context).cardColor,
                        child: InkWell(
                          borderRadius: BorderRadius.circular(20),
                          onTap: () {
                            setState(() => _pendingNewMsgs = 0);
                            _scrollToBottom();
                          },
                          child: Padding(
                            padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 7),
                            child: Row(
                              mainAxisSize: MainAxisSize.min,
                              children: [
                                Icon(
                                  Icons.arrow_downward_rounded,
                                  size: 16,
                                  color: _pendingNewMsgs > 0 ? Colors.white : AppTheme.brand,
                                ),
                                if (_pendingNewMsgs > 0) ...[
                                  const SizedBox(width: 4),
                                  Text(
                                    '$_pendingNewMsgs 条新消息',
                                    style: const TextStyle(color: Colors.white, fontSize: 12, fontWeight: FontWeight.w600),
                                  ),
                                ],
                              ],
                            ),
                          ),
                        ),
                      ),
                    ),
                ],
              ),
            ),
            if (mentionCandidates.isNotEmpty)
              Container(
                constraints: const BoxConstraints(maxHeight: 150),
                decoration: BoxDecoration(
                  color: Theme.of(context).cardColor,
                  border: Border(top: BorderSide(color: Theme.of(context).dividerColor)),
                ),
                child: ListView.builder(
                  shrinkWrap: true,
                  itemCount: mentionCandidates.length,
                  itemBuilder: (_, i) {
                    final gm = mentionCandidates[i];
                    return ListTile(
                      dense: true,
                      leading: AvatarWidget(name: gm.displayName, url: gm.avatarUrl, size: 28, seed: gm.userId.toString()),
                      title: Text(gm.displayName, style: const TextStyle(fontSize: 13)),
                      subtitle: Text(
                        gm.title.isNotEmpty ? gm.title : roleLabel(gm.role),
                        style: const TextStyle(fontSize: 11),
                      ),
                      onTap: () {
                        final next = _inputCtrl.text.replaceFirst(RegExp(r'@[^\s@]{0,20}$'), '@${gm.displayName} ');
                        _inputCtrl.text = next;
                        _inputCtrl.selection = TextSelection.collapsed(offset: next.length);
                        setState(() => _mentionQuery = null);
                      },
                    );
                  },
                ),
              ),
            if (_replyTo != null)
              Container(
                padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 6),
                color: Theme.of(context).cardColor,
                child: Row(
                  children: [
                    const Icon(Icons.reply_rounded, size: 15, color: AppTheme.brand),
                    const SizedBox(width: 6),
                    Expanded(
                      child: Text(
                        '回复 ${_replyTo!.senderName}：${messagePreviewText(_replyTo)}',
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: const TextStyle(fontSize: 12),
                      ),
                    ),
                    IconButton(
                      visualDensity: VisualDensity.compact,
                      onPressed: () => setState(() => _replyTo = null),
                      icon: const Icon(Icons.close_rounded, size: 16),
                    ),
                  ],
                ),
              ),
            // Composer bar
            Container(
              decoration: BoxDecoration(
                color: Theme.of(context).cardColor,
                border: Border(top: BorderSide(color: Theme.of(context).dividerColor)),
              ),
              child: SafeArea(
                top: false,
                child: Column(
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    Padding(
                      padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 6),
                      child: Row(
                        crossAxisAlignment: CrossAxisAlignment.end,
                        children: [
                          IconButton(
                            onPressed: () {
                              setState(() {
                                _voiceInputMode = !_voiceInputMode;
                                _showEmoji = false;
                                _showAttach = false;
                              });
                            },
                            icon: Icon(_voiceInputMode ? Icons.keyboard_rounded : Icons.mic_none_rounded),
                          ),
                          Expanded(
                            child: _voiceInputMode
                                ? GestureDetector(
                                    onLongPressStart: (_) => _startVoiceRecord(),
                                    onLongPressMoveUpdate: (d) {
                                      final cancel = d.localOffsetFromOrigin.dy < -60;
                                      if (cancel != _cancelRecord) setState(() => _cancelRecord = cancel);
                                    },
                                    onLongPressEnd: (_) => _finishVoiceRecord(cancelled: _cancelRecord),
                                    onLongPressCancel: () => _finishVoiceRecord(cancelled: true),
                                    child: Container(
                                      height: 42,
                                      alignment: Alignment.center,
                                      decoration: BoxDecoration(
                                        color: _recording
                                            ? (_cancelRecord ? AppTheme.danger : AppTheme.brand)
                                            : Theme.of(context).colorScheme.surfaceContainerHighest,
                                        borderRadius: BorderRadius.circular(12),
                                      ),
                                      child: Text(
                                        _recording
                                            ? (_cancelRecord ? '松开手指 取消发送' : '录音中 ${_recordSecs}s · 上滑取消')
                                            : '按住 说话',
                                        style: TextStyle(
                                          fontWeight: FontWeight.w600,
                                          color: _recording ? Colors.white : Theme.of(context).colorScheme.onSurface,
                                        ),
                                      ),
                                    ),
                                  )
                                : TextField(
                                    controller: _inputCtrl,
                                    focusNode: _inputFocus,
                                    minLines: 1,
                                    maxLines: 5,
                                    onTap: () {
                                      if (_showEmoji || _showAttach) {
                                        setState(() {
                                          _showEmoji = false;
                                          _showAttach = false;
                                        });
                                      }
                                    },
                                    onChanged: _onInputChanged,
                                    decoration: InputDecoration(
                                      hintText: widget.targetType == 'group' ? '输入消息，@提醒成员或 /help…' : '输入消息…',
                                      isDense: true,
                                    ),
                                  ),
                          ),
                          IconButton(
                            onPressed: () {
                              FocusScope.of(context).unfocus();
                              setState(() {
                                _showEmoji = !_showEmoji;
                                _showAttach = false;
                                _voiceInputMode = false;
                              });
                            },
                            icon: const Icon(Icons.emoji_emotions_outlined),
                          ),
                          ValueListenableBuilder<bool>(
                            valueListenable: _hasText,
                            builder: (_, hasText, _) {
                              if (hasText && !_voiceInputMode) {
                                return Padding(
                                  padding: const EdgeInsets.only(right: 4, bottom: 2),
                                  child: FilledButton(
                                    style: FilledButton.styleFrom(
                                      padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 10),
                                      minimumSize: Size.zero,
                                    ),
                                    onPressed: () => _sendText(),
                                    child: const Text('发送', style: TextStyle(fontSize: 13)),
                                  ),
                                );
                              }
                              return IconButton(
                                onPressed: () {
                                  FocusScope.of(context).unfocus();
                                  setState(() {
                                    _showAttach = !_showAttach;
                                    _showEmoji = false;
                                  });
                                },
                                icon: const Icon(Icons.add_circle_outline_rounded),
                              );
                            },
                          ),
                        ],
                      ),
                    ),
                    if (_showEmoji)
                      SizedBox(
                        height: 200,
                        child: GridView.builder(
                          padding: const EdgeInsets.all(10),
                          gridDelegate: const SliverGridDelegateWithFixedCrossAxisCount(
                            crossAxisCount: 8,
                            mainAxisSpacing: 6,
                            crossAxisSpacing: 6,
                          ),
                          itemCount: quickEmojis.length,
                          itemBuilder: (_, i) => InkWell(
                            borderRadius: BorderRadius.circular(8),
                            onTap: () {
                              final next = '${_inputCtrl.text}${quickEmojis[i]}';
                              _inputCtrl.text = next;
                              _inputCtrl.selection = TextSelection.collapsed(offset: next.length);
                              _onInputChanged(next);
                              setState(() {});
                            },
                            child: Center(child: Text(quickEmojis[i], style: const TextStyle(fontSize: 22))),
                          ),
                        ),
                      ),
                    if (_showAttach)
                      Padding(
                        padding: const EdgeInsets.fromLTRB(16, 8, 16, 16),
                        child: Wrap(
                          spacing: 22,
                          runSpacing: 14,
                          children: [
                            ChatAttachAction(
                              icon: Icons.photo_library_rounded,
                              label: '相册多图',
                              onTap: () => _pickAndSendImages(fromCamera: false),
                            ),
                            ChatAttachAction(
                              icon: Icons.camera_alt_rounded,
                              label: '拍摄照片',
                              onTap: () => _pickAndSendImages(fromCamera: true),
                            ),
                            ChatAttachAction(
                              icon: Icons.attach_file_rounded,
                              label: '发送文件',
                              onTap: _pickAndSendFiles,
                            ),
                            ChatAttachAction(
                              icon: Icons.casino_rounded,
                              label: '掷骰子',
                              onTap: () => _sendGame('dice'),
                            ),
                            ChatAttachAction(
                              icon: Icons.front_hand_rounded,
                              label: '剪刀石头布',
                              onTap: () => _sendGame('rps'),
                            ),
                            ChatAttachAction(
                              icon: Icons.ios_share_rounded,
                              label: '导出记录',
                              onTap: () {
                                setState(() => _showAttach = false);
                                _exportMarkdown();
                              },
                            ),
                            if (widget.targetType == 'group')
                              ChatAttachAction(
                                icon: Icons.card_giftcard_rounded,
                                label: '群互动',
                                onTap: () {
                                  setState(() => _showAttach = false);
                                  Navigator.of(context).push(
                                    MaterialPageRoute(
                                      builder: (_) => GroupDetailScreen(
                                        groupId: widget.targetId,
                                        initialTab: 1,
                                        onQuickSendCommand: (cmd) => _sendText(cmd),
                                        onOpenDM: _openDMFromHere,
                                      ),
                                    ),
                                  );
                                },
                              ),
                          ],
                        ),
                      ),
                  ],
                ),
              ),
            ),
          ],
        ),
      ),
    );
  }
}
