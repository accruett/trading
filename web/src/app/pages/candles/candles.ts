import { Component, computed, inject, linkedSignal, signal } from '@angular/core';
import { toObservable, toSignal } from '@angular/core/rxjs-interop';
import { MatFormFieldModule } from '@angular/material/form-field';
import { MatInputModule } from '@angular/material/input';
import { MatSelectModule } from '@angular/material/select';
import { MatTableModule } from '@angular/material/table';
import { Observable, catchError, map, of, startWith, switchMap } from 'rxjs';

import { apiError } from '../../ui/api-error';
import { formatCandleTimeIST, formatCount, formatPaise, istToRFC3339 } from '../../ui/format';
import { Loading } from '../../ui/loading';
import { PageHeader } from '../../ui/page-header';
import { Polled } from '../../ui/poll';
import { InstrumentsService, UniverseInstrument } from '../instruments/instruments.service';
import { Candle, CandleQuery, CandlesService, TIMEFRAMES, Timeframe } from './candles.service';

/** Newest candles shown; set Up to for older ones. */
const LIMIT = 500;

/** A candle ready to show. */
interface Row {
  time: string;
  open: string;
  high: string;
  low: string;
  close: string;
  /** "+1.25%" vs the previous candle's close; '' for the oldest row shown. */
  change: string;
  /** up, down or '' (no change, or no previous candle). */
  tone: string;
  volume: string;
  forming: boolean;
}

/** /market/candles: one universe instrument's stored candles of one timeframe, newest first. */
@Component({
  selector: 'app-candles',
  imports: [
    PageHeader,
    Loading,
    MatTableModule,
    MatFormFieldModule,
    MatInputModule,
    MatSelectModule,
  ],
  templateUrl: './candles.html',
  styleUrl: './candles.scss',
})
export class Candles {
  private readonly candles = inject(CandlesService);

  protected readonly timeframes = TIMEFRAMES;
  protected readonly limit = LIMIT;

  /** The universe, or the error loading it. */
  protected readonly universe = toSignal(load(inject(InstrumentsService).universe()));

  protected readonly instruments = computed(() => this.universe()?.data ?? []);

  /** The picked instrument id; the first in the universe until one is picked. */
  protected readonly instrumentId = linkedSignal<UniverseInstrument[], number | undefined>({
    source: this.instruments,
    computation: (list, prev) =>
      list.some((i) => i.instrument_id === prev?.value) ? prev?.value : list[0]?.instrument_id,
  });
  protected readonly timeframe = signal<Timeframe>('1m');
  /** The datetime-local value ("2026-11-25T10:15"), read as IST: candles up to and including that minute. */
  protected readonly before = signal('');

  private readonly query = computed((): CandleQuery | undefined => {
    const id = this.instrumentId();
    return id === undefined
      ? undefined
      : {
          instrumentId: id,
          timeframe: this.timeframe(),
          before: istToRFC3339(this.before()),
          limit: LIMIT,
        };
  });

  /**
   * The rows of the current query (loaded once per change), or the error.
   * Undefined while a query loads, so the last query's candles never show
   * under the new filters.
   */
  protected readonly result = toSignal(
    toObservable(this.query).pipe(
      switchMap((q) =>
        q
          ? load(this.candles.list(q).pipe(map((c) => toRows(c, q.timeframe === '1d')))).pipe(
              startWith(undefined),
            )
          : of(undefined),
      ),
    ),
  );

  protected readonly columns = ['time', 'open', 'high', 'low', 'close', 'change', 'volume'];

  protected readonly rows = computed(() => this.result()?.data ?? []);

  /** An input's value, for (change) handlers. */
  protected value(e: Event): string {
    return (e.target as HTMLInputElement).value;
  }
}

/** request's result as a Polled: the data, or the API's error message. */
function load<T>(request: Observable<T>): Observable<Polled<T>> {
  return request.pipe(
    map((data): Polled<T> => ({ data })),
    catchError((err: unknown) => of<Polled<T>>({ error: apiError(err) })),
  );
}

/** Candles (newest first) as rows; each change is against the next, older, candle. */
export function toRows(candles: Candle[], daily: boolean): Row[] {
  return candles.map((c, i): Row => {
    const prev = candles[i + 1]?.close_paise;
    const diff = prev ? c.close_paise - prev : 0;
    return {
      time: formatCandleTimeIST(c.start_at, daily),
      open: formatPaise(c.open_paise),
      high: formatPaise(c.high_paise),
      low: formatPaise(c.low_paise),
      close: formatPaise(c.close_paise),
      change: prev ? `${diff > 0 ? '+' : ''}${((diff / prev) * 100).toFixed(2)}%` : '',
      tone: diff > 0 ? 'up' : diff < 0 ? 'down' : '',
      volume: formatCount(c.volume),
      forming: c.forming,
    };
  });
}
