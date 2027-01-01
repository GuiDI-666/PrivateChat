export function isTauri(): boolean {
  return typeof window !== 'undefined' && '__TAURI_INTERNALS__' in window;
}

export async function minimizeWindow() {
  if (!isTauri()) return;
  try {
    const { getCurrentWindow } = await import('@tauri-apps/api/window');
    await getCurrentWindow().minimize();
  } catch {
    // ignore
  }
}

export async function toggleMaximizeWindow() {
  if (!isTauri()) return;
  try {
    const { getCurrentWindow } = await import('@tauri-apps/api/window');
    await getCurrentWindow().toggleMaximize();
  } catch {
    // ignore
  }
}

export async function hideToTray() {
  if (!isTauri()) return;
  try {
    const { getCurrentWindow } = await import('@tauri-apps/api/window');
    await getCurrentWindow().hide();
  } catch {
    // ignore
  }
}

export async function getInstallDir(): Promise<string> {
  if (!isTauri()) return '';
  try {
    const { invoke } = await import('@tauri-apps/api/core');
    return await invoke<string>('get_install_dir');
  } catch {
    return '';
  }
}

export async function startLocalServer(): Promise<string> {
  if (!isTauri()) return '';
  const { invoke } = await import('@tauri-apps/api/core');
  return await invoke<string>('start_local_server');
}

export async function getAppVersion(fallback = '3.16.4'): Promise<string> {
  if (!isTauri()) return fallback;
  try {
    const { invoke } = await import('@tauri-apps/api/core');
    return await invoke<string>('get_app_version');
  } catch {
    return fallback;
  }
}

export interface UpdateProgressEvent {
  stage: 'downloading' | 'verifying' | 'launching';
  downloaded: number;
  total: number;
}

export async function onUpdateProgress(cb: (p: UpdateProgressEvent) => void): Promise<() => void> {
  if (!isTauri()) return () => {};
  try {
    const { listen } = await import('@tauri-apps/api/event');
    const unlisten = await listen<UpdateProgressEvent>('update-progress', (ev) => {
      if (ev?.payload) cb(ev.payload);
    });
    return unlisten;
  } catch {
    return () => {};
  }
}

export async function downloadAndInstallUpdate(params: {
  url: string;
  filename: string;
  expectedSha256: string;
  totalBytes?: number;
}): Promise<string> {
  if (!isTauri()) throw new Error('仅桌面客户端支持自动下载安装');
  const { invoke } = await import('@tauri-apps/api/core');
  return await invoke<string>('download_and_install_update', {
    url: params.url,
    filename: params.filename,
    expectedSha256: params.expectedSha256,
    totalBytes: params.totalBytes,
  });
}

let externalLinkHandlerInstalled = false;

export async function openExternalURL(rawUrl: string): Promise<boolean> {
  const trimmed = (rawUrl || '').trim();
  if (!trimmed) return false;
  let resolved = trimmed;
  if (!/^https?:\/\//i.test(resolved)) {
    if (typeof window !== 'undefined' && window.location?.origin?.startsWith('http')) {
      resolved = new URL(resolved, window.location.origin).toString();
    } else {
      return false;
    }
  }
  if (!/^https?:\/\//i.test(resolved)) return false;
  if (isTauri()) {
    try {
      const { invoke } = await import('@tauri-apps/api/core');
      await invoke('open_external_url', { url: resolved });
      return true;
    } catch {
      return false;
    }
  }
  if (typeof window !== 'undefined') {
    window.open(resolved, '_blank', 'noopener,noreferrer');
    return true;
  }
  return false;
}

/** Intercepts all `<a target="_blank" href="http(s)://...">` clicks in Tauri WebView2 so they open in the OS default browser. */
export function installDesktopExternalLinkHandler() {
  if (externalLinkHandlerInstalled || typeof document === 'undefined' || !isTauri()) return;
  externalLinkHandlerInstalled = true;
  document.addEventListener(
    'click',
    (ev) => {
      if (ev.defaultPrevented || ev.button !== 0) return;
      const target = ev.target as Element | null;
      const anchor = target?.closest?.('a[href]') as HTMLAnchorElement | null;
      if (!anchor) return;
      if (anchor.getAttribute('target') !== '_blank') return;
      const href = (anchor.getAttribute('href') || '').trim();
      if (!/^https?:\/\//i.test(href)) return;
      ev.preventDefault();
      void openExternalURL(href);
    },
    true,
  );
}

export async function setDesktopUnreadState(count: number, flash = false) {
  if (!isTauri()) return;
  try {
    const { invoke } = await import('@tauri-apps/api/core');
    await invoke('set_unread_state', { count: Math.max(0, Math.floor(count)), flash });
  } catch {
    // ignore
  }
}

export function playPingSound() {
  try {
    const ctx = new AudioContext();
    const osc = ctx.createOscillator();
    const gain = ctx.createGain();
    osc.type = 'sine';
    osc.frequency.setValueAtTime(660, ctx.currentTime);
    osc.frequency.exponentialRampToValueAtTime(880, ctx.currentTime + 0.08);
    gain.gain.setValueAtTime(0.06, ctx.currentTime);
    gain.gain.exponentialRampToValueAtTime(0.001, ctx.currentTime + 0.22);
    osc.connect(gain);
    gain.connect(ctx.destination);
    osc.start();
    osc.stop(ctx.currentTime + 0.22);
    setTimeout(() => ctx.close().catch(() => {}), 300);
  } catch {
    // ignore
  }
}

export function playRingtonePulse() {
  try {
    const ctx = new AudioContext();
    const now = ctx.currentTime;
    const playTone = (startOffset: number, freq: number, duration: number) => {
      const osc = ctx.createOscillator();
      const gain = ctx.createGain();
      osc.type = 'triangle';
      osc.frequency.setValueAtTime(freq, now + startOffset);
      gain.gain.setValueAtTime(0.001, now + startOffset);
      gain.gain.exponentialRampToValueAtTime(0.14, now + startOffset + 0.03);
      gain.gain.exponentialRampToValueAtTime(0.001, now + startOffset + duration);
      osc.connect(gain);
      gain.connect(ctx.destination);
      osc.start(now + startOffset);
      osc.stop(now + startOffset + duration + 0.02);
    };
    playTone(0, 659.25, 0.24);
    playTone(0.28, 783.99, 0.28);
    playTone(0.68, 659.25, 0.24);
    playTone(0.96, 783.99, 0.32);
    setTimeout(() => ctx.close().catch(() => {}), 1500);
  } catch {
    // ignore
  }
}

export function sendDesktopNotification(title: string, body: string) {
  if (typeof Notification === 'undefined') return;
  if (Notification.permission === 'granted') {
    new Notification(title, { body });
  } else if (Notification.permission === 'default') {
    Notification.requestPermission().then((perm) => {
      if (perm === 'granted') new Notification(title, { body });
    });
  }
}
