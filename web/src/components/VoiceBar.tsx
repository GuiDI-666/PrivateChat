import React, { useEffect, useRef, useState } from 'react';
import {
  Mic,
  MicOff,
  PhoneOff,
  Radio,
  RefreshCw,
  SlidersHorizontal,
  Volume2,
  VolumeX,
} from 'lucide-react';
import { chatService, wsClient, type WSPacket } from '../services';
import type { User, VoicePeer } from '../types';
import { Avatar } from './Avatar';

interface VoiceBarProps {
  roomId: string;
  roomTitle: string;
  currentUser: User;
  peers: VoicePeer[];
  onLeave: () => void;
  onJumpToRoom?: () => void;
}

const DEFAULT_ICE_SERVERS: RTCIceServer[] = [
  {
    urls: [
      'stun:stun.miwifi.com:3478',
      'stun:stun.qq.com:3478',
      'stun:stun.cloudflare.com:3478',
      'stun:stun.l.google.com:19302',
    ],
  },
];

function buildAudioConstraints(deviceId: string): MediaTrackConstraints {
  return {
    ...(deviceId ? { deviceId: { exact: deviceId } } : {}),
    echoCancellation: true,
    noiseSuppression: true,
    autoGainControl: true,
  };
}

function formatCallDuration(secs: number): string {
  const m = Math.floor(secs / 60);
  const s = secs % 60;
  return `${String(m).padStart(2, '0')}:${String(s).padStart(2, '0')}`;
}

export const VoiceBar: React.FC<VoiceBarProps> = ({
  roomId,
  roomTitle,
  currentUser,
  peers,
  onLeave,
  onJumpToRoom,
}) => {
  const [muted, setMuted] = useState(false);
  const [deafened, setDeafened] = useState(false);
  const [pttMode, setPttMode] = useState(false);
  const [pttPressed, setPttPressed] = useState(false);
  const [speaking, setSpeaking] = useState(false);
  const [micError, setMicError] = useState('');
  const [voiceMode, setVoiceMode] = useState<'sfu' | 'mesh'>('sfu');
  const [connState, setConnState] = useState<'connecting' | 'connected' | 'reconnecting'>('connecting');
  const [elapsedSecs, setElapsedSecs] = useState(0);
  const [reconnectNonce, setReconnectNonce] = useState(0);
  const [showDevices, setShowDevices] = useState(false);
  const [mics, setMics] = useState<MediaDeviceInfo[]>([]);
  const [selectedMic, setSelectedMic] = useState('');
  const [peerVolumes, setPeerVolumes] = useState<Record<string, number>>({});

  const localStreamRef = useRef<MediaStream | null>(null);
  const sfuPCRef = useRef<RTCPeerConnection | null>(null);
  const sfuRemoteDescSetRef = useRef(false);
  const sfuPendingIceRef = useRef<RTCIceCandidateInit[]>([]);
  const meshPCsRef = useRef<Map<number, RTCPeerConnection>>(new Map());
  const meshRemoteDescSetRef = useRef<Map<number, boolean>>(new Map());
  const meshPendingIceRef = useRef<Map<number, RTCIceCandidateInit[]>>(new Map());
  const rtcCfgRef = useRef<RTCConfiguration>({ iceServers: DEFAULT_ICE_SERVERS });
  const audiosRef = useRef<Map<string, HTMLAudioElement>>(new Map());
  const audioCtxRef = useRef<AudioContext | null>(null);
  const rafRef = useRef<number | null>(null);
  const retryTimerRef = useRef<number | null>(null);
  const retryCountRef = useRef(0);
  const speakingRef = useRef(false);
  const modeRef = useRef<'sfu' | 'mesh'>('sfu');
  const mutedRef = useRef(false);
  mutedRef.current = muted;
  const deafenedRef = useRef(false);
  deafenedRef.current = deafened;
  const volumeRef = useRef(1);
  volumeRef.current = peerVolumes.all ?? 1;
  const pttModeRef = useRef(false);
  pttModeRef.current = pttMode;
  const pttPressedRef = useRef(false);
  pttPressedRef.current = pttPressed;
  const selectedMicRef = useRef(selectedMic);
  selectedMicRef.current = selectedMic;
  const mountedRef = useRef(true);
  const activeRoomRef = useRef(roomId);
  activeRoomRef.current = roomId;
  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
    };
  }, []);

  // Call duration timer (starts once media is connected)
  useEffect(() => {
    setElapsedSecs(0);
  }, [roomId]);

  useEffect(() => {
    if (connState !== 'connected') return;
    const tid = window.setInterval(() => setElapsedSecs((s) => s + 1), 1000);
    return () => window.clearInterval(tid);
  }, [connState]);

  const setupAnalyser = (stream: MediaStream, isActive: () => boolean) => {
    if (rafRef.current) {
      cancelAnimationFrame(rafRef.current);
      rafRef.current = null;
    }
    audioCtxRef.current?.close().catch(() => {});
    try {
      const ctx = new AudioContext();
      ctx.resume().catch(() => {});
      audioCtxRef.current = ctx;
      const src = ctx.createMediaStreamSource(stream);
      const analyser = ctx.createAnalyser();
      analyser.fftSize = 256;
      src.connect(analyser);
      const buf = new Uint8Array(analyser.frequencyBinCount);
      let lastSent = 0;
      const tick = () => {
        if (!isActive()) return;
        analyser.getByteFrequencyData(buf);
        let sum = 0;
        for (let i = 0; i < buf.length; i++) sum += buf[i];
        const avg = sum / buf.length;
        const hasEnabled = Boolean(localStreamRef.current?.getAudioTracks().some((t) => t.enabled));
        const isTalk = avg > 20 && hasEnabled;
        const now = Date.now();
        if (isTalk !== speakingRef.current && now - lastSent > 220) {
          speakingRef.current = isTalk;
          lastSent = now;
          setSpeaking(isTalk);
          wsClient.send(modeRef.current === 'sfu' ? 'sfu.state' : 'rtc.state', { room_id: roomId, speaking: isTalk });
        }
        rafRef.current = requestAnimationFrame(tick);
      };
      rafRef.current = requestAnimationFrame(tick);
    } catch {
      // Ignore AudioContext restriction errors
    }
  };

  // Apply Push-to-Talk (Space key when not typing in an input) + auto-release on window blur
  useEffect(() => {
    if (!pttMode) {
      localStreamRef.current?.getAudioTracks().forEach((t) => { t.enabled = !muted; });
      return;
    }
    localStreamRef.current?.getAudioTracks().forEach((t) => { t.enabled = pttPressedRef.current; });
    const releasePtt = () => {
      if (!pttPressedRef.current) return;
      pttPressedRef.current = false;
      setPttPressed(false);
      localStreamRef.current?.getAudioTracks().forEach((t) => { t.enabled = false; });
      wsClient.send(modeRef.current === 'sfu' ? 'sfu.state' : 'rtc.state', { room_id: roomId, muted: true, speaking: false });
    };
    const down = (e: KeyboardEvent) => {
      const el = e.target as HTMLElement | null;
      const tag = el?.tagName;
      if (tag === 'INPUT' || tag === 'TEXTAREA' || el?.isContentEditable || e.code !== 'Space' || e.repeat) return;
      e.preventDefault();
      if (pttPressedRef.current) return;
      pttPressedRef.current = true;
      setPttPressed(true);
      localStreamRef.current?.getAudioTracks().forEach((t) => { t.enabled = true; });
      wsClient.send(modeRef.current === 'sfu' ? 'sfu.state' : 'rtc.state', { room_id: roomId, muted: false });
    };
    const up = (e: KeyboardEvent) => {
      if (e.code === 'Space') releasePtt();
    };
    window.addEventListener('keydown', down);
    window.addEventListener('keyup', up);
    window.addEventListener('blur', releasePtt);
    return () => {
      window.removeEventListener('keydown', down);
      window.removeEventListener('keyup', up);
      window.removeEventListener('blur', releasePtt);
    };
  }, [pttMode, muted, roomId]);

  // Hot-switch microphone via sender.replaceTrack WITHOUT dropping or re-creating the voice room
  const handleMicChange = async (deviceId: string) => {
    setSelectedMic(deviceId);
    if (!sfuPCRef.current && meshPCsRef.current.size === 0) return;
    const expectedRoom = activeRoomRef.current;
    try {
      const nextStream = await navigator.mediaDevices.getUserMedia({
        audio: buildAudioConstraints(deviceId),
      });
      if (!mountedRef.current || activeRoomRef.current !== expectedRoom || (!sfuPCRef.current && meshPCsRef.current.size === 0)) {
        nextStream.getTracks().forEach((t) => t.stop());
        return;
      }
      const nextTrack = nextStream.getAudioTracks()[0];
      if (!nextTrack) {
        nextStream.getTracks().forEach((t) => t.stop());
        return;
      }
      nextTrack.enabled = pttModeRef.current ? pttPressedRef.current : !mutedRef.current;

      const replaceOnPC = async (pc: RTCPeerConnection | null) => {
        if (!pc) return;
        const sender = pc.getSenders().find((s) => s.track?.kind === 'audio' || !s.track);
        if (sender) {
          await sender.replaceTrack(nextTrack);
        }
      };

      await replaceOnPC(sfuPCRef.current);
      for (const pc of meshPCsRef.current.values()) {
        await replaceOnPC(pc);
      }

      if (!mountedRef.current || activeRoomRef.current !== expectedRoom) {
        nextStream.getTracks().forEach((t) => t.stop());
        return;
      }
      const prevStream = localStreamRef.current;
      localStreamRef.current = nextStream;
      prevStream?.getTracks().forEach((t) => t.stop());
      setMicError('');
      setupAnalyser(nextStream, () => mountedRef.current && localStreamRef.current === nextStream);
    } catch {
      if (mountedRef.current) setMicError('切换麦克风失败，已保持原设备');
    }
  };

  useEffect(() => {
    let active = true;
    setConnState('connecting');
    setMicError('');
    sfuRemoteDescSetRef.current = false;
    sfuPendingIceRef.current = [];
    meshRemoteDescSetRef.current.clear();
    meshPendingIceRef.current.clear();

    const clearRetryTimer = () => {
      if (retryTimerRef.current) {
        window.clearTimeout(retryTimerRef.current);
        retryTimerRef.current = null;
      }
    };

    let connectWatchdog: number | null = null;
    const clearConnectWatchdog = () => {
      if (connectWatchdog !== null) {
        window.clearTimeout(connectWatchdog);
        connectWatchdog = null;
      }
    };

    let disconnectedTimer: number | null = null;
    const clearDisconnectedTimer = () => {
      if (disconnectedTimer !== null) {
        window.clearTimeout(disconnectedTimer);
        disconnectedTimer = null;
      }
    };

    const scheduleAutoReconnect = () => {
      if (!active || retryTimerRef.current || retryCountRef.current >= 3) return;
      retryCountRef.current += 1;
      const delayMs = 1500 * retryCountRef.current;
      retryTimerRef.current = window.setTimeout(() => {
        retryTimerRef.current = null;
        if (active) setReconnectNonce((n) => n + 1);
      }, delayMs);
    };

    let unlockListening = false;
    const resumePendingAudio = () => {
      unlockListening = false;
      window.removeEventListener('pointerdown', resumePendingAudio);
      window.removeEventListener('keydown', resumePendingAudio);
      audiosRef.current.forEach((el) => {
        el.play().catch(() => {});
      });
    };

    const attachAudio = (key: string, stream: MediaStream, track?: MediaStreamTrack) => {
      let audio = audiosRef.current.get(key);
      if (!audio) {
        audio = document.createElement('audio');
        audio.autoplay = true;
        audio.setAttribute('playsinline', 'true');
        audiosRef.current.set(key, audio);
      }
      audio.srcObject = stream;
      audio.muted = deafenedRef.current;
      audio.volume = volumeRef.current;
      audio.play().catch(() => {
        if (active && !unlockListening) {
          unlockListening = true;
          window.addEventListener('pointerdown', resumePendingAudio, { once: true });
          window.addEventListener('keydown', resumePendingAudio, { once: true });
        }
      });
      if (track) {
        track.onended = () => {
          const el = audiosRef.current.get(key);
          if (el) {
            el.srcObject = null;
            audiosRef.current.delete(key);
          }
        };
      }
    };

    const flushSfuPendingIce = async () => {
      const pc = sfuPCRef.current;
      if (!pc || !sfuRemoteDescSetRef.current || sfuPendingIceRef.current.length === 0) return;
      const queued = sfuPendingIceRef.current.splice(0, sfuPendingIceRef.current.length);
      for (const cand of queued) {
        if (!active || !sfuPCRef.current) break;
        try {
          await pc.addIceCandidate(new RTCIceCandidate(cand));
        } catch {
          // ignore stale candidate
        }
      }
    };

    const flushMeshPendingIce = async (peerId: number) => {
      const pc = meshPCsRef.current.get(peerId);
      const queued = meshPendingIceRef.current.get(peerId);
      if (!pc || !meshRemoteDescSetRef.current.get(peerId) || !queued?.length) return;
      meshPendingIceRef.current.delete(peerId);
      for (const cand of queued) {
        if (!active) break;
        try {
          await pc.addIceCandidate(new RTCIceCandidate(cand));
        } catch {
          // ignore stale candidate
        }
      }
    };

    const start = async () => {
      let rtcCfg: RTCConfiguration = { iceServers: DEFAULT_ICE_SERVERS };
      let mode: 'sfu' | 'mesh' = 'sfu';
      try {
        const cfg = await chatService.getRTCConfig();
        mode = cfg.mode || 'sfu';
        if (cfg.ice_servers?.length) rtcCfg = { iceServers: cfg.ice_servers };
      } catch {
        // default domestic STUN servers
      }
      if (!active) return;
      rtcCfgRef.current = rtcCfg;
      setVoiceMode(mode);
      modeRef.current = mode;

      // Capture microphone first so enumerateDevices returns human-readable labels
      try {
        const stream = await navigator.mediaDevices.getUserMedia({
          audio: buildAudioConstraints(selectedMicRef.current),
        });
        if (!active) {
          stream.getTracks().forEach((t) => t.stop());
          return;
        }
        localStreamRef.current = stream;
        const enabledNow = pttModeRef.current ? pttPressedRef.current : !mutedRef.current;
        stream.getAudioTracks().forEach((t) => { t.enabled = enabledNow; });
        setupAnalyser(stream, () => active && localStreamRef.current === stream);
      } catch {
        setMicError('未检测到麦克风权限（仍可收听）');
      }

      try {
        const devs = await navigator.mediaDevices.enumerateDevices();
        if (active) setMics(devs.filter((d) => d.kind === 'audioinput'));
      } catch {
        // ignore
      }

      if (!active) return;

      if (mode === 'sfu') {
        try {
          const pc = new RTCPeerConnection(rtcCfg);
          sfuPCRef.current = pc;
          if (localStreamRef.current) {
            localStreamRef.current.getTracks().forEach((t) => pc.addTrack(t, localStreamRef.current!));
          } else {
            pc.addTransceiver('audio', { direction: 'recvonly' });
          }
          pc.onicecandidate = (e) => {
            if (e.candidate && active) wsClient.send('sfu.ice', { room_id: roomId, data: e.candidate.toJSON() });
          };
          const syncState = () => {
            if (!active) return;
            const cs = pc.connectionState;
            const ics = pc.iceConnectionState;
            if (cs === 'connected' || ics === 'connected' || ics === 'completed') {
              clearConnectWatchdog();
              clearDisconnectedTimer();
              clearRetryTimer();
              retryCountRef.current = 0;
              setConnState('connected');
            } else if (cs === 'failed' || ics === 'failed') {
              clearConnectWatchdog();
              clearDisconnectedTimer();
              setConnState('reconnecting');
              scheduleAutoReconnect();
            } else if (cs === 'disconnected' || ics === 'disconnected') {
              setConnState('reconnecting');
              if (disconnectedTimer === null) {
                disconnectedTimer = window.setTimeout(() => {
                  disconnectedTimer = null;
                  if (!active || sfuPCRef.current !== pc) return;
                  if (pc.connectionState !== 'connected' && pc.iceConnectionState !== 'connected' && pc.iceConnectionState !== 'completed') {
                    scheduleAutoReconnect();
                  }
                }, 6000);
              }
            } else {
              setConnState('connecting');
            }
          };
          pc.onconnectionstatechange = syncState;
          pc.oniceconnectionstatechange = syncState;
          pc.ontrack = (e) => {
            const stream = e.streams[0] || new MediaStream([e.track]);
            attachAudio(stream.id || e.track.id, stream, e.track);
          };
          const offer = await pc.createOffer();
          if (!active) {
            pc.close();
            if (sfuPCRef.current === pc) sfuPCRef.current = null;
            return;
          }
          await pc.setLocalDescription(offer);
          if (!active) {
            pc.close();
            if (sfuPCRef.current === pc) sfuPCRef.current = null;
            return;
          }
          clearConnectWatchdog();
          connectWatchdog = window.setTimeout(() => {
            connectWatchdog = null;
            if (!active || sfuPCRef.current !== pc) return;
            if (pc.connectionState !== 'connected' && pc.iceConnectionState !== 'connected' && pc.iceConnectionState !== 'completed') {
              setConnState('reconnecting');
              scheduleAutoReconnect();
            }
          }, 18_000);
          const sent = wsClient.send('sfu.join', {
            room_id: roomId,
            muted: pttModeRef.current ? !pttPressedRef.current : mutedRef.current,
            offer,
          });
          if (!sent) {
            clearConnectWatchdog();
            setConnState('reconnecting');
            scheduleAutoReconnect();
          }
        } catch {
          setMicError('语音连接初始化失败，请点击重连');
          setConnState('reconnecting');
        }
      } else {
        setConnState('connected');
        wsClient.send('rtc.join', {
          room_id: roomId,
          muted: pttModeRef.current ? !pttPressedRef.current : mutedRef.current,
        });
      }
    };

    const createMeshPC = (peerId: number, initiator: boolean) => {
      let pc = meshPCsRef.current.get(peerId);
      if (pc) return pc;
      pc = new RTCPeerConnection(rtcCfgRef.current);
      meshPCsRef.current.set(peerId, pc);
      if (localStreamRef.current) {
        localStreamRef.current.getTracks().forEach((t) => pc!.addTrack(t, localStreamRef.current!));
      } else {
        pc.addTransceiver('audio', { direction: 'recvonly' });
      }
      pc.onicecandidate = (e) => {
        if (e.candidate && active) wsClient.send('rtc.ice', { room_id: roomId, to_user_id: peerId, data: e.candidate.toJSON() });
      };
      pc.ontrack = (e) => {
        const stream = e.streams[0] || new MediaStream([e.track]);
        attachAudio(String(peerId), stream, e.track);
      };
      if (initiator) {
        pc.createOffer()
          .then((o) => {
            if (!active) return null;
            return pc!.setLocalDescription(o).then(() => o);
          })
          .then((o) => {
            if (o && active) wsClient.send('rtc.offer', { room_id: roomId, to_user_id: peerId, data: o });
          })
          .catch(() => {});
      }
      return pc;
    };

    // Serialize incoming async signaling packets so rapid SDP renegotiation never races setRemoteDescription
    let sigChain: Promise<void> = Promise.resolve();
    const unsub = wsClient.onPacket((pkt: WSPacket) => {
      if (!active) return;
      const p = pkt.payload;
      if (!p || p.room_id !== roomId) return;

      sigChain = sigChain.then(async () => {
        if (!active) return;
        try {
          if (pkt.type === 'sfu.answer' && sfuPCRef.current) {
            await sfuPCRef.current.setRemoteDescription(new RTCSessionDescription(p.data));
            sfuRemoteDescSetRef.current = true;
            await flushSfuPendingIce();
          } else if (pkt.type === 'sfu.offer' && sfuPCRef.current) {
            await sfuPCRef.current.setRemoteDescription(new RTCSessionDescription(p.data));
            sfuRemoteDescSetRef.current = true;
            await flushSfuPendingIce();
            if (!active || !sfuPCRef.current) return;
            const ans = await sfuPCRef.current.createAnswer();
            await sfuPCRef.current.setLocalDescription(ans);
            if (active) wsClient.send('sfu.answer', { room_id: roomId, data: ans });
          } else if (pkt.type === 'sfu.ice' && sfuPCRef.current && p.data) {
            if (!sfuRemoteDescSetRef.current) {
              sfuPendingIceRef.current.push(p.data);
            } else {
              await sfuPCRef.current.addIceCandidate(new RTCIceCandidate(p.data));
            }
          } else if (pkt.type === 'rtc.joined') {
            (p.peers || []).forEach((peer: VoicePeer) => {
              if (peer.user_id !== currentUser.id) createMeshPC(peer.user_id, true);
            });
          } else if (pkt.type === 'rtc.offer' && p.from_user_id !== currentUser.id) {
            const pc = createMeshPC(p.from_user_id, false);
            await pc.setRemoteDescription(new RTCSessionDescription(p.data));
            meshRemoteDescSetRef.current.set(p.from_user_id, true);
            await flushMeshPendingIce(p.from_user_id);
            if (!active) return;
            const ans = await pc.createAnswer();
            await pc.setLocalDescription(ans);
            if (active) wsClient.send('rtc.answer', { room_id: roomId, to_user_id: p.from_user_id, data: ans });
          } else if (pkt.type === 'rtc.answer' && p.from_user_id !== currentUser.id) {
            const pc = meshPCsRef.current.get(p.from_user_id);
            if (pc) {
              await pc.setRemoteDescription(new RTCSessionDescription(p.data));
              meshRemoteDescSetRef.current.set(p.from_user_id, true);
              await flushMeshPendingIce(p.from_user_id);
            }
          } else if (pkt.type === 'rtc.ice' && p.from_user_id !== currentUser.id && p.data) {
            const pc = meshPCsRef.current.get(p.from_user_id);
            if (!pc || !meshRemoteDescSetRef.current.get(p.from_user_id)) {
              const list = meshPendingIceRef.current.get(p.from_user_id) || [];
              list.push(p.data);
              meshPendingIceRef.current.set(p.from_user_id, list);
            } else {
              await pc.addIceCandidate(new RTCIceCandidate(p.data));
            }
          }
        } catch {
          // Ignore transient signaling errors during teardown/reconnect
        }
      });
    });

    start();

    return () => {
      active = false;
      clearConnectWatchdog();
      clearDisconnectedTimer();
      clearRetryTimer();
      window.removeEventListener('pointerdown', resumePendingAudio);
      window.removeEventListener('keydown', resumePendingAudio);
      unsub();
      if (rafRef.current) {
        cancelAnimationFrame(rafRef.current);
        rafRef.current = null;
      }
      audioCtxRef.current?.close().catch(() => {});
      audioCtxRef.current = null;
      localStreamRef.current?.getTracks().forEach((t) => t.stop());
      localStreamRef.current = null;
      sfuPCRef.current?.close();
      sfuPCRef.current = null;
      sfuRemoteDescSetRef.current = false;
      sfuPendingIceRef.current = [];
      meshPCsRef.current.forEach((pc) => pc.close());
      meshPCsRef.current.clear();
      meshRemoteDescSetRef.current.clear();
      meshPendingIceRef.current.clear();
      audiosRef.current.forEach((a) => { a.srcObject = null; });
      audiosRef.current.clear();
      wsClient.send(modeRef.current === 'sfu' ? 'sfu.leave' : 'rtc.leave', { room_id: roomId });
    };
  }, [roomId, currentUser.id, reconnectNonce]);

  useEffect(() => {
    audiosRef.current.forEach((a) => { a.muted = deafened; });
  }, [deafened]);

  const setGlobalVolume = (vol: number) => {
    setPeerVolumes({ all: vol });
    audiosRef.current.forEach((a) => { a.volume = vol; });
  };

  const toggleMute = () => {
    const next = !muted;
    setMuted(next);
    if (!pttMode) localStreamRef.current?.getAudioTracks().forEach((t) => { t.enabled = !next; });
    wsClient.send(modeRef.current === 'sfu' ? 'sfu.state' : 'rtc.state', { room_id: roomId, muted: next, speaking: false });
  };

  const isDM = roomId.startsWith('dm:');
  const waitingPeer = isDM && peers.length <= 1;
  const statusText =
    connState === 'connecting'
      ? '连接中…'
      : connState === 'reconnecting'
      ? '音频重连中…'
      : waitingPeer
      ? `等待对方接听 · ${formatCallDuration(elapsedSecs)}`
      : `${voiceMode === 'sfu' ? '语音通话' : '直连语音'} · ${formatCallDuration(elapsedSecs)}`;

  return (
    <div
      className="px-4 py-2 border-b flex flex-col gap-2 shrink-0"
      style={{ background: 'var(--bg-active)', borderColor: 'var(--border-subtle)' }}
    >
      <div className="flex items-center gap-3 flex-wrap">
        <div className="flex items-center gap-2 min-w-0">
          <Radio size={14} style={{ color: speaking ? '#16a34a' : 'var(--brand)' }} />
          {onJumpToRoom ? (
            <button
              type="button"
              onClick={onJumpToRoom}
              className="text-xs font-semibold truncate border-0 bg-transparent p-0 cursor-pointer text-inherit hover:underline"
              title="回到该语音所在会话"
            >
              {roomTitle}
            </button>
          ) : (
            <span className="text-xs font-semibold truncate">{roomTitle}</span>
          )}
          <span
            className="text-[10px] px-1.5 py-0.5 rounded font-medium tabular-nums shrink-0"
            style={{
              background: 'var(--bg-elevated)',
              color: connState === 'reconnecting' ? 'var(--warn)' : connState === 'connected' ? 'var(--ok)' : 'var(--brand)',
            }}
          >
            {statusText}
          </span>
          {connState === 'reconnecting' && (
            <button
              type="button"
              onClick={() => {
                retryCountRef.current = 0;
                setReconnectNonce((n) => n + 1);
              }}
              className="btn-ghost py-0.5 px-1.5 text-[10px] inline-flex items-center gap-1"
              title="手动重连语音通道"
            >
              <RefreshCw size={10} />重连
            </button>
          )}
          {micError && <span className="text-[11px]" style={{ color: 'var(--warn)' }}>({micError})</span>}
        </div>

        <div className="flex items-center gap-2 flex-1 min-w-0 overflow-x-auto">
          {peers.map((p) => (
            <div
              key={p.user_id}
              className="flex items-center gap-1.5 px-2 py-0.5 rounded-full text-xs shrink-0"
              style={{
                background: 'var(--bg-elevated)',
                boxShadow: p.speaking ? '0 0 0 2px #22c55e' : 'none',
              }}
            >
              <Avatar name={p.nickname} url={p.avatar_url} size={20} seed={p.user_id} />
              <span className="max-w-[80px] truncate">{p.nickname}</span>
              {p.muted && <MicOff size={11} style={{ color: 'var(--danger)' }} />}
            </div>
          ))}
        </div>

        <div className="flex items-center gap-1.5 shrink-0">
          <button
            type="button"
            onClick={() => {
              const next = !pttMode;
              setPttMode(next);
              setPttPressed(false);
              wsClient.send(modeRef.current === 'sfu' ? 'sfu.state' : 'rtc.state', {
                room_id: roomId,
                muted: next ? true : muted,
                speaking: false,
              });
            }}
            className="btn-ghost py-1 px-2 text-[11px]"
            style={pttMode ? { color: 'var(--brand)', borderColor: 'var(--brand)' } : undefined}
            title="按住空格键说话 (Push-to-Talk)"
          >
            {pttMode ? (pttPressed ? '说话中(Space)' : '按住Space说话') : '自由麦'}
          </button>
          <button type="button" onClick={toggleMute} className="btn-ghost p-1.5" title={muted ? '开麦' : '闭麦'}>
            {muted ? <MicOff size={15} style={{ color: 'var(--danger)' }} /> : <Mic size={15} />}
          </button>
          <button type="button" onClick={() => setDeafened((v) => !v)} className="btn-ghost p-1.5" title={deafened ? '恢复听筒' : '静音听筒'}>
            {deafened ? <VolumeX size={15} style={{ color: 'var(--danger)' }} /> : <Volume2 size={15} />}
          </button>
          <button type="button" onClick={() => setShowDevices((v) => !v)} className="btn-ghost p-1.5" title="设备与音量">
            <SlidersHorizontal size={15} />
          </button>
          <button
            type="button"
            onClick={onLeave}
            className="flex items-center gap-1 px-2.5 py-1.5 rounded-lg text-xs font-medium text-white border-0 cursor-pointer"
            style={{ background: 'var(--danger)' }}
          >
            <PhoneOff size={13} />挂断
          </button>
        </div>
      </div>

      {showDevices && (
        <div className="flex items-center gap-4 text-[11px] flex-wrap pt-1 border-t" style={{ borderColor: 'var(--border-subtle)' }}>
          <label className="flex items-center gap-1.5">
            <span>麦克风：</span>
            <select
              className="pc-input py-1 px-2 text-[11px] w-auto"
              value={selectedMic}
              onChange={(e) => handleMicChange(e.target.value)}
            >
              <option value="">系统默认</option>
              {mics.map((m) => (
                <option key={m.deviceId} value={m.deviceId}>{m.label || '麦克风设备'}</option>
              ))}
            </select>
          </label>
          <label className="flex items-center gap-1.5">
            <span>接收音量：</span>
            <input
              type="range"
              min={0}
              max={1}
              step={0.05}
              value={peerVolumes.all ?? 1}
              onChange={(e) => setGlobalVolume(Number(e.target.value))}
            />
            <span>{Math.round((peerVolumes.all ?? 1) * 100)}%</span>
          </label>
          <span style={{ color: 'var(--text-muted)' }}>已启用回声消除与智能降噪 · 切换麦克风不断线</span>
        </div>
      )}
    </div>
  );
};
