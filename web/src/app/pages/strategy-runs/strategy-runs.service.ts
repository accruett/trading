import { HttpClient } from '@angular/common/http';
import { Injectable, inject } from '@angular/core';
import { Observable, map } from 'rxjs';

import { background } from '../../core/progress/progress';

/** What a new strategy run needs, for POST /api/v1/strategy-runs. */
export interface NewStrategyRun {
  strategy: string;
  /** The API takes only paper until order management is built. */
  mode: 'paper' | 'live';
  /** The strategy's own settings; each strategy has different ones. */
  params: Record<string, unknown>;
  instrument_ids: number[];
  /** Money put into each trade, in paise. */
  amount_per_trade_paise: number;
  /** How much worse than the market price each paper fill is, in basis points; null for live. */
  slippage_bps: number | null;
  /** Trades it may open in one day, those closed since included. */
  max_trades_per_day: number;
  /** Money it may have in open trades at once, in paise. */
  max_total_amount_paise: number;
}

/** A strategy run, from GET /api/v1/strategy-runs. Its settings never change. */
export interface StrategyRun extends NewStrategyRun {
  id: number;
  created_at: string;
  /** null while it is active. */
  stopped_at: string | null;
  /** Worked out from last_heartbeat_at: not_responding after 45 s without one. */
  status: 'starting' | 'running' | 'not_responding' | 'stopped';
  /** Written by the engine every 15 s; null until it has started the run. */
  last_heartbeat_at: string | null;
}

/** Talks to /api/v1/strategy-runs. */
@Injectable({ providedIn: 'root' })
export class StrategyRunsService {
  private readonly http = inject(HttpClient);
  private readonly base = '/api/v1/strategy-runs';

  /** Every strategy run, newest first. Polled, so a background() call: no progress bar. */
  list(): Observable<StrategyRun[]> {
    return this.http
      .get<{ strategy_runs: StrategyRun[] }>(this.base, { context: background() })
      .pipe(map((r) => r.strategy_runs));
  }

  /** One strategy run; id as it stands in the URL. */
  get(id: string): Observable<StrategyRun> {
    return this.http.get<StrategyRun>(`${this.base}/${encodeURIComponent(id)}`);
  }

  create(r: NewStrategyRun): Observable<StrategyRun> {
    return this.http.post<StrategyRun>(this.base, r);
  }

  /** Stops an active run for good. */
  stop(id: number): Observable<void> {
    return this.http.post<void>(`${this.base}/${id}/stop`, null);
  }
}
