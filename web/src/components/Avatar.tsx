import React, { useEffect, useState } from 'react';
import { Bot } from 'lucide-react';
import { chatService } from '../services';
import { avatarColor, initials } from '../utils';

interface AvatarProps {
  name: string;
  url?: string;
  size?: number;
  seed?: string | number;
  status?: 'online' | 'busy' | 'away' | 'offline';
  showStatus?: boolean;
  isBot?: boolean;
  isGroup?: boolean;
}

export const Avatar: React.FC<AvatarProps> = React.memo(({
  name,
  url,
  size = 38,
  seed,
  status,
  showStatus = false,
  isBot = false,
  isGroup = false,
}) => {
  const [broken, setBroken] = useState(false);
  useEffect(() => {
    setBroken(false);
  }, [url]);

  const radius = isGroup ? Math.round(size * 0.28) : size;
  const bg = isBot ? '#0f766e' : avatarColor(seed ?? name);

  return (
    <div
      className="relative shrink-0 select-none"
      style={{ width: size, height: size }}
    >
      {url && !broken ? (
        <img
          src={chatService.authFileURL(url)}
          alt={name}
          loading="lazy"
          decoding="async"
          onError={() => setBroken(true)}
          className="w-full h-full object-cover"
          style={{ borderRadius: radius }}
        />
      ) : (
        <div
          className="w-full h-full flex items-center justify-center font-semibold text-white"
          style={{
            background: bg,
            borderRadius: radius,
            fontSize: Math.max(12, Math.round(size * 0.4)),
          }}
        >
          {isBot ? <Bot size={Math.round(size * 0.55)} /> : initials(name)}
        </div>
      )}
      {showStatus && status && (
        <span
          className={`status-dot status-${status} absolute -bottom-0.5 -right-0.5`}
          title={status}
        />
      )}
    </div>
  );
});
