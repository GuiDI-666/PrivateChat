import 'package:material_ui/material_ui.dart';
import '../../core/theme.dart';
import '../../models/models.dart';
import '../../state/app_state.dart';
import 'common_widgets.dart';

class GroupModulesCard extends StatelessWidget {
  final GroupInfo group;
  final List<Map<String, dynamic>> modules;
  final Future<void> Function() onReload;

  const GroupModulesCard({
    super.key,
    required this.group,
    required this.modules,
    required this.onReload,
  });

  @override
  Widget build(BuildContext context) {
    final app = AppStateScope.of(context);
    return Card(
      child: Padding(
        padding: const EdgeInsets.all(14),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            const Row(
              children: [
                Icon(Icons.extension_rounded, size: 18, color: AppTheme.brand),
                SizedBox(width: 8),
                Text('群功能模块', style: TextStyle(fontSize: 15, fontWeight: FontWeight.w700)),
              ],
            ),
            const SizedBox(height: 10),
            ...modules.map((m) {
              final key = (m['key'] ?? '').toString();
              final name = (m['name'] ?? key).toString();
              final desc = (m['description'] ?? '').toString();
              final installed = m['installed'] == true;
              final enabled = m['enabled'] == true;
              final summary = m['summary'] is Map<String, dynamic>
                  ? m['summary'] as Map<String, dynamic>
                  : null;
              final latestVer = summary?['latest_detected_version'];
              final baseVer = summary?['official_baseline_version'];
              final cfg = m['config'] is Map<String, dynamic>
                  ? Map<String, dynamic>.from(m['config'] as Map<String, dynamic>)
                  : <String, dynamic>{'push_prerelease': true, 'push_official': true};

              return Container(
                margin: const EdgeInsets.only(bottom: 10),
                padding: const EdgeInsets.all(12),
                decoration: BoxDecoration(
                  borderRadius: BorderRadius.circular(12),
                  color: Theme.of(context).colorScheme.surfaceContainerHighest.withValues(alpha: 0.45),
                ),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Row(
                      children: [
                        Expanded(
                          child: Text(name, style: const TextStyle(fontWeight: FontWeight.w700, fontSize: 14)),
                        ),
                        if (installed && group.isAdmin)
                          Switch(
                            value: enabled,
                            onChanged: (v) async {
                              try {
                                await app.groupRepo.updateModule(group.id, key, {'enabled': v});
                                await onReload();
                              } catch (e) {
                                app.showToast(e.toString());
                              }
                            },
                          )
                        else if (installed)
                          Text(
                            enabled ? '已开启' : '已暂停',
                            style: TextStyle(fontSize: 12, color: enabled ? AppTheme.ok : Colors.grey),
                          ),
                      ],
                    ),
                    if (desc.isNotEmpty)
                      Text(desc, style: const TextStyle(fontSize: 12, color: Colors.grey, height: 1.4)),
                    if (latestVer != null && baseVer != null) ...[
                      const SizedBox(height: 6),
                      Text(
                        '官网基线 Ver $baseVer · 最新探测 Ver $latestVer',
                        style: const TextStyle(fontSize: 12, color: AppTheme.brand, fontWeight: FontWeight.w600),
                      ),
                    ],
                    if (installed && group.isAdmin) ...[
                      const SizedBox(height: 8),
                      Wrap(
                        spacing: 8,
                        runSpacing: 6,
                        children: [
                          FilterChip(
                            label: const Text('推送抢先包', style: TextStyle(fontSize: 12)),
                            selected: cfg['push_prerelease'] == true,
                            onSelected: (v) async {
                              try {
                                await app.groupRepo.updateModule(group.id, key, {
                                  'config': {
                                    'push_prerelease': v,
                                    'push_official': cfg['push_official'] == true,
                                  },
                                });
                                await onReload();
                              } catch (e) {
                                app.showToast(e.toString());
                              }
                            },
                          ),
                          FilterChip(
                            label: const Text('推送官网正式版', style: TextStyle(fontSize: 12)),
                            selected: cfg['push_official'] == true,
                            onSelected: (v) async {
                              try {
                                await app.groupRepo.updateModule(group.id, key, {
                                  'config': {
                                    'push_prerelease': cfg['push_prerelease'] == true,
                                    'push_official': v,
                                  },
                                });
                                await onReload();
                              } catch (e) {
                                app.showToast(e.toString());
                              }
                            },
                          ),
                        ],
                      ),
                      const SizedBox(height: 8),
                      Row(
                        children: [
                          if (enabled)
                            FilledButton.tonalIcon(
                              onPressed: () async {
                                try {
                                  await app.groupRepo.pushLatestModule(group.id, key);
                                  app.showToast('已推送当前最新补丁至群聊');
                                } catch (e) {
                                  app.showToast(e.toString());
                                }
                              },
                              icon: const Icon(Icons.send_rounded, size: 15),
                              label: const Text('推送最新', style: TextStyle(fontSize: 12)),
                            ),
                          const Spacer(),
                          TextButton.icon(
                            style: TextButton.styleFrom(foregroundColor: AppTheme.danger),
                            onPressed: () async {
                              final ok = await showConfirmDialog(
                                context,
                                title: '移除群模块',
                                message: '确定从本群移除「$name」？',
                                confirmText: '移除',
                                danger: true,
                              );
                              if (!ok) return;
                              try {
                                await app.groupRepo.deleteModule(group.id, key);
                                app.showToast('已移除群模块');
                                await onReload();
                              } catch (e) {
                                app.showToast(e.toString());
                              }
                            },
                            icon: const Icon(Icons.delete_outline_rounded, size: 16),
                            label: const Text('移除', style: TextStyle(fontSize: 12)),
                          ),
                        ],
                      ),
                    ] else if (!installed && group.isAdmin) ...[
                      const SizedBox(height: 8),
                      SizedBox(
                        width: double.infinity,
                        child: FilledButton.icon(
                          onPressed: () async {
                            try {
                              await app.groupRepo.addModule(
                                group.id,
                                key,
                                {'push_prerelease': true, 'push_official': true},
                              );
                              app.showToast('已添加「$name」模块');
                              await onReload();
                            } catch (e) {
                              app.showToast(e.toString());
                            }
                          },
                          icon: const Icon(Icons.add_rounded, size: 16),
                          label: const Text('添加到本群'),
                        ),
                      ),
                    ],
                  ],
                ),
              );
            }),
          ],
        ),
      ),
    );
  }
}
