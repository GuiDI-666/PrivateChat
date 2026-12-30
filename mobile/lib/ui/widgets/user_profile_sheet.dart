import 'package:material_ui/material_ui.dart';
import '../../core/theme.dart';
import '../../core/utils.dart';
import '../../models/models.dart';
import '../../state/app_state.dart';
import 'avatar_widget.dart';

Future<void> showUserProfileSheet(
  BuildContext context, {
  required int userId,
  String? initialName,
  String? initialAvatar,
  String? groupRole,
  String? groupTitle,
  String? groupCardName,
  VoidCallback? onOpenDM,
  void Function(String displayName)? onMention,
  VoidCallback? onAdminManage,
}) async {
  final app = AppStateScope.of(context);
  final greetingCtrl = TextEditingController();
  UserProfileDetail? detail;
  bool loading = true;
  bool loadFailed = false;
  bool initialized = false;
  bool sending = false;
  bool sent = false;
  bool closed = false;

  await showModalBottomSheet<void>(
    context: context,
    isScrollControlled: true,
    useSafeArea: true,
    builder: (ctx) => StatefulBuilder(
      builder: (ctx, setModal) {
        if (!initialized) {
          initialized = true;
          app.authRepo.getUserProfile(userId).then((res) {
            if (!closed) {
              setModal(() {
                detail = res;
                loading = false;
              });
            }
          }).catchError((_) {
            if (!closed) {
              setModal(() {
                loading = false;
                loadFailed = true;
              });
            }
          });
        }

        final displayName = (detail?.friendRemark.isNotEmpty == true)
            ? detail!.friendRemark
            : (detail?.user.nickname.isNotEmpty == true)
                ? detail!.user.nickname
                : (groupCardName?.isNotEmpty == true ? groupCardName! : (initialName ?? '用户'));
        final avatarUrl = detail?.user.avatarUrl.isNotEmpty == true
            ? detail!.user.avatarUrl
            : (initialAvatar ?? '');
        final status = detail?.user.status ?? 'offline';
        final signature = detail?.user.signature ?? '';

        return Padding(
          padding: EdgeInsets.only(
            left: 16,
            right: 16,
            top: 16,
            bottom: MediaQuery.of(ctx).viewInsets.bottom + 20,
          ),
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              Row(
                children: [
                  AvatarWidget(
                    name: displayName,
                    url: avatarUrl,
                    size: 56,
                    seed: userId.toString(),
                    status: status,
                    showStatus: true,
                  ),
                  const SizedBox(width: 14),
                  Expanded(
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        Row(
                          children: [
                            Flexible(
                              child: Text(
                                displayName,
                                maxLines: 1,
                                overflow: TextOverflow.ellipsis,
                                style: const TextStyle(fontSize: 17, fontWeight: FontWeight.w700),
                              ),
                            ),
                            if (groupRole != null && groupRole.isNotEmpty) ...[
                              const SizedBox(width: 6),
                              Container(
                                padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 2),
                                decoration: BoxDecoration(
                                  color: AppTheme.brand.withValues(alpha: 0.14),
                                  borderRadius: BorderRadius.circular(5),
                                ),
                                child: Text(
                                  roleLabel(groupRole),
                                  style: const TextStyle(fontSize: 10.5, fontWeight: FontWeight.w600, color: AppTheme.brand),
                                ),
                              ),
                            ],
                          ],
                        ),
                        if (groupTitle != null && groupTitle.isNotEmpty)
                          Padding(
                            padding: const EdgeInsets.only(top: 2),
                            child: Text(
                              '头衔：$groupTitle',
                              style: const TextStyle(fontSize: 12, color: AppTheme.warn, fontWeight: FontWeight.w600),
                            ),
                          ),
                        const SizedBox(height: 2),
                        Text(
                          loading ? '加载状态中…' : statusLabel(status),
                          style: TextStyle(
                            fontSize: 12,
                            color: Theme.of(ctx).colorScheme.onSurfaceVariant,
                          ),
                        ),
                      ],
                    ),
                  ),
                  IconButton(
                    visualDensity: VisualDensity.compact,
                    onPressed: () => Navigator.pop(ctx),
                    icon: const Icon(Icons.close_rounded, size: 20),
                  ),
                ],
              ),
              const SizedBox(height: 12),
              Container(
                padding: const EdgeInsets.all(12),
                decoration: BoxDecoration(
                  color: Theme.of(ctx).colorScheme.surfaceContainerHighest.withValues(alpha: 0.45),
                  borderRadius: BorderRadius.circular(12),
                ),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(
                      '个性签名',
                      style: TextStyle(
                        fontSize: 11,
                        fontWeight: FontWeight.w600,
                        color: Theme.of(ctx).colorScheme.onSurfaceVariant,
                      ),
                    ),
                    const SizedBox(height: 4),
                    Text(
                      loading ? '正在加载资料…' : (signature.isNotEmpty ? signature : '这个人很懒，还没有填写个性签名'),
                      style: const TextStyle(fontSize: 13.5, height: 1.45),
                    ),
                  ],
                ),
              ),
              if (!loading && detail != null && !detail!.isSelf && !detail!.isFriend && !sent) ...[
                const SizedBox(height: 12),
                TextField(
                  controller: greetingCtrl,
                  maxLength: 60,
                  decoration: const InputDecoration(
                    labelText: '好友验证消息（选填）',
                    hintText: '你好，请求添加你为好友',
                    counterText: '',
                    isDense: true,
                  ),
                ),
              ],
              const SizedBox(height: 14),
              Row(
                children: [
                  if (onMention != null) ...[
                    OutlinedButton.icon(
                      onPressed: () {
                        Navigator.pop(ctx);
                        onMention(groupCardName?.isNotEmpty == true ? groupCardName! : displayName);
                      },
                      icon: const Icon(Icons.alternate_email_rounded, size: 16),
                      label: const Text('提及'),
                    ),
                    const SizedBox(width: 8),
                  ],
                  if (onAdminManage != null) ...[
                    OutlinedButton.icon(
                      onPressed: () {
                        Navigator.pop(ctx);
                        onAdminManage();
                      },
                      icon: const Icon(Icons.admin_panel_settings_outlined, size: 16),
                      label: const Text('管理'),
                    ),
                    const SizedBox(width: 8),
                  ],
                  if (!loading && loadFailed)
                    Expanded(
                      child: FilledButton.tonal(
                        onPressed: null,
                        child: const Text('资料加载失败，请稍后重试'),
                      ),
                    )
                  else if (!loading && detail != null && !detail!.isSelf)
                    Expanded(
                      child: detail!.isFriend
                          ? (onOpenDM != null
                              ? FilledButton.icon(
                                  onPressed: () {
                                    Navigator.pop(ctx);
                                    onOpenDM();
                                  },
                                  icon: const Icon(Icons.chat_bubble_outline_rounded, size: 17),
                                  label: const Text('发私信'),
                                )
                              : FilledButton.tonal(
                                  onPressed: null,
                                  child: const Text('已是好友'),
                                ))
                          : sent
                              ? FilledButton.tonal(
                                  onPressed: null,
                                  child: const Text('好友申请已发送'),
                                )
                              : FilledButton.icon(
                                  onPressed: sending
                                      ? null
                                      : () async {
                                          setModal(() => sending = true);
                                          try {
                                            await app.chatRepo.sendFriendRequest(
                                              userId,
                                              greeting: greetingCtrl.text.trim().isEmpty
                                                  ? '你好，请求添加你为好友'
                                                  : greetingCtrl.text.trim(),
                                            );
                                            if (!closed) {
                                              setModal(() {
                                                sending = false;
                                                sent = true;
                                              });
                                            }
                                            app.showToast('好友申请已发送');
                                          } catch (e) {
                                            if (!closed) setModal(() => sending = false);
                                            app.showToast(e.toString());
                                          }
                                        },
                                  icon: const Icon(Icons.person_add_alt_1_rounded, size: 17),
                                  label: Text(sending ? '发送中…' : '添加好友'),
                                ),
                    ),
                ],
              ),
            ],
          ),
        );
      },
    ),
  );
  closed = true;
  greetingCtrl.dispose();
}
