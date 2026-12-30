import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';
import 'package:http/http.dart' as http;
import '../core/constants.dart';
import '../models/models.dart';

class ApiException implements Exception {
  final int statusCode;
  final String code;
  final String message;

  const ApiException(this.statusCode, this.code, this.message);

  @override
  String toString() => message;
}

class ApiClient {
  final http.Client _http = http.Client();
  String _baseUrl = AppConstants.defaultServerUrl;
  String _token = '';
  String _deviceName = 'PrivateChat Android';
  void Function()? onUnauthorized;

  void dispose() {
    _http.close();
  }

  String get baseUrl => _baseUrl;
  String get token => _token;
  String get deviceName => _deviceName;
  String get safeHeaderDeviceName => sanitizeHeaderValue(_deviceName, fallback: 'PrivateChat Android');

  /// RFC 7230 strictly restricts HTTP header values to visible ASCII (0x20-0x7E).
  static String sanitizeHeaderValue(String raw, {String fallback = 'PrivateChat Mobile'}) {
    final cleaned = raw
        .replaceAll('·', '-')
        .replaceAll(RegExp(r'[^\x20-\x7E]'), ' ')
        .replaceAll(RegExp(r'\s+'), ' ')
        .trim();
    if (cleaned.isEmpty) return fallback;
    return cleaned.length > 64 ? cleaned.substring(0, 64) : cleaned;
  }

  void configure({String? baseUrl, String? deviceName}) {
    if (baseUrl != null && baseUrl.trim().isNotEmpty) {
      _baseUrl = baseUrl.trim().replaceAll(RegExp(r'/+$'), '');
    }
    if (deviceName != null && deviceName.trim().isNotEmpty) {
      _deviceName = deviceName.trim();
    }
  }

  void setToken(String token) {
    _token = token;
  }

  void clearToken([String? expected]) {
    if (expected == null || expected.isEmpty || _token == expected) {
      _token = '';
    }
  }

  Uri buildUri(String path) {
    if (path.startsWith('http://') || path.startsWith('https://')) {
      return Uri.parse(path);
    }
    return Uri.parse('$_baseUrl$path');
  }

  String buildWsUrl(String path) {
    final wsBase = _baseUrl.replaceFirst(RegExp(r'^http', caseSensitive: false), 'ws');
    return '$wsBase$path';
  }

  static final RegExp _safeDataImageRe =
      RegExp(r'^data:image/(png|jpe?g|gif|webp);base64,[A-Za-z0-9+/=]+$', caseSensitive: false);
  static final RegExp _safeFilePathRe = RegExp(r'^/api/files/[A-Za-z0-9_.-]+$');

  bool _isSameOrigin(Uri uri) {
    final base = Uri.tryParse(_baseUrl);
    if (base == null) return false;
    return uri.scheme.toLowerCase() == base.scheme.toLowerCase() &&
        uri.host.toLowerCase() == base.host.toLowerCase() &&
        uri.port == base.port;
  }

  String authFileUrl(String url, {bool download = false, bool previewText = false}) {
    final raw = url.trim();
    if (raw.isEmpty) return '';
    if (_safeDataImageRe.hasMatch(raw)) return raw;
    // Strictly restrict authenticated file URLs to canonical same-server /api/files/<id> paths (never leak token or allow query injection)
    String pathPart = raw;
    if (raw.startsWith('$_baseUrl/api/files/')) {
      pathPart = raw.substring(_baseUrl.length);
    }
    if (!_safeFilePathRe.hasMatch(pathPart) || pathPart.contains('..')) {
      return '';
    }
    final full = '$_baseUrl$pathPart';
    final dl = download ? '&download=1' : '';
    final pv = previewText ? '&preview=text' : '';
    return '$full?token=${Uri.encodeQueryComponent(_token)}$dl$pv';
  }

  Map<String, String> _headers({bool jsonBody = false}) {
    final h = <String, String>{
      'X-Client-Type': 'mobile',
      'X-Device-Name': safeHeaderDeviceName,
      'User-Agent': 'PrivateChat-Mobile/${AppConstants.appVersion} (Android)',
    };
    if (_token.isNotEmpty) {
      h['Authorization'] = 'Bearer $_token';
    }
    if (jsonBody) {
      h['Content-Type'] = 'application/json; charset=utf-8';
    }
    return h;
  }

  Future<Map<String, dynamic>> request(
    String method,
    String path, {
    Map<String, dynamic>? body,
    Duration timeout = const Duration(seconds: 20),
  }) async {
    final uri = buildUri(path);
    final req = http.Request(method.toUpperCase(), uri);
    req.headers.addAll(_headers(jsonBody: body != null));
    if (body != null) {
      req.body = jsonEncode(body);
    }
    http.StreamedResponse streamed;
    try {
      streamed = await _http.send(req).timeout(timeout);
    } on TimeoutException {
      throw const ApiException(0, 'TIMEOUT', '网络请求超时，请检查网络连接');
    } on SocketException {
      throw const ApiException(0, 'NETWORK_ERROR', '无法连接到服务器，请检查网络');
    } on http.ClientException {
      throw const ApiException(0, 'NETWORK_ERROR', '网络连接中断，请稍后重试');
    } on HandshakeException {
      throw const ApiException(0, 'TLS_ERROR', '安全连接握手失败，请检查网络环境');
    }
    final resp = await http.Response.fromStream(streamed).timeout(timeout);
    final rawText = utf8.decode(resp.bodyBytes, allowMalformed: true);
    Map<String, dynamic> data = {};
    if (rawText.trim().isNotEmpty) {
      try {
        final decoded = jsonDecode(rawText);
        if (decoded is Map<String, dynamic>) {
          data = decoded;
        }
      } catch (_) {}
    }

    if (resp.statusCode < 200 || resp.statusCode >= 300) {
      final errCode = (data['error'] ?? 'HTTP_${resp.statusCode}').toString();
      final msg = (data['message'] ?? '请求失败 (${resp.statusCode})').toString();
      final isPasswordCheck = path.startsWith('/api/auth/login') ||
          path.startsWith('/api/auth/register') ||
          path.startsWith('/api/auth/change-password') ||
          path.startsWith('/api/auth/recovery-key/reset') ||
          path.startsWith('/api/auth/delete-account') ||
          path.startsWith('/api/auth/reset-password');
      final isCredErr = errCode == 'INVALID_PASSWORD' ||
          errCode == 'WRONG_PASSWORD' ||
          errCode == 'INVALID_RECOVERY' ||
          errCode == 'INVALID_RECOVERY_KEY' ||
          errCode == 'INVALID_CREDENTIALS';
      if (resp.statusCode == 401 && !isPasswordCheck && !isCredErr) {
        onUnauthorized?.call();
      }
      throw ApiException(resp.statusCode, errCode, msg);
    }
    return data;
  }

  Future<Map<String, dynamic>> get(String path) => request('GET', path);
  Future<Map<String, dynamic>> post(String path, [Map<String, dynamic>? body]) =>
      request('POST', path, body: body);
  Future<Map<String, dynamic>> patch(String path, [Map<String, dynamic>? body]) =>
      request('PATCH', path, body: body);
  Future<Map<String, dynamic>> delete(String path) => request('DELETE', path);

  /// Upload a local file with live percentage progress using dart:io HttpClient.
  Future<FileRecord> uploadFile({
    required File file,
    required String filename,
    required String scope, // chat_media | group_file | avatar | group_avatar
    String? targetType,
    int? targetId,
    String? folder,
    void Function(int percent)? onProgress,
  }) async {
    final uri = buildUri('/api/files/upload');
    final boundary = '----PrivateChatBoundary${DateTime.now().microsecondsSinceEpoch}';
    final fields = <String, String>{
      'scope': scope,
      'target_type': ?targetType,
      if (targetId != null) 'target_id': targetId.toString(),
      if (folder != null && folder.isNotEmpty) 'folder': folder,
    };

    final prefixBuf = BytesBuilder();
    fields.forEach((k, v) {
      prefixBuf.add(utf8.encode('--$boundary\r\n'));
      prefixBuf.add(utf8.encode('Content-Disposition: form-data; name="$k"\r\n\r\n'));
      prefixBuf.add(utf8.encode('$v\r\n'));
    });
    final safeName = filename.replaceAll(RegExp(r'[\r\n"\\]'), '_');
    prefixBuf.add(utf8.encode('--$boundary\r\n'));
    prefixBuf.add(utf8.encode('Content-Disposition: form-data; name="file"; filename="$safeName"\r\n'));
    prefixBuf.add(utf8.encode('Content-Type: application/octet-stream\r\n\r\n'));
    final prefixBytes = prefixBuf.toBytes();
    final suffixBytes = utf8.encode('\r\n--$boundary--\r\n');
    final fileLen = await file.length();
    final totalLen = prefixBytes.length + fileLen + suffixBytes.length;

    final client = HttpClient();
    client.connectionTimeout = const Duration(seconds: 20);
    try {
      final req = await client.postUrl(uri);
      _headers().forEach((k, v) => req.headers.set(k, v));
      req.headers.set(HttpHeaders.contentTypeHeader, 'multipart/form-data; boundary=$boundary');
      req.contentLength = totalLen;

      int sent = 0;
      int lastFlush = 0;
      req.add(prefixBytes);
      sent += prefixBytes.length;

      final stream = file.openRead();
      await for (final chunk in stream) {
        req.add(chunk);
        sent += chunk.length;
        // Apply streaming backpressure every 256 KB so uploading large group files never OOMs mobile heap
        if (sent - lastFlush >= 262144) {
          await req.flush();
          lastFlush = sent;
        }
        if (onProgress != null && totalLen > 0) {
          onProgress(((sent * 100) ~/ totalLen).clamp(0, 99));
        }
      }
      req.add(suffixBytes);
      final resp = await req.close().timeout(const Duration(minutes: 5));
      final bodyText = await utf8.decodeStream(resp).timeout(const Duration(seconds: 30));
      Map<String, dynamic> data = {};
      try {
        final d = jsonDecode(bodyText);
        if (d is Map<String, dynamic>) data = d;
      } catch (_) {}
      if (resp.statusCode >= 200 && resp.statusCode < 300 && data['file'] is Map<String, dynamic>) {
        onProgress?.call(100);
        return FileRecord.fromJson(data['file'] as Map<String, dynamic>);
      }
      if (resp.statusCode == 401) {
        onUnauthorized?.call();
      }
      throw ApiException(
        resp.statusCode,
        (data['error'] ?? 'UPLOAD_FAILED').toString(),
        (data['message'] ?? '上传失败 (${resp.statusCode})').toString(),
      );
    } on ApiException {
      rethrow;
    } on TimeoutException {
      throw const ApiException(0, 'TIMEOUT', '文件上传超时，请检查网络连接');
    } on SocketException {
      throw const ApiException(0, 'NETWORK_ERROR', '上传连接中断，请检查网络');
    } on HandshakeException {
      throw const ApiException(0, 'TLS_ERROR', '安全连接握手失败，请检查网络环境');
    } on HttpException {
      throw const ApiException(0, 'NETWORK_ERROR', '上传传输异常，请稍后重试');
    } finally {
      client.close(force: false);
    }
  }

  /// Download an authenticated file or release package to disk with live progress.
  Future<File> downloadToFile(
    String urlPath,
    File dest, {
    void Function(int downloaded, int total)? onProgress,
    int maxBytes = 250 * 1024 * 1024,
  }) async {
    final uri = buildUri(urlPath);
    final client = HttpClient();
    client.connectionTimeout = const Duration(seconds: 20);
    try {
      final req = await client.getUrl(uri);
      if (_isSameOrigin(uri)) {
        _headers().forEach((k, v) => req.headers.set(k, v));
      }
      final resp = await req.close().timeout(const Duration(seconds: 30));
      if (resp.statusCode < 200 || resp.statusCode >= 300) {
        throw ApiException(resp.statusCode, 'DOWNLOAD_FAILED', '下载失败 (${resp.statusCode})');
      }
      if (resp.contentLength > maxBytes) {
        throw const ApiException(413, 'FILE_TOO_LARGE', '文件体积超出安全下载上限');
      }
      await dest.parent.create(recursive: true);
      final part = File('${dest.path}.part');
      final sink = part.openWrite();
      final total = resp.contentLength > 0 ? resp.contentLength : 0;
      int downloaded = 0;
      try {
        await for (final chunk in resp.timeout(const Duration(minutes: 10))) {
          downloaded += chunk.length;
          if (downloaded > maxBytes) {
            throw const ApiException(413, 'FILE_TOO_LARGE', '文件体积超出安全下载上限');
          }
          sink.add(chunk);
          onProgress?.call(downloaded, total);
        }
        await sink.flush();
        await sink.close();
      } catch (e) {
        await sink.close();
        if (await part.exists()) await part.delete();
        rethrow;
      }
      if (await dest.exists()) await dest.delete();
      return await part.rename(dest.path);
    } finally {
      client.close(force: false);
    }
  }
}
