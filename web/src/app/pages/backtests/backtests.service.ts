import { HttpClient } from '@angular/common/http';
import { Injectable, inject } from '@angular/core';
import { Observable, map } from 'rxjs';

/** What a new backtest needs, for POST /api/v1/backtests. */
export interface NewBacktest {
  strategy: string;
  /** The strategy's own settings; each strategy has different ones. */
  params: Record<string, unknown>;
  instrument_ids: number[];
  /** First day, YYYY-MM-DD in IST. */
  from_date: string;
  /** Last day, included. */
  to_date: string;
}

/** A saved backtest, from GET /api/v1/backtests. */
export interface Backtest extends NewBacktest {
  id: number;
  created_at: string;
}

/** One entry of a backtest's last finished run. */
export interface BacktestEntry {
  id: number;
  segment: string;
  tradingsymbol: string;
  side: 'long' | 'short';
  entered_at: string;
  price_paise: number;
  reason: string;
}

/** One param a strategy asks for; the form draws an input for it. */
export interface StrategyField {
  /** Key in params. */
  name: string;
  label: string;
  type: 'number' | 'select';
  /** Choices of a select. */
  options?: { value: unknown; label: string }[];
  default: unknown;
}

/** A strategy a backtest can use, from GET /api/v1/strategies. */
export interface Strategy {
  name: string;
  /** null for a strategy without params. */
  fields: StrategyField[] | null;
}

/** Talks to /api/v1/backtests and /api/v1/strategies. */
@Injectable({ providedIn: 'root' })
export class BacktestsService {
  private readonly http = inject(HttpClient);
  private readonly base = '/api/v1/backtests';

  /** Every saved backtest, newest first. */
  list(): Observable<Backtest[]> {
    return this.http.get<{ backtests: Backtest[] }>(this.base).pipe(map((r) => r.backtests));
  }

  /** One backtest; id as it stands in the URL. */
  get(id: string): Observable<Backtest> {
    return this.http.get<Backtest>(`${this.base}/${encodeURIComponent(id)}`);
  }

  create(b: NewBacktest): Observable<Backtest> {
    return this.http.post<Backtest>(this.base, b);
  }

  strategies(): Observable<Strategy[]> {
    return this.http
      .get<{ strategies: Strategy[] }>('/api/v1/strategies')
      .pipe(map((r) => r.strategies));
  }

  /** Runs a saved backtest; answers when it has finished. */
  run(id: string): Observable<void> {
    return this.http.post<void>(`${this.base}/${encodeURIComponent(id)}/run`, null);
  }

  /** The entries of the last finished run, oldest first. */
  entries(id: string): Observable<BacktestEntry[]> {
    return this.http
      .get<{ entries: BacktestEntry[] }>(`${this.base}/${encodeURIComponent(id)}/entries`)
      .pipe(map((r) => r.entries));
  }

  remove(id: number): Observable<void> {
    return this.http.delete<void>(`${this.base}/${id}`);
  }
}
