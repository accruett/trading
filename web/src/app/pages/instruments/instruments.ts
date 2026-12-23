import { HttpErrorResponse } from '@angular/common/http';
import { Component, OnInit, computed, inject, signal } from '@angular/core';
import { toObservable, toSignal } from '@angular/core/rxjs-interop';
import {
  MatAutocompleteModule,
  MatAutocompleteSelectedEvent,
} from '@angular/material/autocomplete';
import { MatDatepickerModule } from '@angular/material/datepicker';
import { MatFormFieldModule } from '@angular/material/form-field';
import { MatInputModule } from '@angular/material/input';
import { MatSortModule, Sort } from '@angular/material/sort';
import { MatTableModule } from '@angular/material/table';
import { RouterLink } from '@angular/router';
import {
  Observable,
  catchError,
  debounceTime,
  distinctUntilChanged,
  map,
  of,
  switchMap,
} from 'rxjs';

import { apiError } from '../../ui/api-error';
import { DATE_PICKER_PROVIDERS, fromDay, toDay } from '../../ui/date-picker';
import { Feedback } from '../../ui/feedback';
import { formatCandleTimeIST, formatDateTimeIST } from '../../ui/format';
import { Loading } from '../../ui/loading';
import { PageHeader } from '../../ui/page-header';
import { sortRows } from '../../ui/sort';
import { JobsService } from '../jobs/jobs.service';
import { InstrumentMatch, InstrumentsService, UniverseInstrument } from './instruments.service';

/** Wait after the last keystroke before searching. */
const SEARCH_DEBOUNCE_MS = 250;

/** Shortest search text the API accepts. */
const MIN_QUERY = 2;

/** /market/instruments: the universe, and a search to add to it. */
@Component({
  selector: 'app-instruments',
  imports: [
    PageHeader,
    Loading,
    MatAutocompleteModule,
    MatDatepickerModule,
    MatFormFieldModule,
    MatInputModule,
    MatSortModule,
    MatTableModule,
    RouterLink,
  ],
  providers: DATE_PICKER_PROVIDERS,
  templateUrl: './instruments.html',
  styleUrl: './instruments.scss',
})
export class Instruments implements OnInit {
  private readonly svc = inject(InstrumentsService);
  private readonly jobs = inject(JobsService);
  private readonly feedback = inject(Feedback);

  private readonly universe = signal<UniverseInstrument[] | undefined>(undefined);
  protected readonly error = signal('');
  protected readonly busy = signal(false);

  /** The start days one can pick: the API refuses others. */
  protected readonly firstDay = fromDay('2021-01-01');
  protected readonly lastDay = yesterday();

  /** What is typed in the search box. */
  protected readonly query = signal('');
  protected readonly searchError = signal('');
  /** The query the matches answer; '' while there are none to show. */
  private readonly answered = signal('');
  /** Matches for the latest query; empty below MIN_QUERY characters. */
  protected readonly matches = toSignal(
    toObservable(this.query).pipe(
      map((q) => q.trim()),
      debounceTime(SEARCH_DEBOUNCE_MS),
      distinctUntilChanged(),
      switchMap((q) => {
        this.answered.set('');
        if (q.length < MIN_QUERY) {
          this.searchError.set('');
          return of<InstrumentMatch[]>([]);
        }
        return this.svc.search(q).pipe(
          map((list) => {
            this.searchError.set('');
            this.answered.set(q);
            return list;
          }),
          catchError((err: HttpErrorResponse) => {
            this.searchError.set(apiError(err, 'Search failed'));
            return of<InstrumentMatch[]>([]);
          }),
        );
      }),
    ),
    { initialValue: [] },
  );
  /** The search for what is typed now found nothing. */
  protected readonly noMatch = computed(
    () =>
      this.matches().length === 0 &&
      this.answered() !== '' &&
      this.answered() === this.query().trim(),
  );

  protected readonly columns = [
    'symbol',
    'name',
    'segment',
    'type',
    'history',
    'firstCandle',
    'added',
    'actions',
  ];
  protected readonly sort = signal<Sort>({ active: '', direction: '' });

  protected readonly loaded = computed(() => this.universe() !== undefined);

  protected readonly rows = computed(() => {
    const rows = (this.universe() ?? []).map((u) => ({
      id: u.instrument_id,
      symbol: u.tradingsymbol,
      name: u.name,
      segment: u.segment,
      type: u.instrument_type,
      added: formatDateTimeIST(u.added_at),
      historyFrom: u.history_from === null ? null : fromDay(u.history_from),
      firstCandle: u.first_candle_at === null ? '–' : formatCandleTimeIST(u.first_candle_at, true),
      listed: u.listed,
      sortBy: {
        symbol: u.tradingsymbol,
        name: u.name,
        segment: u.segment,
        type: u.instrument_type,
        added: Date.parse(u.added_at),
      } as Record<string, string | number>,
    }));
    return sortRows(rows, this.sort(), (r, col) => r.sortBy[col] ?? '');
  });

  ngOnInit(): void {
    this.load();
  }

  load(): void {
    this.svc.universe().subscribe({
      next: (list) => {
        this.error.set('');
        this.universe.set(list);
      },
      error: (err: HttpErrorResponse) =>
        this.error.set(apiError(err, 'Failed to load the universe')),
    });
  }

  /** Adds the picked match and clears the search. */
  protected picked(e: MatAutocompleteSelectedEvent): void {
    const m = e.option.value as InstrumentMatch;
    this.query.set('');
    if (m.in_universe) {
      return;
    }
    this.change(
      this.svc.add(m.instrument_id),
      `Added ${m.tradingsymbol}.`,
      'Failed to add the instrument',
    );
  }

  protected remove(id: number, symbol: string): void {
    this.feedback
      .confirm({
        title: `Remove ${symbol}?`,
        text: 'marketd stops streaming it at its next connect and no longer syncs its candles. Candles already stored are kept.',
        action: 'Remove',
        danger: true,
      })
      .subscribe(() =>
        this.change(this.svc.remove(id), `Removed ${symbol}.`, 'Failed to remove the instrument'),
      );
  }

  /** Saves the picked day, then starts the sync that fetches from it. */
  protected historyFrom(id: number, day: Date | null): void {
    if (!day) {
      return;
    }
    const save = this.svc.setHistoryFrom(id, toDay(day)).pipe(
      switchMap(() => this.jobs.run('marketd', 'candle-history')),
      map(() => 'The candle sync has started. Its progress is in the logs.'),
      catchError((err: HttpErrorResponse) => {
        if (err.status !== 409) {
          throw err;
        }
        return of('A candle sync is already running. The older candles come with the next one.');
      }),
    );
    this.change(save, '', 'Failed to sync from that day');
  }

  /** The autocomplete writes this into the input on pick; the search is cleared instead. */
  protected readonly blank = (): string => '';

  /** An input's value, for (input) handlers. */
  protected value(e: Event): string {
    return (e.target as HTMLInputElement).value;
  }

  /** Sends req, says what became of it, and reloads. The text req emits, if any, replaces done. */
  private change(req: Observable<string | void>, done: string, fallback: string): void {
    this.busy.set(true);
    req.subscribe({
      next: (text) => {
        this.busy.set(false);
        this.feedback.success(text || done);
        this.load();
      },
      error: (err: HttpErrorResponse) => {
        this.busy.set(false);
        this.feedback.error(apiError(err, fallback));
      },
    });
  }
}

function yesterday(): Date {
  const d = new Date();
  d.setDate(d.getDate() - 1);
  return d;
}
