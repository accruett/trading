import { Component, computed, inject, signal } from '@angular/core';
import { MatTableModule } from '@angular/material/table';
import { RouterLink } from '@angular/router';

import { apiError } from '../../ui/api-error';
import { Feedback } from '../../ui/feedback';
import { formatCandleTimeIST, formatDateTimeIST } from '../../ui/format';
import { Loading } from '../../ui/loading';
import { PageHeader } from '../../ui/page-header';
import { InstrumentsService } from '../instruments/instruments.service';
import { Backtest, BacktestsService, Strategy } from './backtests.service';
import { describeParams } from './params';

/** /research/backtests: the saved backtests, each opening its page, with a Delete button. */
@Component({
  selector: 'app-backtests',
  imports: [Loading, MatTableModule, PageHeader, RouterLink],
  templateUrl: './backtests.html',
  styleUrl: './backtests.scss',
})
export class Backtests {
  private readonly svc = inject(BacktestsService);
  private readonly instruments = inject(InstrumentsService);
  private readonly feedback = inject(Feedback);

  /** undefined until loaded */
  private readonly backtests = signal<Backtest[] | undefined>(undefined);
  private readonly strategies = signal<Strategy[]>([]);
  /** Trading symbols of the universe, by instrument id. */
  private readonly symbols = signal(new Map<number, string>());
  protected readonly error = signal('');
  protected readonly busy = signal(false);

  protected readonly columns = [
    'id',
    'strategy',
    'params',
    'instruments',
    'days',
    'created',
    'actions',
  ];
  protected readonly loaded = computed(() => this.backtests() !== undefined);
  protected readonly rows = computed(() =>
    (this.backtests() ?? []).map((b) => ({
      id: b.id,
      strategy: b.strategy,
      params: describeParams(
        b.params,
        this.strategies().find((s) => s.name === b.strategy)?.fields ?? [],
      )
        .map((p) => `${p.label} ${p.value}`)
        .join(' · '),
      // An instrument taken out of the universe since has no symbol here.
      instruments: b.instrument_ids.map((id) => this.symbols().get(id) ?? `#${id}`).join(', '),
      days: `${formatCandleTimeIST(b.from_date, true)} – ${formatCandleTimeIST(b.to_date, true)}`,
      created: formatDateTimeIST(b.created_at),
    })),
  );

  constructor() {
    this.load();
    this.svc.strategies().subscribe({
      next: (list) => this.strategies.set(list),
      error: (err: unknown) => this.error.set(apiError(err, 'Failed to load strategies')),
    });
    this.instruments.universe().subscribe({
      next: (list) =>
        this.symbols.set(new Map(list.map((i) => [i.instrument_id, i.tradingsymbol]))),
      error: (err: unknown) => this.error.set(apiError(err, 'Failed to load instrument names')),
    });
  }

  protected remove(id: number): void {
    this.feedback
      .confirm({
        title: `Delete backtest ${id}?`,
        text: 'Its settings and trades are deleted. This cannot be undone.',
        action: 'Delete',
        danger: true,
      })
      .subscribe(() => this.delete(id));
  }

  private delete(id: number): void {
    this.busy.set(true);
    this.svc.remove(id).subscribe({
      next: () => {
        this.busy.set(false);
        this.backtests.update((list) => list?.filter((b) => b.id !== id));
        this.feedback.success(`Deleted backtest ${id}.`);
      },
      error: (err: unknown) => {
        this.busy.set(false);
        this.feedback.error(apiError(err, 'Failed to delete the backtest'));
      },
    });
  }

  private load(): void {
    this.svc.list().subscribe({
      next: (list) => this.backtests.set(list),
      error: (err: unknown) => this.error.set(apiError(err, 'Failed to load backtests')),
    });
  }
}
