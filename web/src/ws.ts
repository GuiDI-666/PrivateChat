import { buildWSURL, getToken } from './api';

export interface WSPacket {
  type: string;
  id?: string;
  ts: number;
  payload?: any;
}

export class WSClient {
  private ws: WebSocket | null = null;
  private retryDelay = 1000;
  private retryTimer: number | null = null;
  private pingTimer: number | null = null;
  private pongWatchdog: number | null = null;
  private lastActivityAt = 0;
  private stopped = false;
  private listeners = new Set<(pkt: WSPacket) => void>();
  private statusListeners = new Set<(connected: boolean) => void>();
  public connected = false;

  connect() {
    this.stopped = false;
    if (this.retryTimer) {
      window.clearTimeout(this.retryTimer);
      this.retryTimer = null;
    }
    this.retryDelay = 1000;
    this.openSocket();
  }

  reconnectNow() {
    if (this.stopped) return;
    if (this.ws && this.ws.readyState === WebSocket.OPEN) return;
    this.connect();
  }

  /** Called when window regains focus or returns from sleep to detect stale half-open sockets */
  checkAlive() {
    if (this.stopped) return;
    if (!this.ws || this.ws.readyState !== WebSocket.OPEN) {
      this.reconnectNow();
      return;
    }
    const idleMs = Date.now() - this.lastActivityAt;
    if (idleMs > 65_000) {
      // Half-open zombie connection: force close to trigger immediate reconnect
      this.ws.close();
    } else if (idleMs > 28_000) {
      this.send('sys.ping', {});
      this.armPongWatchdog(this.ws);
    }
  }

  private clearPongWatchdog() {
    if (this.pongWatchdog !== null) {
      window.clearTimeout(this.pongWatchdog);
      this.pongWatchdog = null;
    }
  }

  private armPongWatchdog(sock: WebSocket) {
    this.clearPongWatchdog();
    this.pongWatchdog = window.setTimeout(() => {
      this.pongWatchdog = null;
      if (this.ws === sock && !this.stopped) {
        sock.close();
      }
    }, 5000);
  }

  disconnect() {
    this.stopped = true;
    this.clearPongWatchdog();
    if (this.retryTimer) window.clearTimeout(this.retryTimer);
    if (this.pingTimer) window.clearInterval(this.pingTimer);
    this.retryTimer = null;
    this.pingTimer = null;
    if (this.ws) {
      const old = this.ws;
      this.ws = null;
      old.onopen = null;
      old.onmessage = null;
      old.onclose = null;
      old.onerror = null;
      old.close();
    }
    this.setConnected(false);
  }

  onPacket(fn: (pkt: WSPacket) => void) {
    this.listeners.add(fn);
    return () => { this.listeners.delete(fn); };
  }

  onStatus(fn: (connected: boolean) => void) {
    this.statusListeners.add(fn);
    fn(this.connected);
    return () => { this.statusListeners.delete(fn); };
  }

  send(type: string, payload?: any, id?: string): boolean {
    if (!this.ws || this.ws.readyState !== WebSocket.OPEN) return false;
    const pkt: WSPacket = {
      type,
      id: id || `p_${Date.now()}_${Math.random().toString(36).slice(2, 8)}`,
      ts: Date.now(),
      payload,
    };
    try {
      this.ws.send(JSON.stringify(pkt));
      return true;
    } catch {
      return false;
    }
  }

  private setConnected(val: boolean) {
    if (this.connected !== val) {
      this.connected = val;
      this.statusListeners.forEach((fn) => fn(val));
    }
  }

  private openSocket() {
    if (this.stopped) return;
    if (this.ws) {
      const prev = this.ws;
      this.ws = null;
      prev.onopen = null;
      prev.onmessage = null;
      prev.onclose = null;
      prev.onerror = null;
      prev.close();
    }
    const tok = getToken();
    if (!tok) {
      this.stopped = true;
      return;
    }
    const url = buildWSURL(`/ws?token=${encodeURIComponent(tok)}`);
    const ws = new WebSocket(url);
    this.ws = ws;

    ws.onopen = () => {
      if (this.ws !== ws) return;
      this.retryDelay = 1000;
      this.lastActivityAt = Date.now();
      this.setConnected(true);
      if (this.pingTimer) window.clearInterval(this.pingTimer);
      this.pingTimer = window.setInterval(() => {
        if (this.ws !== ws) return;
        if (Date.now() - this.lastActivityAt > 65_000) {
          // No server frame (including sys.pong) for >65s: close stale socket to trigger fast reconnect
          ws.close();
          return;
        }
        this.send('sys.ping', {});
      }, 25000);
    };

    ws.onmessage = (ev) => {
      if (this.ws !== ws) return;
      this.lastActivityAt = Date.now();
      this.clearPongWatchdog();
      try {
        const pkt: WSPacket = JSON.parse(ev.data);
        this.listeners.forEach((fn) => fn(pkt));
      } catch {
        // ignore invalid frame
      }
    };

    ws.onclose = () => {
      if (this.ws !== ws) return;
      this.ws = null;
      this.clearPongWatchdog();
      this.setConnected(false);
      if (this.pingTimer) {
        window.clearInterval(this.pingTimer);
        this.pingTimer = null;
      }
      if (!this.stopped) {
        const jitter = Math.round(this.retryDelay * (0.75 + Math.random() * 0.5));
        this.retryTimer = window.setTimeout(() => this.openSocket(), jitter);
        this.retryDelay = Math.min(this.retryDelay * 2, 15000);
      }
    };

    ws.onerror = () => {
      if (this.ws !== ws) return;
      ws.close();
    };
  }
}

export const wsClient = new WSClient();
