import { HttpClient } from '@angular/common/http';
import { Injectable, inject } from '@angular/core';
import { Observable, map } from 'rxjs';

/** What a new backtest needs, for POST /api/v1/backtests; PUT /:id replaces all of it. */
export interface NewBacktest {
  strategy: string;
  /** The strategy's own settings; each strategy has different ones. */
  params: Record<string, unknown>;
  instrument_ids: number[];
  /** First day, YYYY-MM-DD in IST. */
  from_date: string;
  /** Last day, included. */
  to_date: string;
  /** Money put into each trade, in paise. */
  amount_per_trade_paise: number;
  /** How much worse than the market price each fill is, in basis points: 5 is 0.05%. */
  slippage_bps: number;
}

/** A saved backtest, from GET /api/v1/backtests. */
export interface Backtest extends NewBacktest {
  id: number;
  created_at: string;
}

/**
 * One trade of a backtest's last finished run. The exit and the P&L are null
 * when it was still open at the end.
 */
export interface BacktestTrade {
  id: number;
  segment: string;
  tradingsymbol: string;
  side: 'long' | 'short';
  entered_at: string;
  entry_price_paise: number;
  entry_reason: string;
  exited_at: string | null;
  exit_price_paise: number | null;
  exit_reason: string | null;
  /** Whole shares. */
  quantity: number;
  /** Brokerage, taxes and fees; null while open. */
  charges_paise: number | null;
  /** Of all its shares, after charges; null while open. */
  pnl_paise: number | null;
  /** pnl_paise as a part of the entry value. */
  pnl_percent: number | null;
}

/** How a run did: its closed trades, after charges. */
export interface BacktestStats {
  closed_trades: number;
  /** In none of the other numbers. */
  open_trades: number;
  pnl_paise: number;
  charges_paise: number;
  win_rate_percent: number;
  /** Null without a win. */
  average_win_paise: number | null;
  /** Below 0; null without a loss. */
  average_loss_paise: number | null;
  max_drawdown_paise: number;
}

/** The last finished run; stats is null when no trade has closed. */
export interface BacktestResult {
  trades: BacktestTrade[];
  stats: BacktestStats | null;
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

/**
 * Navigation info that makes the page of a backtest start a run as it opens (Save & run in
 * the form). Unlike a query param or state it is gone on a reload or on Back,
 * so those never run the backtest again.
 */
export const RUN_ON_OPEN = 'run-backtest';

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

  /** Replaces a backtest's settings, which deletes the trades of its last run. */
  update(id: string, b: NewBacktest): Observable<Backtest> {
    return this.http.put<Backtest>(`${this.base}/${encodeURIComponent(id)}`, b);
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

  /** The trades of the last finished run, by entry time, and its stats. */
  trades(id: string): Observable<BacktestResult> {
    return this.http.get<BacktestResult>(`${this.base}/${encodeURIComponent(id)}/trades`);
  }

  remove(id: number): Observable<void> {
    return this.http.delete<void>(`${this.base}/${id}`);
  }
}
