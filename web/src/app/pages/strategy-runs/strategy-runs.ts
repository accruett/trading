import { Component, computed, inject, linkedSignal, signal } from '@angular/core';
import { MatSortModule, Sort } from '@angular/material/sort';
import { MatTableModule } from '@angular/material/table';
import { RouterLink } from '@angular/router';

import { apiError } from '../../ui/api-error';
import { Feedback } from '../../ui/feedback';
import { formatDateTimeIST } from '../../ui/format';
import { Loading } from '../../ui/loading';
import { PageHeader } from '../../ui/page-header';
import { Polled, pollWith } from '../../ui/poll';
import { sortRows } from '../../ui/sort';
import { BacktestsService, Strategy } from '../backtests/backtests.service';
import { describeParams } from '../backtests/params';
import { InstrumentsService } from '../instruments/instruments.service';
import { StrategyRun, StrategyRunsService } from './strategy-runs.service';

/** /trading/runs: every strategy run, active or stopped, with Stop and Duplicate. */
@Component({
  selector: 'app-strategy-runs',
  imports: [Loading, MatSortModule, MatTableModule, PageHeader, RouterLink],
  templateUrl: './strategy-runs.html',
  styleUrl: './strategy-runs.scss',
})
export class StrategyRuns {
  private readonly svc = inject(StrategyRunsService);
  private readonly feedback = inject(Feedback);

  /** Changing it loads the runs again at once. */
  private readonly refresh = signal(0);
  protected readonly runs = pollWith(this.refresh, () => this.svc.list(), 5_000);
  /** The last list loaded, kept when a poll fails; undefined until the first. */
  private readonly list = linkedSignal<
    Polled<StrategyRun[]> | undefined,
    StrategyRun[] | undefined
  >({
    source: this.runs,
    computation: (r, prev) => r?.data ?? prev?.value,
  });
  private readonly strategies = signal<Strategy[]>([]);
  /** Trading symbols of the universe, by instrument id. */
  private readonly symbols = signal(new Map<number, string>());
  protected readonly error = signal('');
  protected readonly busy = signal(false);

  protected readonly columns = [
    'id',
    'strategy',
    'mode',
    'params',
    'instruments',
    'status',
    'created',
    'actions',
  ];
  protected readonly loaded = computed(() => this.list() !== undefined);
  /** Newest first until a header is clicked. */
  protected readonly sort = signal<Sort>({ active: '', direction: '' });
  protected readonly rows = computed(() => {
    const rows = (this.list() ?? []).map((r) => ({
      id: r.id,
      strategy: r.strategy,
      mode: r.mode,
      params: describeParams(
        r.params,
        this.strategies().find((s) => s.name === r.strategy)?.fields ?? [],
      )
        .map((p) => `${p.label} ${p.value}`)
        .join(' · '),
      // An instrument taken out of the universe since has no symbol here.
      instruments: r.instrument_ids.map((id) => this.symbols().get(id) ?? `#${id}`).join(', '),
      active: r.stopped_at === null,
      status: r.status,
      stopped: r.stopped_at === null ? '' : formatDateTimeIST(r.stopped_at),
      created: formatDateTimeIST(r.created_at),
      createdAt: Date.parse(r.created_at),
    }));
    return sortRows(rows, this.sort(), (r, col) => {
      switch (col) {
        case 'created':
          return r.createdAt;
        default:
          return r[col as 'id' | 'strategy' | 'mode' | 'instruments' | 'status'];
      }
    });
  });

  /** Keeps a row's buttons in place when a poll brings the same run again. */
  protected readonly trackById = (_: number, r: { id: number }): number => r.id;

  constructor() {
    inject(BacktestsService)
      .strategies()
      .subscribe({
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

  protected stop(id: number): void {
    this.feedback
      .confirm({
        title: `Stop run ${id}?`,
        text: 'Its open trades stay open. A stopped run cannot be started again; duplicate it to run the same settings.',
        action: 'Stop',
        danger: true,
      })
      .subscribe(() => this.stopNow(id));
  }

  private stopNow(id: number): void {
    this.busy.set(true);
    this.svc.stop(id).subscribe({
      next: () => {
        this.busy.set(false);
        this.feedback.success(`Stopped run ${id}.`);
        this.reload();
      },
      error: (err: unknown) => {
        this.busy.set(false);
        this.feedback.error(apiError(err, 'Failed to stop the run'));
        this.reload(); // it may have been stopped from another tab
      },
    });
  }

  private reload(): void {
    this.refresh.update((n) => n + 1);
  }
}
