import { HttpClient, HttpParams } from '@angular/common/http';
import { Injectable, inject } from '@angular/core';
import { Observable, map } from 'rxjs';

import { background } from '../../core/progress/progress';

/** One stored log record, from GET /api/v1/system/logs. */
export interface LogRecord {
  time: string;
  service: string;
  /** slog level name: DEBUG, INFO, WARN, ERROR */
  level: string;
  msg: string;
  /** Every other key of the record (version, component, err, ...). */
  attrs: Record<string, unknown>;
}

/** The minimum levels the API filters by. */
export const LEVELS = ['debug', 'info', 'warn', 'error'] as const;
export type Level = (typeof LEVELS)[number];

/** Filters for GET /api/v1/system/logs; an empty string is no filter. */
export interface LogFilters {
  service: string;
  level: Level;
  q: string;
  /** RFC 3339 time: only records logged before it. */
  before: string;
  limit: number;
}

/** Reads the log records trader stores from every binary. */
@Injectable({ providedIn: 'root' })
export class LogsService {
  private readonly http = inject(HttpClient);

  /** Polled by the page, so a background() call: no progress bar. */
  list(f: LogFilters): Observable<LogRecord[]> {
    let params = new HttpParams().set('level', f.level).set('limit', f.limit);
    for (const [key, value] of [
      ['service', f.service],
      ['q', f.q],
      ['before', f.before],
    ]) {
      if (value) {
        params = params.set(key, value);
      }
    }
    return this.http
      .get<{ logs: LogRecord[] }>('/api/v1/system/logs', { params, context: background() })
      .pipe(map((r) => r.logs));
  }
}
