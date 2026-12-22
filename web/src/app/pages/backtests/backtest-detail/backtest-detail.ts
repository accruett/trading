import { Component, DestroyRef, computed, inject, signal } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { MatTableModule } from '@angular/material/table';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { Subscription } from 'rxjs';

import { apiError } from '../../../ui/api-error';
import { formatCandleTimeIST, formatDateTimeIST, formatPaise } from '../../../ui/format';
import { Loading } from '../../../ui/loading';
import { PageHeader } from '../../../ui/page-header';
import { InstrumentsService } from '../../instruments/instruments.service';
import { Backtest, BacktestEntry, BacktestsService, Strategy } from '../backtests.service';
import { describeParams } from '../params';

/** /research/backtests/:id: one backtest's settings and entries, with Run and Duplicate buttons. */
@Component({
  selector: 'app-backtest-detail',
  imports: [Loading, MatTableModule, PageHeader, RouterLink],
  templateUrl: './backtest-detail.html',
  styleUrl: './backtest-detail.scss',
})
export class BacktestDetail {
  private readonly svc = inject(BacktestsService);
  private readonly destroyRef = inject(DestroyRef);

  protected readonly id = inject(ActivatedRoute).snapshot.paramMap.get('id') ?? '';
  private readonly backtest = signal<Backtest | undefined>(undefined);
  private readonly strategies = signal<Strategy[]>([]);
  /** Trading symbols of the universe, by instrument id. */
  private readonly symbols = signal(new Map<number, string>());
  /** Entries of the last finished run; undefined until loaded. */
  private readonly entries = signal<BacktestEntry[] | undefined>(undefined);
  private entriesRequest?: Subscription;
  protected readonly error = signal('');
  protected readonly entriesError = signal('');
  protected readonly running = signal(false);
  /** The run started from this page has finished. */
  protected readonly finished = signal(false);

  /** The backtest ready to show; undefined until loaded. */
  protected readonly view = computed(() => {
    const b = this.backtest();
    if (!b) {
      return undefined;
    }
    const fields = this.strategies().find((s) => s.name === b.strategy)?.fields ?? [];
    return {
      strategy: b.strategy,
      params: describeParams(b.params, fields),
      // An instrument taken out of the universe since has no symbol here.
      instruments: b.instrument_ids.map((id) => this.symbols().get(id) ?? `#${id}`).join(', '),
      from: formatCandleTimeIST(b.from_date, true),
      to: formatCandleTimeIST(b.to_date, true),
      created: formatDateTimeIST(b.created_at),
    };
  });

  protected readonly columns = ['time', 'instrument', 'side', 'price', 'reason'];
  /** The entries ready to show; undefined until loaded. */
  protected readonly entryRows = computed(() =>
    this.entries()?.map((e) => ({
      time: formatCandleTimeIST(e.entered_at, false),
      instrument: e.tradingsymbol,
      segment: e.segment,
      side: e.side,
      price: formatPaise(e.price_paise),
      reason: e.reason,
    })),
  );

  constructor() {
    this.loadEntries();
    this.svc.get(this.id).subscribe({
      next: (b) => this.backtest.set(b),
      error: (err: unknown) => this.error.set(apiError(err, 'Failed to load the backtest')),
    });
    this.svc.strategies().subscribe({
      next: (list) => this.strategies.set(list),
      error: (err: unknown) => this.error.set(apiError(err, 'Failed to load strategies')),
    });
    inject(InstrumentsService)
      .universe()
      .subscribe({
        next: (list) =>
          this.symbols.set(new Map(list.map((i) => [i.instrument_id, i.tradingsymbol]))),
        error: (err: unknown) => this.error.set(apiError(err, 'Failed to load instrument names')),
      });
  }

  /** Runs the backtest; leaving the page cancels the request, which stops the run. */
  protected run(): void {
    this.running.set(true);
    this.finished.set(false);
    this.error.set('');
    this.svc
      .run(this.id)
      .pipe(takeUntilDestroyed(this.destroyRef))
      .subscribe({
        next: () => {
          this.running.set(false);
          this.finished.set(true);
          this.loadEntries();
        },
        error: (err: unknown) => {
          this.running.set(false);
          this.error.set(apiError(err, 'The backtest failed'));
        },
      });
  }

  /** Loads the entries afresh, dropping the ones shown and any older request. */
  private loadEntries(): void {
    this.entriesRequest?.unsubscribe();
    this.entries.set(undefined);
    this.entriesError.set('');
    this.entriesRequest = this.svc
      .entries(this.id)
      .pipe(takeUntilDestroyed(this.destroyRef))
      .subscribe({
        next: (list) => this.entries.set(list),
        error: (err: unknown) => this.entriesError.set(apiError(err, 'Failed to load the entries')),
      });
  }
}
