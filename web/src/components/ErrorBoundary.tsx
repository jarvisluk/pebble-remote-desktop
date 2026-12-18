import React from 'react';
import { diagLogger } from '../lib/diagnosticsLogger';

interface ErrorBoundaryProps {
  children: React.ReactNode;
}

interface ErrorBoundaryState {
  hasError: boolean;
  message: string;
}

export class ErrorBoundary extends React.Component<ErrorBoundaryProps, ErrorBoundaryState> {
  constructor(props: ErrorBoundaryProps) {
    super(props);
    this.state = { hasError: false, message: '' };
  }

  static getDerivedStateFromError(error: Error): ErrorBoundaryState {
    return {
      hasError: true,
      message: error?.message || String(error || ''),
    };
  }

  componentDidCatch(error: Error, info: React.ErrorInfo): void {
    const stack = (error?.stack || '')
      .split('\n')
      .slice(0, 8)
      .join(' | ')
      .slice(0, 600);
    const componentStack = (info?.componentStack || '')
      .trim()
      .split('\n')
      .slice(0, 8)
      .join(' | ')
      .slice(0, 600);
    const fields: Record<string, string> = {};
    if (error?.name) fields.name = error.name;
    if (stack) fields.stack = stack;
    if (componentStack) fields.componentStack = componentStack;
    diagLogger.log('error', 'crash', `React render error: ${error?.message || String(error)}`, fields);
    void diagLogger.flushNow(false);
  }

  render(): React.ReactNode {
    if (!this.state.hasError) {
      return this.props.children;
    }
    return (
      <div
        role="dialog"
        aria-modal="true"
        aria-labelledby="rdErrorBoundaryTitle"
        style={{
          position: 'fixed',
          inset: 0,
          display: 'flex',
          alignItems: 'center',
          justifyContent: 'center',
          padding: '24px',
          background: 'var(--page, #111)',
          color: 'var(--text, #f5f5f5)',
          zIndex: 9999,
        }}
      >
        <div
          style={{
            maxWidth: '420px',
            width: '100%',
            padding: '20px',
            borderRadius: '12px',
            background: 'var(--s1, #1c1c1e)',
            border: '1px solid var(--s2, rgba(255,255,255,0.12))',
            display: 'flex',
            flexDirection: 'column',
            gap: '12px',
          }}
        >
          <h3 id="rdErrorBoundaryTitle" style={{ margin: 0, fontSize: '16px', fontWeight: 600 }}>
            Something went wrong
          </h3>
          <p style={{ margin: 0, fontSize: '13px', opacity: 0.8, wordBreak: 'break-word' }}>
            {this.state.message || 'An unexpected UI error occurred.'}
          </p>
          <div style={{ display: 'flex', justifyContent: 'flex-end' }}>
            <button
              type="button"
              onClick={() => window.location.reload()}
              style={{
                padding: '8px 14px',
                borderRadius: '8px',
                border: 'none',
                background: 'var(--accent, #2563eb)',
                color: 'var(--accent-text, #fff)',
                fontSize: '13px',
                fontWeight: 500,
                cursor: 'pointer',
              }}
            >
              Reload
            </button>
          </div>
        </div>
      </div>
    );
  }
}
