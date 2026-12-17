import { apiJson, getSessionToken, setApiErrorReporter } from './api';
import {
  APP_BOOT_PERF_MS,
  PENDING_STORAGE_KEY,
  WebDiagnosticsLogger as BaseWebDiagnosticsLogger,
  type DiagLogEntry,
  type DiagLogSourceSummary,
  type DiagLogsResponse,
  type DiagLogTransport,
  type DiagLogUploadPayload,
} from './pebbleDiagnosticsLogger';

export {
  APP_BOOT_PERF_MS,
  PENDING_STORAGE_KEY,
  type DiagLogEntry,
  type DiagLogSourceSummary,
  type DiagLogsResponse,
  type DiagLogTransport,
  type DiagLogUploadPayload,
};

function createDesktopTransport(): DiagLogTransport {
  return {
    uploadBatch: (payload) =>
      apiJson<{ accepted?: number }>('/api/debug/logs', {
        method: 'POST',
        skipAuthTrigger: true,
        headers: {
          'X-Pebble-Client': payload.source,
          'X-Pebble-Client-Id': payload.sourceId,
        },
        body: JSON.stringify(payload),
      }),
    getKeepaliveHeaders: (source, sourceId) => {
      const headers: Record<string, string> = {
        'X-Pebble-Client': source,
        'X-Pebble-Client-Id': sourceId,
      };
      const token = getSessionToken();
      if (token) {
        headers.Authorization = `Bearer ${token}`;
      }
      return headers;
    },
  };
}

export class WebDiagnosticsLogger extends BaseWebDiagnosticsLogger {
  constructor(transport?: DiagLogTransport) {
    super(transport ?? createDesktopTransport());
  }
}

export const diagLogger = new WebDiagnosticsLogger();

setApiErrorReporter((level, message, fields) => {
  diagLogger.log(level, 'api', message, fields);
});

export async function fetchDebugLogs(opts: {
  source?: string;
  category?: string;
  level?: string;
  query?: string;
  limit?: number;
} = {}): Promise<DiagLogsResponse> {
  const qs = new URLSearchParams();
  qs.set('limit', String(Math.max(1, Math.min(1000, opts.limit ?? 200))));
  if (opts.source && opts.source !== 'all') qs.set('source', opts.source);
  if (opts.category && opts.category !== 'all') qs.set('category', opts.category);
  if (opts.level && opts.level !== 'all') qs.set('level', opts.level);
  if (opts.query?.trim()) qs.set('q', opts.query.trim());
  return apiJson<DiagLogsResponse>(`/api/debug/logs?${qs.toString()}`);
}

export async function clearDebugLogs(): Promise<void> {
  await apiJson('/api/debug/logs', { method: 'DELETE' });
}
