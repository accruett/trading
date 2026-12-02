import { Component, computed, inject, linkedSignal, signal } from '@angular/core';
import { toObservable, toSignal } from '@angular/core/rxjs-interop';
import { NgTemplateOutlet } from '@angular/common';
import { MatAutocompleteModule } from '@angular/material/autocomplete';
import { MatButtonModule } from '@angular/material/button';
import { MatButtonToggleModule } from '@angular/material/button-toggle';
import { MAT_DATE_LOCALE, MatDateFormats, provideNativeDateAdapter } from '@angular/material/core';
import { MatDatepickerModule } from '@angular/material/datepicker';
import { MatFormFieldModule } from '@angular/material/form-field';
import { MatInputModule } from '@angular/material/input';
import { MatSelectModule } from '@angular/material/select';
import { MatTableModule } from '@angular/material/table';
import { MatTimepickerModule } from '@angular/material/timepicker';
import { Observable, catchError, map, of, startWith, switchMap } from 'rxjs';

import { apiError } from '../../ui/api-error';
import { formatCandleTimeIST, formatCount, formatPaise, istToRFC3339 } from '../../ui/format';
import { Loading } from '../../ui/loading';
import { PageHeader } from '../../ui/page-header';
import { Polled } from '../../ui/poll';
import { InstrumentsService, UniverseInstrument } from '../instruments/instruments.service';
import { CandleChart } from './candle-chart';
import { Candle, CandleQuery, CandlesService, TIMEFRAMES, Timeframe } from './candles.service';

/** Newest candles shown; pick an Up to date for older ones. */
const LIMIT = 500;

/**
 * How the date and time pickers show and read values: "2 Dec 2026" (parses
 * the same in every browser, unlike 02/12/2026) and a 24-hour "14:30".
 */
const PICKER_FORMATS: MatDateFormats = {
  parse: { dateInput: null, timeInput: null },
  display: {
    dateInput: { day: 'numeric', month: 'short', year: 'numeric' },
    monthYearLabel: { month: 'short', year: 'numeric' },
    dateA11yLabel: { day: 'numeric', month: 'long', year: 'numeric' },
    monthYearA11yLabel: { month: 'long', year: 'numeric' },
    timeInput: { hour: '2-digit', minute: '2-digit', hourCycle: 'h23' },
    timeOptionLabel: { hour: '2-digit', minute: '2-digit', hourCycle: 'h23' },
  },
};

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
    CandleChart,
    NgTemplateOutlet,
    MatAutocompleteModule,
    MatButtonModule,
    MatButtonToggleModule,
    MatDatepickerModule,
    MatTimepickerModule,
    MatTableModule,
    MatFormFieldModule,
    MatInputModule,
    MatSelectModule,
  ],
  providers: [
    provideNativeDateAdapter(PICKER_FORMATS),
    { provide: MAT_DATE_LOCALE, useValue: 'en-GB' },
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
  /** The picked instrument's symbol: what the search box shows when not searching. */
  private readonly pickedSymbol = computed(() => this.symbolOf(this.instrumentId() ?? null));
  /** What the instrument box shows: the picked symbol, or the text being typed. */
  protected readonly search = linkedSignal(() => this.pickedSymbol());
  /** Universe instruments whose symbol or name contains the typed text; all of them until typing starts. */
  protected readonly matches = computed(() => {
    const q = this.search().trim().toUpperCase();
    const all = this.instruments();
    return q === '' || q === this.pickedSymbol()
      ? all
      : all.filter((i) => i.tradingsymbol.includes(q) || i.name.toUpperCase().includes(q));
  });

  protected readonly timeframe = signal<Timeframe>('1m');
  /** Chart or table of the same candles. */
  protected readonly view = signal<'chart' | 'table'>('chart');
  /** Up to date: candles up to and including that day, or the latest without one. */
  protected readonly day = signal<Date | null>(null);
  /** Up to time on that day, read as IST; the end of the day without one. */
  protected readonly time = signal<Date | null>(null);
  /** Days after today (IST) hold no candles; local fields, like the picker's dates. */
  protected readonly today = new Date(
    new Date().toLocaleString('en-US', { timeZone: 'Asia/Kolkata' }),
  );

  private readonly query = computed((): CandleQuery | undefined => {
    const id = this.instrumentId();
    return id === undefined
      ? undefined
      : {
          instrumentId: id,
          timeframe: this.timeframe(),
          before: istToRFC3339(upTo(this.day(), this.time())),
          limit: LIMIT,
        };
  });

  /**
   * The candles of the current query (loaded once per change), or the error.
   * Undefined while a query loads, so the last query's candles never show
   * under the new filters.
   */
  protected readonly result = toSignal(
    toObservable(this.query).pipe(
      switchMap((q) => (q ? load(this.candles.list(q)).pipe(startWith(undefined)) : of(undefined))),
    ),
  );

  protected readonly columns = ['time', 'open', 'high', 'low', 'close', 'change', 'volume'];

  /** Day candles; matches result, which is undefined while a new timeframe loads. */
  protected readonly daily = computed(() => this.timeframe() === '1d');

  /** The loaded candles, newest first; empty while loading or on error. */
  protected readonly loaded = computed(() => this.result()?.data ?? []);

  protected readonly rows = computed(() => toRows(this.loaded(), this.daily()));

  /** An input's value, for (input) handlers. */
  protected value(e: Event): string {
    return (e.target as HTMLInputElement).value;
  }

  /** The autocomplete writes this into the box on a pick. */
  protected readonly symbolOf = (id: number | null): string =>
    this.instruments().find((i) => i.instrument_id === id)?.tradingsymbol ?? '';

  /** Selects the box's text on focus, so typing replaces the symbol. */
  protected selectAll(e: Event): void {
    (e.target as HTMLInputElement).select();
  }

  /** Back to the picked symbol when the search closes without a pick. */
  protected resetSearch(): void {
    this.search.set(this.pickedSymbol());
  }

  /** Back to the latest candles. */
  protected clearUpTo(): void {
    this.day.set(null);
    this.time.set(null);
  }
}

/**
 * The picked day and time as "2026-11-25T10:15" (IST, for istToRFC3339);
 * 23:59 without a time, '' without a day. The pickers' dates are local, so
 * their local fields are what was picked.
 */
export function upTo(day: Date | null, time: Date | null): string {
  if (!day) {
    return '';
  }
  const pad = (n: number) => String(n).padStart(2, '0');
  const hhmm = time ? `${pad(time.getHours())}:${pad(time.getMinutes())}` : '23:59';
  return `${day.getFullYear()}-${pad(day.getMonth() + 1)}-${pad(day.getDate())}T${hhmm}`;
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
