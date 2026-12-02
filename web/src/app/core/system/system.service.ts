import { HttpClient } from '@angular/common/http';
import { Injectable, inject } from '@angular/core';
import { Observable, map } from 'rxjs';

import { background } from '../progress/progress';

/** One process's heartbeat, from GET /api/v1/system/status. */
export interface ServiceStatus {
  service: string;
  instance: string;
  version: string;
  started_at: string;
  last_seen_at: string;
  alive: boolean;
}

/** GET /api/v1/system/status: trader's build and every service's heartbeat. */
export interface SystemStatus {
  version: string;
  commit: string;
  services: ServiceStatus[];
}

/** What marketd's ticker is doing, from GET /api/v1/market/ticker. */
export interface TickerStatus {
  state: string;
  tokens: number;
  next_connect_at: string | null;
  last_error: string | null;
  last_error_at: string | null;
  last_tick_at: string | null;
  session_ticks: number;
  updated_at: string;
  alive: boolean;
}

/**
 * Reads process health and ticker status for the overview and services pages.
 * Both are polled, so they are background() calls: no progress bar.
 */
@Injectable({ providedIn: 'root' })
export class SystemService {
  private readonly http = inject(HttpClient);

  status(): Observable<SystemStatus> {
    return this.http.get<SystemStatus>('/api/v1/system/status', { context: background() });
  }

  ticker(): Observable<TickerStatus> {
    return this.http
      .get<{ ticker: TickerStatus }>('/api/v1/market/ticker', { context: background() })
      .pipe(map((r) => r.ticker));
  }
}
