import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';

// Strict 4-layer Pebble CSS architecture (canonical motion SSOT first)
import './styles/pebble-motion.css';
import './styles/tokens.css';
import './styles/pebble-primitives.css';
import './styles/primitives.css';
import './styles/layout.css';
import './styles/features.css';
import './styles/pebble-health-dock.css';

import { App } from './App';
import { ErrorBoundary } from './components/ErrorBoundary';
import { detectInitialLocale, loadLocaleDictionary } from './i18n/messages';
import { diagLogger } from './lib/diagnosticsLogger';

function summarizeStack(stack?: string): string {
  if (!stack) return '';
  return stack
    .split('\n')
    .slice(0, 6)
    .map((line) => line.trim())
    .filter(Boolean)
    .join(' | ')
    .slice(0, 500);
}

window.addEventListener('error', (event: ErrorEvent) => {
  const err = event.error instanceof Error ? event.error : null;
  const msg = event.message || err?.message || 'Uncaught window error';
  const fields: Record<string, string> = {};
  if (event.filename) fields.file = `${event.filename}:${event.lineno || 0}:${event.colno || 0}`;
  const stack = summarizeStack(err?.stack);
  if (stack) fields.stack = stack;
  diagLogger.log('error', 'crash', msg, fields);
});

window.addEventListener('unhandledrejection', (event: PromiseRejectionEvent) => {
  const reason = event.reason;
  const err = reason instanceof Error ? reason : null;
  const msg = err ? `${err.name}: ${err.message}` : String(reason ?? 'Unhandled promise rejection');
  const fields: Record<string, string> = {};
  const stack = summarizeStack(err?.stack);
  if (stack) fields.stack = stack;
  diagLogger.log('error', 'crash', `Unhandled rejection: ${msg}`, fields);
});

function mountApp(): void {
  createRoot(document.getElementById('root')!).render(
    <StrictMode>
      <ErrorBoundary>
        <App />
      </ErrorBoundary>
    </StrictMode>
  );
}

const initialLocale = detectInitialLocale();
if (initialLocale === 'en') {
  mountApp();
} else {
  loadLocaleDictionary(initialLocale)
    .catch(() => {
      // Fallback to eager English dictionary on chunk failure
    })
    .finally(mountApp);
}
