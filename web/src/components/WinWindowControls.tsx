interface WinWindowControlsProps {
  onDarkStage?: boolean;
}

type WinWindowAction = 'pebble:win:minimize' | 'pebble:win:maximize' | 'pebble:win:close';

function emitWinAction(name: WinWindowAction) {
  const w = window as unknown as {
    _wails?: { invoke?: (msg: string) => void };
    chrome?: { webview?: { postMessage?: (msg: string) => void } };
    wails?: { Events?: { Emit?: (eventName: string) => void } };
  };
  if (typeof w._wails?.invoke === 'function') {
    w._wails.invoke(`wails:event:emit:${name}`);
    return;
  }
  if (typeof w.chrome?.webview?.postMessage === 'function') {
    w.chrome.webview.postMessage(`wails:event:emit:${name}`);
    return;
  }
  w.wails?.Events?.Emit?.(name);
}

export function WinWindowControls({ onDarkStage = false }: WinWindowControlsProps) {
  return (
    <div
      className={`win-caption-controls${onDarkStage ? ' on-dark-stage' : ''}`}
      role="group"
      aria-label="Window controls"
    >
      <button
        type="button"
        className="win-caption-btn"
        aria-label="Minimize"
        title="Minimize"
        onClick={() => emitWinAction('pebble:win:minimize')}
      >
        <svg width="10" height="10" viewBox="0 0 10 10" fill="none" aria-hidden="true">
          <path d="M1 5h8" stroke="currentColor" strokeWidth="1" />
        </svg>
      </button>
      <button
        type="button"
        className="win-caption-btn"
        aria-label="Maximize or restore"
        title="Maximize"
        onClick={() => emitWinAction('pebble:win:maximize')}
      >
        <svg className="win-icon-max" width="10" height="10" viewBox="0 0 10 10" fill="none" aria-hidden="true">
          <rect x="1.5" y="1.5" width="7" height="7" stroke="currentColor" strokeWidth="1" />
        </svg>
        <svg className="win-icon-restore" width="10" height="10" viewBox="0 0 10 10" fill="none" aria-hidden="true">
          <path d="M3 1.5h5.5V7" stroke="currentColor" strokeWidth="1" />
          <rect x="1.5" y="3" width="5.5" height="5.5" stroke="currentColor" strokeWidth="1" />
        </svg>
      </button>
      <button
        type="button"
        className="win-caption-btn win-caption-close"
        aria-label="Close"
        title="Close"
        onClick={() => emitWinAction('pebble:win:close')}
      >
        <svg width="10" height="10" viewBox="0 0 10 10" fill="none" aria-hidden="true">
          <path d="M1.5 1.5l7 7M8.5 1.5l-7 7" stroke="currentColor" strokeWidth="1" />
        </svg>
      </button>
    </div>
  );
}
