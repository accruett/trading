import { Component, computed, inject, signal } from '@angular/core';
import { ActivatedRoute, RouterLink } from '@angular/router';

import { apiError } from '../../../ui/api-error';
import { formatCandleTimeIST, formatDateTimeIST } from '../../../ui/format';
import { Loading } from '../../../ui/loading';
import { PageHeader } from '../../../ui/page-header';
import { InstrumentsService } from '../../instruments/instruments.service';
import { Backtest, BacktestsService, Strategy } from '../backtests.service';
import { describeParams } from '../params';

/** /research/backtests/:id: one backtest's settings, with a Duplicate button. */
@Component({
  selector: 'app-backtest-detail',
  imports: [Loading, PageHeader, RouterLink],
  templateUrl: './backtest-detail.html',
  styleUrl: './backtest-detail.scss',
})
export class BacktestDetail {
  private readonly svc = inject(BacktestsService);

  protected readonly id = inject(ActivatedRoute).snapshot.paramMap.get('id') ?? '';
  private readonly backtest = signal<Backtest | undefined>(undefined);
  private readonly strategies = signal<Strategy[]>([]);
  /** Trading symbols of the universe, by instrument id. */
  private readonly symbols = signal(new Map<number, string>());
  protected readonly error = signal('');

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

  constructor() {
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
}
