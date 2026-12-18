import { useId } from 'react';

interface IconProps {
  size?: number;
}

const baseProps = (size: number) => ({
  width: size,
  height: size,
  viewBox: '0 0 24 24',
  fill: 'none',
  stroke: 'currentColor',
  strokeWidth: 1.8,
  strokeLinecap: 'round' as const,
  strokeLinejoin: 'round' as const,
  'aria-hidden': true,
});

export function IconPebbleMark({ size = 28 }: IconProps) {
  const uid = useId().replace(/:/g, '');
  const screenGradId = `prd-screen-${uid}`;
  const cobaltGradId = `prd-cobalt-${uid}`;
  const shadowFilterId = `prd-pebble-shadow-${uid}`;
  return (
    <svg width={size} height={size} viewBox="0 0 1024 1024" fill="none" aria-hidden="true">
      <defs>
        <radialGradient id={screenGradId} cx="70%" cy="32%" r="78%">
          <stop offset="0%" stopColor="#203142" />
          <stop offset="100%" stopColor="#101419" />
        </radialGradient>
        <linearGradient id={cobaltGradId} x1="15%" y1="12%" x2="85%" y2="88%">
          <stop offset="0%" stopColor="#72A6DF" />
          <stop offset="55%" stopColor="#5A8EC8" />
          <stop offset="100%" stopColor="#487AB5" />
        </linearGradient>
        <filter id={shadowFilterId} x="-20%" y="-20%" width="140%" height="140%">
          <feDropShadow dx="2" dy="4" stdDeviation="6" floodColor="#000000" floodOpacity="0.28" />
        </filter>
      </defs>
      <rect
        x="12"
        y="12"
        width="1000"
        height="1000"
        rx="224"
        fill="#FFFFFF"
        stroke="#000000"
        strokeOpacity="0.08"
        strokeWidth="14"
      />
      <rect x="200" y="138" width="712" height="538" rx="88" fill="#16191D" />
      <rect x="234" y="172" width="644" height="470" rx="58" fill={`url(#${screenGradId})`} />
      <rect x="282" y="214" width="128" height="22" rx="11" fill="#7CB0E4" fillOpacity="0.62" />
      <circle cx="816" cy="225" r="14" fill="#7CB0E4" fillOpacity="0.90" />
      <rect x="520" y="576" width="286" height="30" rx="15" fill="#F3F1EE" fillOpacity="0.16" />
      <g transform="translate(43 341) scale(6.1)" filter={`url(#${shadowFilterId})`}>
        <g transform="rotate(-8 50 50)">
          <path
            d="M 85.73 56.25 Q 85.43 83.23 56.79 83.63 L 42.47 83.83 Q 13.82 84.23 14.47 57.25 L 14.79 43.76 Q 15.44 16.77 43.73 16.37 L 57.88 16.17 Q 86.18 15.77 85.88 42.75 Z"
            fill={`url(#${cobaltGradId})`}
          />
        </g>
        <rect
          x="40"
          y="36.5"
          width="10"
          height="19"
          rx="5"
          fill="#1C1917"
          fillOpacity="0.94"
          transform="rotate(-14 45 46)"
        />
        <rect
          x="59"
          y="36.5"
          width="10"
          height="19"
          rx="5"
          fill="#1C1917"
          fillOpacity="0.94"
          transform="rotate(-14 64 46)"
        />
      </g>
    </svg>
  );
}

export function IconDevices({ size = 18 }: IconProps) {
  return (
    <svg {...baseProps(size)}>
      <rect x="2" y="4" width="14" height="10" rx="2" />
      <path d="M6 18h6" />
      <path d="M9 14v4" />
      <rect x="15" y="10" width="7" height="10" rx="1.5" fill="var(--card)" />
      <path d="M18 17h1" />
    </svg>
  );
}

export function IconMonitor({ size = 18 }: IconProps) {
  return (
    <svg {...baseProps(size)}>
      <rect x="2" y="3" width="20" height="14" rx="2" />
      <path d="M8 21h8" />
      <path d="M12 17v4" />
    </svg>
  );
}

export function IconVault({ size = 18 }: IconProps) {
  return (
    <svg {...baseProps(size)}>
      <rect x="3" y="11" width="18" height="10" rx="2" />
      <path d="M7 11V7a5 5 0 0 1 10 0v4" />
      <circle cx="12" cy="16" r="1.2" fill="currentColor" stroke="none" />
    </svg>
  );
}

export function IconSettings({ size = 18 }: IconProps) {
  return (
    <svg {...baseProps(size)}>
      <circle cx="12" cy="12" r="3" />
      <path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 1 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 1 1-4 0v-.09a1.65 1.65 0 0 0-1-1.51 1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 1 1-2.83-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 1 1 0-4h.09a1.65 1.65 0 0 0 1.51-1 1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 1 1 2.83-2.83l.06.06a1.65 1.65 0 0 0 1.82.33h.08a1.65 1.65 0 0 0 1-1.51V3a2 2 0 1 1 4 0v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 1 1 2.83 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82v.08a1.65 1.65 0 0 0 1.51 1H21a2 2 0 1 1 0 4h-.09a1.65 1.65 0 0 0-1.51 1z" />
    </svg>
  );
}

export function IconSearch({ size = 16 }: IconProps) {
  return (
    <svg {...baseProps(size)}>
      <circle cx="11" cy="11" r="7" />
      <path d="m21 21-4.3-4.3" />
    </svg>
  );
}

export function IconPlus({ size = 16 }: IconProps) {
  return (
    <svg {...baseProps(size)}>
      <path d="M12 5v14" />
      <path d="M5 12h14" />
    </svg>
  );
}

export function IconMore({ size = 16 }: IconProps) {
  return (
    <svg {...baseProps(size)}>
      <circle cx="5" cy="12" r="1.4" fill="currentColor" stroke="none" />
      <circle cx="12" cy="12" r="1.4" fill="currentColor" stroke="none" />
      <circle cx="19" cy="12" r="1.4" fill="currentColor" stroke="none" />
    </svg>
  );
}

export function IconRefresh({ size = 16 }: IconProps) {
  return (
    <svg {...baseProps(size)}>
      <path d="M21 12a9 9 0 1 1-2.64-6.36" />
      <path d="M21 3v6h-6" />
    </svg>
  );
}

export function IconCopy({ size = 15 }: IconProps) {
  return (
    <svg {...baseProps(size)}>
      <rect x="9" y="9" width="12" height="12" rx="2" />
      <path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1" />
    </svg>
  );
}

export function IconCheck({ size = 15 }: IconProps) {
  return (
    <svg {...baseProps(size)}>
      <path d="M20 6 9 17l-5-5" />
    </svg>
  );
}

export function IconQr({ size = 16 }: IconProps) {
  return (
    <svg {...baseProps(size)}>
      <rect x="3" y="3" width="7" height="7" rx="1" />
      <rect x="14" y="3" width="7" height="7" rx="1" />
      <rect x="3" y="14" width="7" height="7" rx="1" />
      <path d="M14 14h3v3h-3z" />
      <path d="M18 18h3v3h-3z" />
    </svg>
  );
}

export function IconKeyboard({ size = 15 }: IconProps) {
  return (
    <svg {...baseProps(size)}>
      <rect x="2" y="5" width="20" height="14" rx="2" />
      <path d="M6 9h.01M10 9h.01M14 9h.01M18 9h.01M7 13h10" />
    </svg>
  );
}

export function IconKey({ size = 15 }: IconProps) {
  return (
    <svg {...baseProps(size)}>
      <circle cx="8" cy="15" r="4" />
      <path d="m10.85 12.15 7.65-7.65" />
      <path d="m16 7 2 2" />
      <path d="m18.5 4.5 2 2" />
    </svg>
  );
}

export function IconFullscreen({ size = 15 }: IconProps) {
  return (
    <svg {...baseProps(size)}>
      <path d="M8 3H5a2 2 0 0 0-2 2v3" />
      <path d="M21 8V5a2 2 0 0 0-2-2h-3" />
      <path d="M3 16v3a2 2 0 0 0 2 2h3" />
      <path d="M16 21h3a2 2 0 0 0 2-2v-3" />
    </svg>
  );
}

export function IconClose({ size = 16 }: IconProps) {
  return (
    <svg {...baseProps(size)}>
      <path d="M18 6 6 18" />
      <path d="m6 6 12 12" />
    </svg>
  );
}

export function IconTrash({ size = 15 }: IconProps) {
  return (
    <svg {...baseProps(size)}>
      <path d="M3 6h18" />
      <path d="M8 6V4a1 1 0 0 1 1-1h6a1 1 0 0 1 1 1v2" />
      <path d="M19 6v14a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V6" />
    </svg>
  );
}

export function IconEye({ size = 15 }: IconProps) {
  return (
    <svg {...baseProps(size)}>
      <path d="M2 12s3.6-7 10-7 10 7 10 7-3.6 7-10 7-10-7-10-7Z" />
      <circle cx="12" cy="12" r="3" />
    </svg>
  );
}

export function IconShieldCheck({ size = 18 }: IconProps) {
  return (
    <svg {...baseProps(size)}>
      <path d="M12 22s8-4 8-10V5l-8-3-8 3v7c0 6 8 10 8 10z" />
      <path d="m9 12 2 2 4-4" />
    </svg>
  );
}

export function IconTerminal({ size = 17 }: IconProps) {
  return (
    <svg {...baseProps(size)}>
      <rect x="3" y="4" width="18" height="16" rx="2.5" />
      <polyline points="7 9 10 12 7 15" />
      <line x1="12" y1="15" x2="17" y2="15" />
    </svg>
  );
}
