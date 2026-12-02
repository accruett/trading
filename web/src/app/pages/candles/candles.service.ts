import { HttpClient, HttpParams } from '@angular/common/http';
import { Injectable, inject } from '@angular/core';
import { Observable, map } from 'rxjs';

/** One stored candle, from GET /api/v1/market/candles; prices in paise. */
export interface Candle {
  start_at: string;
  open_paise: number;
  high_paise: number;
  low_paise: number;
  close_paise: number;
  volume: number;
  /** Its bucket in today's session has not ended: marketd still updates it. */
  forming: boolean;
}

/** The timeframes marketd stores. */
export const TIMEFRAMES = ['1m', '5m', '15m', '1h', '1d'] as const;
export type Timeframe = (typeof TIMEFRAMES)[number];

/** Parameters for GET /api/v1/market/candles; an empty before is no filter. */
export interface CandleQuery {
  instrumentId: number;
  timeframe: Timeframe;
  /** RFC 3339 time: only candles that start before it. */
  before: string;
  limit: number;
}

/** Reads the candles marketd stores. */
@Injectable({ providedIn: 'root' })
export class CandlesService {
  private readonly http = inject(HttpClient);

  /** One instrument's candles of one timeframe, newest first. */
  list(q: CandleQuery): Observable<Candle[]> {
    let params = new HttpParams()
      .set('instrument_id', q.instrumentId)
      .set('timeframe', q.timeframe)
      .set('limit', q.limit);
    if (q.before) {
      params = params.set('before', q.before);
    }
    return this.http
      .get<{ candles: Candle[] }>('/api/v1/market/candles', { params })
      .pipe(map((r) => r.candles));
  }
}
