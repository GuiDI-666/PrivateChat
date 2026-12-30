import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:math';
import 'api_client.dart';

class WsPacket {
  final String type;
  final String? id;
  final int ts;
  final dynamic payload;

  const WsPacket({
    required this.type,
    this.id,
    required this.ts,
    this.payload,
  });

  factory WsPacket.fromJson(Map<String, dynamic> j) => WsPacket(
        type: (j['type'] ?? '').toString(),
        id: j['id']?.toString(),
        ts: (j['ts'] is num) ? (j['ts'] as num).toInt() : 0,
        payload: j['payload'],
      );
}

class WsClient {
  final ApiClient api;
  WebSocket? _ws;
  Timer? _retryTimer;
  Timer? _pingTimer;
  Timer? _pongWatchdog;
  int _retryDelayMs = 1000;
  int _lastActivityMs = 0;
  int _connectSeq = 0;
  bool _stopped = true;
  bool _connected = false;
  bool _connecting = false;

  final _packetController = StreamController<WsPacket>.broadcast();
  final _statusController = StreamController<bool>.broadcast();

  WsClient(this.api);

  bool get connected => _connected;
  Stream<WsPacket> get packets => _packetController.stream;
  Stream<bool> get statusStream => _statusController.stream;

  void connect() {
    _stopped = false;
    _retryTimer?.cancel();
    _retryTimer = null;
    _retryDelayMs = 1000;
    _openSocket();
  }

  void reconnectNow() {
    if (_stopped) return;
    if (_ws != null && _ws!.readyState == WebSocket.open) return;
    connect();
  }

  /// Called on app resume/foreground to immediately recover from Doze/sleep half-open TCP sockets.
  void checkAlive() {
    if (_stopped) return;
    if (_ws == null || _ws!.readyState != WebSocket.open) {
      reconnectNow();
      return;
    }
    final idleMs = DateTime.now().millisecondsSinceEpoch - _lastActivityMs;
    if (idleMs > 65000) {
      _forceCloseAndReconnect();
    } else if (idleMs > 25000) {
      final sock = _ws;
      send('sys.ping', const {});
      if (sock != null) {
        _pongWatchdog?.cancel();
        _pongWatchdog = Timer(const Duration(seconds: 5), () {
          if (_ws == sock && !_stopped) {
            _forceCloseAndReconnect();
          }
        });
      }
    }
  }

  void disconnect() {
    _connectSeq++;
    _stopped = true;
    _connecting = false;
    _retryTimer?.cancel();
    _retryTimer = null;
    _pingTimer?.cancel();
    _pingTimer = null;
    _pongWatchdog?.cancel();
    _pongWatchdog = null;
    final old = _ws;
    _ws = null;
    old?.close();
    _setConnected(false);
  }

  bool send(String type, dynamic payload, [String? id]) {
    final sock = _ws;
    if (sock == null || sock.readyState != WebSocket.open) return false;
    final pktId = id ?? 'p_${DateTime.now().millisecondsSinceEpoch}_${Random().nextInt(99999)}';
    try {
      sock.add(jsonEncode({
        'type': type,
        'id': pktId,
        'ts': DateTime.now().millisecondsSinceEpoch,
        'payload': payload,
      }));
      return true;
    } catch (_) {
      return false;
    }
  }

  void _setConnected(bool v) {
    if (_connected != v) {
      _connected = v;
      if (!_statusController.isClosed) {
        _statusController.add(v);
      }
    }
  }

  void _forceCloseAndReconnect() {
    _connectSeq++;
    _connecting = false;
    final old = _ws;
    _ws = null;
    _pingTimer?.cancel();
    _pingTimer = null;
    _pongWatchdog?.cancel();
    _pongWatchdog = null;
    old?.close();
    _setConnected(false);
    if (!_stopped) {
      _retryDelayMs = 1000;
      _openSocket();
    }
  }

  Future<void> _openSocket() async {
    if (_stopped || _connecting || api.token.isEmpty) return;
    final seq = ++_connectSeq;
    _connecting = true;

    final prev = _ws;
    _ws = null;
    prev?.close();

    final wsUrl = api.buildWsUrl('/ws?token=${Uri.encodeQueryComponent(api.token)}');
    try {
      final sock = await WebSocket.connect(
        wsUrl,
        headers: {
          'X-Client-Type': 'mobile',
          'X-Device-Name': api.safeHeaderDeviceName,
        },
      ).timeout(const Duration(seconds: 12));

      if (_stopped || seq != _connectSeq) {
        sock.close();
        return;
      }
      _connecting = false;

      _ws = sock;
      _retryDelayMs = 1000;
      _lastActivityMs = DateTime.now().millisecondsSinceEpoch;
      _setConnected(true);

      _pingTimer?.cancel();
      _pingTimer = Timer.periodic(const Duration(seconds: 25), (_) {
        if (_ws != sock) return;
        final idle = DateTime.now().millisecondsSinceEpoch - _lastActivityMs;
        if (idle > 65000) {
          _forceCloseAndReconnect();
          return;
        }
        send('sys.ping', const {});
      });

      sock.listen(
        (raw) {
          if (_ws != sock) return;
          _lastActivityMs = DateTime.now().millisecondsSinceEpoch;
          _pongWatchdog?.cancel();
          _pongWatchdog = null;
          if (raw is String && !_packetController.isClosed) {
            try {
              final decoded = jsonDecode(raw);
              if (decoded is Map<String, dynamic>) {
                _packetController.add(WsPacket.fromJson(decoded));
              }
            } catch (_) {}
          }
        },
        onError: (_) {
          if (_ws != sock) return;
          _handleClosed(sock);
        },
        onDone: () {
          if (_ws != sock) return;
          _handleClosed(sock);
        },
        cancelOnError: true,
      );
    } catch (_) {
      if (seq != _connectSeq) return;
      _connecting = false;
      _setConnected(false);
      _scheduleRetry();
    }
  }

  void _handleClosed(WebSocket sock) {
    if (_ws != sock) return;
    _ws = null;
    _pingTimer?.cancel();
    _pingTimer = null;
    _pongWatchdog?.cancel();
    _pongWatchdog = null;
    _setConnected(false);
    _scheduleRetry();
  }

  void _scheduleRetry() {
    if (_stopped) return;
    _retryTimer?.cancel();
    final jitterFactor = 0.75 + Random().nextDouble() * 0.5;
    final jitterMs = (_retryDelayMs * jitterFactor).round();
    _retryTimer = Timer(Duration(milliseconds: jitterMs), _openSocket);
    _retryDelayMs = min(_retryDelayMs * 2, 15000);
  }

  void dispose() {
    disconnect();
    _packetController.close();
    _statusController.close();
  }
}
