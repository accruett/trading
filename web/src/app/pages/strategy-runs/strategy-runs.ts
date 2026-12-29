import { Component, computed, inject, signal } from '@angular/core';
import { MatSortModule, Sort } from '@angular/material/sort';
import { MatTableModule } from '@angular/material/table';
import { RouterLink } from '@angular/router';

import { apiError } from '../../ui/api-error';
import { Feedback } from '../../ui/feedback';
import { formatDateTimeIST } from '../../ui/format';
import { Loading } from '../../ui/loading';
import { PageHeader } from '../../ui/page-header';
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

  /** undefined until loaded */
  private readonly runs = signal<StrategyRun[] | undefined>(undefined);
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
  protected readonly loaded = computed(() => this.runs() !== undefined);
  /** Newest first until a header is clicked. */
  protected readonly sort = signal<Sort>({ active: '', direction: '' });
  protected readonly rows = computed(() => {
    const rows = (this.runs() ?? []).map((r) => ({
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
      stopped: r.stopped_at === null ? '' : formatDateTimeIST(r.stopped_at),
      created: formatDateTimeIST(r.created_at),
      createdAt: Date.parse(r.created_at),
    }));
    return sortRows(rows, this.sort(), (r, col) => {
      switch (col) {
        case 'status':
          return r.active ? 0 : 1;
        case 'created':
          return r.createdAt;
        default:
          return r[col as 'id' | 'strategy' | 'mode' | 'instruments'];
      }
    });
  });

  constructor() {
    this.load();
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
        text: 'A stopped run cannot be started again. Duplicate it to run the same settings.',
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
        this.load();
      },
      error: (err: unknown) => {
        this.busy.set(false);
        this.feedback.error(apiError(err, 'Failed to stop the run'));
        this.load(); // it may have been stopped from another tab
      },
    });
  }

  private load(): void {
    this.svc.list().subscribe({
      next: (list) => this.runs.set(list),
      error: (err: unknown) => this.error.set(apiError(err, 'Failed to load strategy runs')),
    });
  }
}
