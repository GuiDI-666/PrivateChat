import 'dart:async';
import 'package:flutter/foundation.dart';
import 'package:flutter_webrtc/flutter_webrtc.dart';
import 'package:permission_handler/permission_handler.dart';
import '../core/native_bridge.dart';
import 'api_client.dart';
import 'ws_client.dart';

const List<Map<String, dynamic>> _defaultIceServers = [
  {
    'urls': [
      'stun:stun.miwifi.com:3478',
      'stun:stun.qq.com:3478',
      'stun:stun.cloudflare.com:3478',
      'stun:stun.l.google.com:19302',
    ],
  },
];

String _canonicalRoomId(String raw) {
  final trimmed = raw.trim();
  if (trimmed.startsWith('dm:')) {
    final parts = trimmed.substring(3).split('-');
    if (parts.length == 2) {
      final a = int.tryParse(parts[0]);
      final b = int.tryParse(parts[1]);
      if (a != null && b != null && a > 0 && b > 0 && a != b) {
        return a < b ? 'dm:$a-$b' : 'dm:$b-$a';
      }
    }
  }
  return trimmed;
}

class VoiceEngine extends ChangeNotifier {
  final ApiClient api;
  final WsClient ws;

  String? _roomId;
  String _roomTitle = '';
  String _mode = 'sfu';
  String _connState = 'idle'; // idle | connecting | connected | reconnecting
  bool _muted = false;
  bool _speakerOn = true;
  String? _error;
  int _elapsedSecs = 0;

  MediaStream? _localStream;
  RTCPeerConnection? _sfuPc;
  bool _sfuRemoteDescSet = false;
  final List<RTCIceCandidate> _sfuPendingIce = [];

  final Map<int, RTCPeerConnection> _meshPcs = {};
  final Map<int, bool> _meshRemoteDescSet = {};
  final Map<int, List<RTCIceCandidate>> _meshPendingIce = {};

  Map<String, dynamic> _rtcConfig = {'iceServers': _defaultIceServers};
  StreamSubscription<WsPacket>? _wsSub;
  Future<void> _sigQueue = Future<void>.value();
  Timer? _durationTimer;
  Timer? _retryTimer;
  Timer? _connectWatchdog;
  Timer? _disconnectedTimer;
  int _retryCount = 0;
  int _joinEpoch = 0;
  int _currentUserId = 0;
  bool _disposed = false;

  VoiceEngine(this.api, this.ws);

  @override
  void notifyListeners() {
    if (_disposed) return;
    super.notifyListeners();
  }

  String? get roomId => _roomId;
  String get roomTitle => _roomTitle;
  String get connState => _connState;
  bool get inVoice => _roomId != null;
  bool get muted => _muted;
  bool get speakerOn => _speakerOn;
  String? get error => _error;
  int get elapsedSecs => _elapsedSecs;

  String get formattedDuration {
    final m = (_elapsedSecs ~/ 60).toString().padLeft(2, '0');
    final s = (_elapsedSecs % 60).toString().padLeft(2, '0');
    return '$m:$s';
  }

  void _startDurationTimer() {
    _durationTimer?.cancel();
    _durationTimer = Timer.periodic(const Duration(seconds: 1), (_) {
      if (_disposed || _roomId == null || _connState != 'connected') return;
      _elapsedSecs++;
      notifyListeners();
    });
  }

  void _stopDurationTimer() {
    _durationTimer?.cancel();
    _durationTimer = null;
  }

  void _scheduleAutoReconnect(String targetRoomId) {
    if (_disposed || _roomId != targetRoomId || _retryTimer != null || _retryCount >= 3) return;
    _retryCount++;
    final delay = Duration(milliseconds: 1500 * _retryCount);
    _retryTimer = Timer(delay, () {
      _retryTimer = null;
      if (!_disposed && _roomId == targetRoomId) {
        unawaited(reconnect());
      }
    });
  }

  Future<void> reconnect() async {
    final rid = _roomId;
    final title = _roomTitle;
    final uid = _currentUserId;
    if (rid == null || uid <= 0) return;
    _retryTimer?.cancel();
    _retryTimer = null;
    await _joinInternal(
      roomId: rid,
      roomTitle: title,
      currentUserId: uid,
      preserveTimer: true,
    );
  }

  Future<void> join({
    required String roomId,
    required String roomTitle,
    required int currentUserId,
  }) async {
    final canonical = _canonicalRoomId(roomId);
    if (_roomId == canonical && _connState != 'reconnecting') return;
    _retryCount = 0;
    await _joinInternal(
      roomId: canonical,
      roomTitle: roomTitle,
      currentUserId: currentUserId,
      preserveTimer: false,
    );
  }

  Future<void> _joinInternal({
    required String roomId,
    required String roomTitle,
    required int currentUserId,
    required bool preserveTimer,
  }) async {
    final prevElapsed = preserveTimer ? _elapsedSecs : 0;
    final prevMuted = preserveTimer ? _muted : false;
    final prevSpeaker = preserveTimer ? _speakerOn : true;

    await leave();
    if (_disposed) return;

    final epoch = ++_joinEpoch;
    _roomId = roomId;
    _roomTitle = roomTitle;
    _currentUserId = currentUserId;
    _connState = 'connecting';
    _muted = prevMuted;
    _speakerOn = prevSpeaker;
    _elapsedSecs = prevElapsed;
    _error = null;
    _sfuRemoteDescSet = false;
    _sfuPendingIce.clear();
    _meshRemoteDescSet.clear();
    _meshPendingIce.clear();
    notifyListeners();

    // 1. Fetch server ICE & SFU/Mesh config
    try {
      final cfg = await api.get('/api/rtc/config');
      if (_disposed || epoch != _joinEpoch || _roomId != roomId) return;
      _mode = (cfg['mode'] ?? 'sfu').toString();
      if (cfg['ice_servers'] is List && (cfg['ice_servers'] as List).isNotEmpty) {
        _rtcConfig = {'iceServers': cfg['ice_servers']};
      } else {
        _rtcConfig = {'iceServers': _defaultIceServers};
      }
    } catch (_) {
      if (_disposed || epoch != _joinEpoch || _roomId != roomId) return;
      _mode = 'sfu';
      _rtcConfig = {'iceServers': _defaultIceServers};
    }

    // 2. Request microphone permission gracefully (listen-only fallback if denied)
    try {
      final micStatus = await Permission.microphone.request();
      if (_disposed || epoch != _joinEpoch || _roomId != roomId) return;
      if (micStatus.isGranted) {
        final stream = await navigator.mediaDevices.getUserMedia({
          'audio': {
            'echoCancellation': true,
            'noiseSuppression': true,
            'autoGainControl': true,
          },
          'video': false,
        });
        if (_disposed || epoch != _joinEpoch || _roomId != roomId) {
          for (final t in stream.getTracks()) {
            try {
              await t.stop();
            } catch (_) {}
          }
          try {
            await stream.dispose();
          } catch (_) {}
          return;
        }
        _localStream = stream;
        for (final track in _localStream!.getAudioTracks()) {
          track.enabled = !_muted;
        }
      } else {
        _error = '未授予麦克风权限（当前仅收听）';
      }
    } catch (_) {
      _error = '麦克风初始化失败（当前仅收听）';
    }

    if (_disposed || epoch != _joinEpoch || _roomId != roomId) {
      await _cleanupMedia();
      return;
    }

    try {
      await Helper.setSpeakerphoneOn(_speakerOn);
    } catch (_) {}

    if (_localStream != null) {
      await NativeBridge.startVoiceService(roomTitle);
    }
    if (_disposed || epoch != _joinEpoch || _roomId != roomId) {
      await _cleanupMedia();
      await NativeBridge.stopVoiceService();
      return;
    }

    // 3. Subscribe to signaling packets (serialized via _sigQueue to avoid concurrent SDP races)
    _wsSub?.cancel();
    _wsSub = ws.packets.listen((pkt) {
      _sigQueue = _sigQueue.then((_) => _handlePacket(pkt));
    });

    // 4. Start SFU or Mesh negotiation
    if (_mode == 'sfu') {
      try {
        final pc = await createPeerConnection(_rtcConfig);
        if (_disposed || epoch != _joinEpoch || _roomId != roomId) {
          try {
            await pc.close();
          } catch (_) {}
          return;
        }
        _sfuPc = pc;

        if (_localStream != null) {
          for (final track in _localStream!.getAudioTracks()) {
            await pc.addTrack(track, _localStream!);
          }
        } else {
          await pc.addTransceiver(
            kind: RTCRtpMediaType.RTCRtpMediaTypeAudio,
            init: RTCRtpTransceiverInit(direction: TransceiverDirection.RecvOnly),
          );
        }

        pc.onIceCandidate = (c) {
          if (c.candidate != null && _roomId == roomId && _sfuPc == pc) {
            ws.send('sfu.ice', {
              'room_id': roomId,
              'data': {
                'candidate': c.candidate,
                'sdpMid': c.sdpMid,
                'sdpMLineIndex': c.sdpMLineIndex,
              },
            });
          }
        };

        // Ensure remote audio tracks are actively enabled and audio route is applied on Android
        pc.onTrack = (event) {
          if (event.track.kind == 'audio') {
            event.track.enabled = true;
            Helper.setSpeakerphoneOn(_speakerOn).catchError((_) {});
          }
        };

        void markConnected() {
          if (_disposed || epoch != _joinEpoch || _roomId != roomId) return;
          _connectWatchdog?.cancel();
          _connectWatchdog = null;
          _disconnectedTimer?.cancel();
          _disconnectedTimer = null;
          _retryTimer?.cancel();
          _retryTimer = null;
          _retryCount = 0;
          if (_connState != 'connected') {
            _connState = 'connected';
            _startDurationTimer();
          }
          notifyListeners();
        }

        void markReconnecting({bool autoRetry = false}) {
          if (_disposed || epoch != _joinEpoch || _roomId != roomId) return;
          _connectWatchdog?.cancel();
          _connectWatchdog = null;
          _connState = 'reconnecting';
          _stopDurationTimer();
          if (autoRetry) {
            _disconnectedTimer?.cancel();
            _disconnectedTimer = null;
            _scheduleAutoReconnect(roomId);
          } else {
            _disconnectedTimer ??= Timer(const Duration(seconds: 6), () {
              _disconnectedTimer = null;
              if (!_disposed && epoch == _joinEpoch && _roomId == roomId && _connState != 'connected') {
                _scheduleAutoReconnect(roomId);
              }
            });
          }
          notifyListeners();
        }

        pc.onConnectionState = (st) {
          if (_disposed || epoch != _joinEpoch || _roomId != roomId) return;
          if (st == RTCPeerConnectionState.RTCPeerConnectionStateConnected) {
            markConnected();
          } else if (st == RTCPeerConnectionState.RTCPeerConnectionStateFailed) {
            markReconnecting(autoRetry: true);
          } else if (st == RTCPeerConnectionState.RTCPeerConnectionStateDisconnected) {
            markReconnecting(autoRetry: false);
          } else if (st == RTCPeerConnectionState.RTCPeerConnectionStateConnecting) {
            _connState = 'connecting';
            notifyListeners();
          }
        };

        // Many Android WebRTC builds fire onIceConnectionState reliably even when onConnectionState lags
        pc.onIceConnectionState = (st) {
          if (_disposed || epoch != _joinEpoch || _roomId != roomId) return;
          if (st == RTCIceConnectionState.RTCIceConnectionStateConnected ||
              st == RTCIceConnectionState.RTCIceConnectionStateCompleted) {
            markConnected();
          } else if (st == RTCIceConnectionState.RTCIceConnectionStateFailed) {
            markReconnecting(autoRetry: true);
          } else if (st == RTCIceConnectionState.RTCIceConnectionStateDisconnected) {
            markReconnecting(autoRetry: false);
          }
        };

        final offer = await pc.createOffer();
        if (_disposed || epoch != _joinEpoch || _roomId != roomId) {
          try {
            await pc.close();
          } catch (_) {}
          if (_sfuPc == pc) _sfuPc = null;
          return;
        }
        await pc.setLocalDescription(offer);
        if (_disposed || epoch != _joinEpoch || _roomId != roomId) {
          try {
            await pc.close();
          } catch (_) {}
          if (_sfuPc == pc) _sfuPc = null;
          return;
        }
        _connectWatchdog?.cancel();
        _connectWatchdog = Timer(const Duration(seconds: 18), () {
          if (!_disposed && epoch == _joinEpoch && _roomId == roomId && _connState == 'connecting') {
            markReconnecting(autoRetry: true);
          }
        });
        final sent = ws.send('sfu.join', {
          'room_id': roomId,
          'muted': _muted,
          'offer': {'type': offer.type, 'sdp': offer.sdp},
        });
        if (!sent) {
          markReconnecting(autoRetry: true);
        }
      } catch (e) {
        if (_disposed || epoch != _joinEpoch) return;
        _error = '语音房接入失败，请点击重连';
        _connState = 'reconnecting';
      }
    } else {
      _connState = 'connected';
      _startDurationTimer();
      ws.send('rtc.join', {'room_id': roomId, 'muted': _muted});
    }
    notifyListeners();
  }

  Future<void> _flushSfuPendingIce() async {
    final pc = _sfuPc;
    if (pc == null || !_sfuRemoteDescSet || _sfuPendingIce.isEmpty) return;
    final queued = List<RTCIceCandidate>.from(_sfuPendingIce);
    _sfuPendingIce.clear();
    for (final cand in queued) {
      if (_sfuPc != pc) break;
      try {
        await pc.addCandidate(cand);
      } catch (_) {}
    }
  }

  Future<void> _flushMeshPendingIce(int peerId) async {
    final pc = _meshPcs[peerId];
    final queued = _meshPendingIce.remove(peerId);
    if (pc == null || _meshRemoteDescSet[peerId] != true || queued == null || queued.isEmpty) return;
    for (final cand in queued) {
      if (_meshPcs[peerId] != pc) break;
      try {
        await pc.addCandidate(cand);
      } catch (_) {}
    }
  }

  Future<void> _handlePacket(WsPacket pkt) async {
    final rid = _roomId;
    if (rid == null) return;
    final p = pkt.payload;
    if (p is! Map<String, dynamic> || p['room_id'] != rid) return;

    try {
      if (pkt.type == 'sfu.answer' && _sfuPc != null && p['data'] is Map) {
        final d = p['data'] as Map;
        await _sfuPc!.setRemoteDescription(
          RTCSessionDescription(d['sdp']?.toString(), d['type']?.toString()),
        );
        _sfuRemoteDescSet = true;
        await _flushSfuPendingIce();
      } else if (pkt.type == 'sfu.offer' && _sfuPc != null && p['data'] is Map) {
        final d = p['data'] as Map;
        await _sfuPc!.setRemoteDescription(
          RTCSessionDescription(d['sdp']?.toString(), d['type']?.toString()),
        );
        _sfuRemoteDescSet = true;
        await _flushSfuPendingIce();
        if (_roomId != rid || _sfuPc == null) return;
        final ans = await _sfuPc!.createAnswer();
        await _sfuPc!.setLocalDescription(ans);
        if (_roomId == rid) {
          ws.send('sfu.answer', {
            'room_id': rid,
            'data': {'type': ans.type, 'sdp': ans.sdp},
          });
        }
      } else if (pkt.type == 'sfu.ice' && _sfuPc != null && p['data'] is Map) {
        final d = p['data'] as Map;
        final cand = RTCIceCandidate(
          d['candidate']?.toString(),
          d['sdpMid']?.toString(),
          d['sdpMLineIndex'] is num ? (d['sdpMLineIndex'] as num).toInt() : null,
        );
        if (!_sfuRemoteDescSet) {
          _sfuPendingIce.add(cand);
        } else {
          await _sfuPc!.addCandidate(cand);
        }
      } else if (pkt.type == 'rtc.joined' && p['peers'] is List) {
        for (final item in (p['peers'] as List)) {
          if (item is Map && item['user_id'] is num) {
            final uid = (item['user_id'] as num).toInt();
            if (uid != _currentUserId) {
              await _createMeshPc(rid, uid, true);
            }
          }
        }
      } else if (pkt.type == 'rtc.offer' && p['from_user_id'] is num) {
        final fromId = (p['from_user_id'] as num).toInt();
        if (fromId == _currentUserId) return;
        final pc = await _createMeshPc(rid, fromId, false);
        if (pc == null || _disposed || _roomId != rid) return;
        final d = p['data'] as Map;
        await pc.setRemoteDescription(RTCSessionDescription(d['sdp']?.toString(), d['type']?.toString()));
        if (_disposed || _roomId != rid) return;
        _meshRemoteDescSet[fromId] = true;
        await _flushMeshPendingIce(fromId);
        if (_disposed || _roomId != rid) return;
        final ans = await pc.createAnswer();
        if (_disposed || _roomId != rid) return;
        await pc.setLocalDescription(ans);
        if (_disposed || _roomId != rid) return;
        ws.send('rtc.answer', {
          'room_id': rid,
          'to_user_id': fromId,
          'data': {'type': ans.type, 'sdp': ans.sdp},
        });
      } else if (pkt.type == 'rtc.answer' && p['from_user_id'] is num) {
        final fromId = (p['from_user_id'] as num).toInt();
        final d = p['data'] as Map;
        final pc = _meshPcs[fromId];
        if (pc != null) {
          await pc.setRemoteDescription(
            RTCSessionDescription(d['sdp']?.toString(), d['type']?.toString()),
          );
          _meshRemoteDescSet[fromId] = true;
          await _flushMeshPendingIce(fromId);
        }
      } else if (pkt.type == 'rtc.ice' && p['from_user_id'] is num && p['data'] is Map) {
        final fromId = (p['from_user_id'] as num).toInt();
        final d = p['data'] as Map;
        final cand = RTCIceCandidate(
          d['candidate']?.toString(),
          d['sdpMid']?.toString(),
          d['sdpMLineIndex'] is num ? (d['sdpMLineIndex'] as num).toInt() : null,
        );
        final pc = _meshPcs[fromId];
        if (pc == null || _meshRemoteDescSet[fromId] != true) {
          (_meshPendingIce[fromId] ??= []).add(cand);
        } else {
          await pc.addCandidate(cand);
        }
      }
    } catch (_) {}
  }

  Future<RTCPeerConnection?> _createMeshPc(String rid, int peerId, bool initiator) async {
    final existing = _meshPcs[peerId];
    if (existing != null) return existing;
    final pc = await createPeerConnection(_rtcConfig);
    if (_disposed || _roomId != rid) {
      try {
        await pc.close();
      } catch (_) {}
      return null;
    }
    _meshPcs[peerId] = pc;
    if (_localStream != null) {
      for (final track in _localStream!.getAudioTracks()) {
        await pc.addTrack(track, _localStream!);
      }
    } else {
      await pc.addTransceiver(
        kind: RTCRtpMediaType.RTCRtpMediaTypeAudio,
        init: RTCRtpTransceiverInit(direction: TransceiverDirection.RecvOnly),
      );
    }
    pc.onTrack = (event) {
      if (event.track.kind == 'audio') {
        event.track.enabled = true;
        Helper.setSpeakerphoneOn(_speakerOn).catchError((_) {});
      }
    };
    pc.onIceCandidate = (c) {
      if (c.candidate != null && _roomId == rid) {
        ws.send('rtc.ice', {
          'room_id': rid,
          'to_user_id': peerId,
          'data': {
            'candidate': c.candidate,
            'sdpMid': c.sdpMid,
            'sdpMLineIndex': c.sdpMLineIndex,
          },
        });
      }
    };
    if (initiator) {
      final offer = await pc.createOffer();
      if (_disposed || _roomId != rid) return null;
      await pc.setLocalDescription(offer);
      if (_disposed || _roomId != rid) return null;
      ws.send('rtc.offer', {
        'room_id': rid,
        'to_user_id': peerId,
        'data': {'type': offer.type, 'sdp': offer.sdp},
      });
    }
    return pc;
  }

  void toggleMute() {
    if (_roomId == null) return;
    _muted = !_muted;
    for (final track in _localStream?.getAudioTracks() ?? const []) {
      track.enabled = !_muted;
    }
    ws.send(_mode == 'sfu' ? 'sfu.state' : 'rtc.state', {
      'room_id': _roomId,
      'muted': _muted,
      if (_muted) 'speaking': false,
    });
    notifyListeners();
  }

  Future<void> toggleSpeaker() async {
    if (_roomId == null) return;
    _speakerOn = !_speakerOn;
    try {
      await Helper.setSpeakerphoneOn(_speakerOn);
    } catch (_) {}
    notifyListeners();
  }

  Future<void> leave() async {
    _joinEpoch++;
    final rid = _roomId;
    _roomId = null;
    _roomTitle = '';
    _connState = 'idle';
    _elapsedSecs = 0;
    _error = null;
    _sfuRemoteDescSet = false;
    _sfuPendingIce.clear();
    _meshRemoteDescSet.clear();
    _meshPendingIce.clear();
    _connectWatchdog?.cancel();
    _connectWatchdog = null;
    _disconnectedTimer?.cancel();
    _disconnectedTimer = null;
    _retryTimer?.cancel();
    _retryTimer = null;
    _stopDurationTimer();
    _wsSub?.cancel();
    _wsSub = null;
    if (rid != null) {
      ws.send(_mode == 'sfu' ? 'sfu.leave' : 'rtc.leave', {'room_id': rid});
    }
    await _cleanupMedia();
    await NativeBridge.stopVoiceService();
    notifyListeners();
  }

  Future<void> _cleanupMedia() async {
    final sfu = _sfuPc;
    _sfuPc = null;
    try {
      await sfu?.close();
    } catch (_) {}
    for (final pc in _meshPcs.values) {
      try {
        await pc.close();
      } catch (_) {}
    }
    _meshPcs.clear();
    final ls = _localStream;
    _localStream = null;
    if (ls != null) {
      for (final t in ls.getTracks()) {
        try {
          await t.stop();
        } catch (_) {}
      }
      try {
        await ls.dispose();
      } catch (_) {}
    }
  }

  @override
  void dispose() {
    _disposed = true;
    _joinEpoch++;
    _connectWatchdog?.cancel();
    _disconnectedTimer?.cancel();
    _retryTimer?.cancel();
    _stopDurationTimer();
    leave();
    super.dispose();
  }
}
