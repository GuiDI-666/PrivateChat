import 'dart:io';
import 'package:flutter_test/flutter_test.dart';
import 'package:path/path.dart' as p;

/// Flutter 移动端静态分层 DAG 守卫测试：
/// models(0) -> core(1) -> services(2) -> repositories(3) -> state(4) -> ui/widgets(5) -> ui/screens(6) -> entry(7)
/// 同时禁止 ui/ 层直接引用 services/、调用 app.api. / app.ws. / LocalMessageDB. / AccountVault.，并禁止模块循环依赖。

String _normalize(String filePath) => filePath.replaceAll('\\', '/');

String _findLibRoot() {
  final cwd = Directory.current.path;
  final direct = Directory(p.join(cwd, 'lib'));
  if (direct.existsSync()) return _normalize(direct.path);
  final nested = Directory(p.join(cwd, 'mobile', 'lib'));
  if (nested.existsSync()) return _normalize(nested.path);
  throw StateError('无法定位 mobile/lib 目录，当前 cwd=$cwd');
}

List<File> _collectDartFiles(String libRoot) {
  final dir = Directory(libRoot);
  final out = <File>[];
  for (final entity in dir.listSync(recursive: true, followLinks: false)) {
    if (entity is File && entity.path.endsWith('.dart')) {
      out.add(entity);
    }
  }
  out.sort((a, b) => a.path.compareTo(b.path));
  return out;
}

(String layer, int rank) _classify(String relPath) {
  if (relPath == 'main.dart') return ('entry', 7);
  if (relPath.startsWith('models/')) return ('models', 0);
  if (relPath.startsWith('core/')) return ('core', 1);
  if (relPath.startsWith('services/')) return ('services', 2);
  if (relPath.startsWith('repositories/')) return ('repositories', 3);
  if (relPath.startsWith('state/')) return ('state', 4);
  if (relPath.startsWith('ui/widgets/')) return ('ui/widgets', 5);
  if (relPath.startsWith('ui/screens/')) return ('ui/screens', 6);
  throw StateError('未归类的移动端文件: $relPath，请在 arch_test.dart 中补充层级定义');
}

final RegExp _importRe = RegExp(
  r'''^\s*(?:import|export)\s+['"]([^'"]+)['"]''',
  multiLine: true,
);

List<String> _resolveLocalDeps(String libRoot, String relPath, String src) {
  final deps = <String>[];
  final fileDir = p.dirname(p.join(libRoot, relPath));
  for (final m in _importRe.allMatches(src)) {
    final spec = m.group(1)!;
    if (spec.startsWith('dart:')) continue;
    String? resolvedRel;
    if (spec.startsWith('package:privatechat_mobile/')) {
      resolvedRel = spec.substring('package:privatechat_mobile/'.length);
    } else if (spec.startsWith('package:')) {
      continue;
    } else {
      final abs = p.normalize(p.join(fileDir, spec));
      resolvedRel = _normalize(p.relative(abs, from: libRoot));
    }
    if (!resolvedRel.startsWith('..')) {
      deps.add(resolvedRel);
    }
  }
  return deps;
}

void main() {
  final libRoot = _findLibRoot();
  final files = _collectDartFiles(libRoot);
  final sources = <String, String>{};
  final graph = <String, List<String>>{};

  for (final f in files) {
    final rel = _normalize(p.relative(f.path, from: libRoot));
    final content = f.readAsStringSync();
    sources[rel] = content;
    graph[rel] = _resolveLocalDeps(libRoot, rel, content);
  }

  test('enforces strict unidirectional layer DAG and forbids ui -> services bypass', () {
    final violations = <String>[];

    for (final entry in graph.entries) {
      final fromRel = entry.key;
      final (fromLayer, fromRank) = _classify(fromRel);

      for (final toRel in entry.value) {
        if (!sources.containsKey(toRel)) {
          violations.add('无法解析的本地引用: $fromRel -> $toRel');
          continue;
        }
        final (toLayer, toRank) = _classify(toRel);

        if (toRank > fromRank) {
          violations.add(
            '禁止逆向跨层依赖: $fromRel ($fromLayer#$fromRank) -> $toRel ($toLayer#$toRank)',
          );
        }

        if ((fromLayer == 'ui/widgets' || fromLayer == 'ui/screens') && toLayer == 'services') {
          violations.add(
            'UI 层禁止直接导入 services 底层设施: $fromRel -> $toRel（请通过 AppState / Repository 中转）',
          );
        }
      }
    }

    expect(violations, isEmpty, reason: violations.join('\n'));
  });

  test('forbids direct app.api / app.ws / LocalMessageDB / AccountVault access in ui layer', () {
    final violations = <String>[];
    final forbiddenPatterns = <(RegExp, String)>[
      (RegExp(r'\bapp\.api\.'), 'app.api.*（请改用 app.authRepo / chatRepo / groupRepo / adminRepo）'),
      (RegExp(r'\bapp\.ws\.'), 'app.ws.*（请改用 AppState 对外动作方法）'),
      (RegExp(r'\bLocalMessageDB\.'), 'LocalMessageDB.*（请改用 app.chatRepo）'),
      (RegExp(r'\bAccountVault\.'), 'AccountVault.*（请改用 AppState 账号方法）'),
    ];

    for (final entry in sources.entries) {
      final rel = entry.key;
      if (!rel.startsWith('ui/')) continue;
      final src = entry.value;
      for (final (re, desc) in forbiddenPatterns) {
        if (re.hasMatch(src)) {
          violations.add('$rel 存在越层调用: $desc');
        }
      }
    }

    expect(violations, isEmpty, reason: violations.join('\n'));
  });

  test('has zero circular dependencies across mobile/lib', () {
    final state = <String, int>{}; // 0=unvisited, 1=visiting, 2=visited
    final stack = <String>[];
    final cycles = <String>[];

    void dfs(String node) {
      state[node] = 1;
      stack.add(node);
      for (final next in graph[node] ?? const <String>[]) {
        if (!sources.containsKey(next)) continue;
        final st = state[next] ?? 0;
        if (st == 1) {
          final idx = stack.indexOf(next);
          cycles.add([...stack.sublist(idx), next].join(' -> '));
        } else if (st == 0) {
          dfs(next);
        }
      }
      stack.removeLast();
      state[node] = 2;
    }

    for (final node in graph.keys) {
      if ((state[node] ?? 0) == 0) {
        dfs(node);
      }
    }

    expect(cycles, isEmpty, reason: '发现循环依赖:\n${cycles.join('\n')}');
  });
}
